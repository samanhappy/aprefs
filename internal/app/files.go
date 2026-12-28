package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/gofrs/flock"
)

const start = "<!-- aprefs:managed:start -->"
const end = "<!-- aprefs:managed:end -->"
const maxFile = 2 << 20

type file struct {
	Text   string
	Exists bool
	Mode   os.FileMode
}

func (f file) id() string {
	if !f.Exists {
		return ""
	}
	return digest(f.Text)
}
func safePath(p string) error {
	for d := filepath.Clean(p); ; d = filepath.Dir(d) {
		if runtime.GOOS == "darwin" && (d == "/var" || d == "/tmp") && d != p {
			continue
		}
		info, err := os.Lstat(d)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink not supported: %s", d)
		}
		if d == filepath.Dir(d) {
			return nil
		}
	}
}
func read(p string) (file, error) {
	if err := safePath(p); err != nil {
		return file{}, err
	}
	info, err := os.Lstat(p)
	if os.IsNotExist(err) {
		return file{Mode: 0600}, nil
	}
	if err != nil {
		return file{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxFile {
		return file{}, fmt.Errorf("not a regular file under 2 MiB: %s", p)
	}
	f, err := os.Open(p)
	if err != nil {
		return file{}, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil {
		return file{}, err
	}
	if len(b) > maxFile || !utf8.Valid(b) || strings.ContainsRune(string(b), 0) {
		return file{}, fmt.Errorf("invalid or oversized UTF-8 file: %s", p)
	}
	return file{string(b), true, info.Mode().Perm()}, nil
}
func atomic(p string, data []byte, mode os.FileMode) error {
	if err := safePath(p); err != nil {
		return err
	}
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".aprefs-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), p)
}
func writeJSON(p string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if len(b) > maxFile {
		return errors.New("state too large")
	}
	return atomic(p, b, 0600)
}
func lock(dir string) (func() error, error) {
	p := filepath.Join(dir, "sync.lock")
	if err := safePath(p); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	l := flock.New(p)
	ok, err := l.TryLock()
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("another aprefs operation is running")
	}
	return l.Unlock, nil
}
func eol(text string) string {
	if strings.Contains(text, "\r\n") {
		return "\r\n"
	}
	return "\n"
}
func render(text, nl string, whole bool) string {
	body := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", nl)
	if whole {
		return body
	}
	return start + nl + nl + strings.TrimSuffix(body, nl) + nl + nl + end + nl
}
func split(text string) (before, block, after string, err error) {
	count := strings.Count(strings.ToLower(text), "aprefs:managed:")
	if count == 0 {
		return text, "", "", nil
	}
	i, j := strings.Index(text, start), strings.Index(text, end)
	bad := errors.New("malformed, nested or duplicate managed markers")
	if count != 2 || i < 0 || j < i+len(start) || i > 0 && text[i-1] != '\n' || text[j-1] != '\n' {
		return "", "", "", bad
	}
	afterStart := text[i+len(start):]
	if !strings.HasPrefix(afterStart, "\n") && !strings.HasPrefix(afterStart, "\r\n") {
		return "", "", "", bad
	}
	j += len(end)
	if j < len(text) {
		switch {
		case strings.HasPrefix(text[j:], "\r\n"):
			j += 2
		case text[j] == '\n':
			j++
		default:
			return "", "", "", bad
		}
	}
	return text[:i], text[i:j], text[j:], nil
}
