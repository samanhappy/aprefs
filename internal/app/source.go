package app

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const maxRules = 256 << 10

var repoName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]*/[a-zA-Z0-9_][a-zA-Z0-9_.-]*$`)
var commit = regexp.MustCompile(`^[0-9a-f]{40}$`)
var gitRef = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_./-]*$`)
var importDirective = regexp.MustCompile(`(^|[[:space:](])@[^[:space:]]`)

type Source struct {
	Name, Ref, Path string
	Remote          bool
}

func digest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
func parseSource(name, ref, path string) (Source, error) {
	s := Source{Name: name, Ref: ref, Path: path}
	if strings.HasPrefix(name, "https://github.com/") {
		s.Name = strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(name, "https://github.com/"), "/"), ".git")
		s.Remote = true
	} else if repoName.MatchString(name) {
		if _, err := os.Lstat(name); err == nil {
			return s, errors.New("ambiguous source: use ./ for local or a full GitHub URL")
		}
		s.Remote = true
	} else {
		if name == "" || strings.Contains(name, "://") {
			return s, errors.New("expected a local file, directory or GitHub repository")
		}
		var err error
		s.Name, err = filepath.Abs(name)
		if err != nil {
			return s, err
		}
	}
	return s, s.validate()
}
func (s Source) validate() error {
	if strings.ContainsAny(s.Name+s.Path, "\x00\x1b\r\n") {
		return errors.New("invalid source characters")
	}
	if s.Remote && !repoName.MatchString(s.Name) || !s.Remote && (!filepath.IsAbs(s.Name) || s.Ref != "") {
		return errors.New("invalid source or non-GitHub --ref")
	}
	if s.Ref != "" && (!gitRef.MatchString(s.Ref) || strings.Contains(s.Ref, "..") || !fs.ValidPath(s.Ref)) {
		return errors.New("invalid Git reference")
	}
	if s.Path != "" && (!fs.ValidPath(s.Path) || !filepath.IsLocal(s.Path) || strings.ContainsAny(s.Path, "\\:\r\n") || !strings.HasSuffix(strings.ToLower(s.Path), ".md")) {
		return errors.New("--path must be a relative Markdown path")
	}
	return nil
}
func findImportLine(text string) int {
	var fence byte
	fenceLen := 0
	for i, raw := range strings.Split(text, "\n") {
		line := strings.TrimSuffix(raw, "\r")
		trimmed := strings.TrimLeft(line, " \t")
		if len(trimmed) >= 3 && (trimmed[0] == '`' || trimmed[0] == '~') {
			ch := trimmed[0]
			n := 0
			for n < len(trimmed) && trimmed[n] == ch {
				n++
			}
			if fence == 0 {
				if ch != '`' || !strings.ContainsRune(trimmed[n:], '`') {
					fence, fenceLen = ch, n
					continue
				}
			} else if ch == fence && n >= fenceLen && strings.TrimSpace(trimmed[n:]) == "" {
				fence, fenceLen = 0, 0
				continue
			}
		}
		if fence == 0 && importDirective.MatchString(line) {
			return i + 1
		}
	}
	return 0
}
func validRules(text string) error {
	if len(text) > maxRules || !utf8.ValidString(text) || strings.TrimSpace(text) == "" || strings.ContainsAny(text, "\x00\x1b") || strings.Contains(strings.ToLower(text), "aprefs:managed:") {
		return errors.New("expected nonempty UTF-8 Markdown up to 256 KiB without aprefs markers or control bytes")
	}
	if line := findImportLine(text); line > 0 {
		return fmt.Errorf("line %d: remove @ imports or mentions from shared rules; Claude Code and Gemini CLI may load external files", line)
	}
	return nil
}
func token(ctx context.Context) string {
	for _, key := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if t := os.Getenv(key); t != "" {
			return t
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "gh", "auth", "token", "--hostname", "github.com").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

var api = &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func github(ctx context.Context, route, auth string, result any) error {
	for i := 0; i < 3; i++ {
		req, err := http.NewRequestWithContext(ctx, "GET", "https://api.github.com/repos/"+route, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
		req.Header.Set("User-Agent", "aprefs/"+Version)
		if auth != "" {
			req.Header.Set("Authorization", "Bearer "+auth)
		}
		resp, err := api.Do(req)
		if err == nil {
			data, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20+1))
			resp.Body.Close()
			switch resp.StatusCode {
			case 200:
				if readErr == nil {
					if len(data) > 1<<20 {
						return errors.New("GitHub response exceeds 1 MiB limit")
					}
					return json.Unmarshal(data, result)
				}
			case 404:
				return fs.ErrNotExist
			case 403, 429:
				return errors.New("GitHub access denied or rate limited; check gh auth status or retry later")
			default:
				if resp.StatusCode < 500 {
					return fmt.Errorf("GitHub HTTP %d; check repository and authentication", resp.StatusCode)
				}
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(i+1) * 250 * time.Millisecond):
		}
	}
	return errors.New("GitHub unavailable; check network and retry")
}
func (s Source) resolve(ctx context.Context, previous, cache string) (string, string, error) {
	if err := s.validate(); err != nil {
		return "", "", err
	}
	paths := []string{"rules/global.md", "RULES.md"}
	if s.Path != "" {
		paths = []string{s.Path}
	}
	var rev, auth string
	if s.Remote {
		auth = token(ctx)
		ref := s.Ref
		if ref == "" {
			ref = "HEAD"
		}
		var meta struct{ SHA string }
		if err := github(ctx, s.Name+"/commits/"+url.PathEscape(ref), auth, &meta); err != nil {
			return "", "", fmt.Errorf("resolve GitHub ref (check access): %w", err)
		}
		rev = meta.SHA
		if !commit.MatchString(rev) {
			return "", "", errors.New("invalid GitHub commit")
		}
		if rev == previous && validRules(cache) == nil {
			return cache, rev, nil
		}
	} else {
		if err := safePath(s.Name); err != nil {
			return "", "", err
		}
		info, err := os.Lstat(s.Name)
		if err != nil {
			return "", "", err
		}
		if !info.IsDir() {
			if s.Path != "" || !strings.HasSuffix(strings.ToLower(s.Name), ".md") {
				return "", "", errors.New("supply a .md file without --path")
			}
			paths = []string{""}
		}
	}
	for _, path := range paths {
		var text string
		if s.Remote {
			var file struct {
				Type, Content, Encoding string
				Target                  string
			}
			u := url.URL{Path: path}
			err := github(ctx, s.Name+"/contents/"+u.EscapedPath()+"?ref="+rev, auth, &file)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return "", "", err
			}
			if file.Type != "file" || file.Encoding != "base64" || file.Target != "" {
				return "", "", errors.New("expected a small GitHub file")
			}
			b, err := base64.StdEncoding.DecodeString(file.Content)
			if err != nil {
				return "", "", err
			}
			text = string(b)
		} else {
			f, err := read(filepath.Join(s.Name, filepath.FromSlash(path)))
			if err != nil {
				return "", "", err
			}
			if !f.Exists {
				continue
			}
			text = f.Text
			rev = digest(text)
		}
		return text, rev, validRules(text)
	}
	return "", "", errors.New("rules not found; provide --path or add rules/global.md or RULES.md")
}
