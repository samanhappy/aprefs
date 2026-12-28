package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Skills struct {
	Enabled                 bool
	CLI, Summary, LastCheck string
	Baseline                map[string]string `json:",omitempty"`
}
type limitedBuffer struct{ data bytes.Buffer }

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.data.Len()+len(p) > 1<<20 {
		return 0, errors.New("output limit exceeded")
	}
	return b.data.Write(p)
}
func run(ctx context.Context, bin string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.WaitDelay = time.Second
	if home, err := os.UserHomeDir(); err == nil {
		cmd.Dir = home
	}
	var b limitedBuffer
	cmd.Stdout = &b
	cmd.Env = append(os.Environ(), "SKILLS_NO_TELEMETRY=1", "DO_NOT_TRACK=1")
	err := cmd.Run()
	return strings.TrimSpace(b.data.String()), err
}
func treeHash(home, name string) (string, error) {
	if !filepath.IsLocal(name) || name == "." || strings.ContainsAny(name, "/\\:") {
		return "", errors.New("invalid skill name")
	}
	root := filepath.Join(home, ".agents", "skills", name)
	if err := safePath(root); err != nil {
		return "", err
	}
	h := sha256.New()
	var size int64
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return errors.New("unsupported skill entry")
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Size() > 16<<20 {
			return errors.New("skill file too large")
		}
		size += info.Size()
		if size > 64<<20 {
			return errors.New("skill too large")
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%q %x\n", filepath.ToSlash(rel), sha256.Sum256(b))
		return nil
	})
	return fmt.Sprintf("%x", h.Sum(nil)), err
}
func validCLIName(p string) bool {
	switch strings.ToLower(filepath.Base(p)) {
	case "skills", "skills.exe", "skills.cmd", "skills.bat":
		return true
	}
	return false
}
func skillsCLI() string {
	path, err := exec.LookPath("skills")
	if err != nil || !filepath.IsAbs(path) || strings.Contains(filepath.ToSlash(path), "/_npx/") {
		return ""
	}
	return path
}

const supportedSkillsVersion = "1.12.2"
const checkOnly = "check only (unattended approval may bypass audit findings)"

// Accept stable patches with the same CLI contract. Validate every response
// before committing any observations, including on an explicit baseline reset.
func compatibleSkills(version string) bool {
	patch, ok := strings.CutPrefix(version, "1.12.")
	n, err := strconv.ParseUint(patch, 10, 32)
	return ok && err == nil && n >= 2 && strconv.FormatUint(n, 10) == patch
}

func (s *Skills) check(ctx context.Context, home string, source Source, accept bool) error {
	if !source.Remote {
		return errors.New("Skills needs a GitHub source")
	}
	if s.CLI == "" {
		return errors.New("install skills@" + supportedSkillsVersion + " globally and reapply --with-skills")
	}
	v, err := run(ctx, s.CLI, "--version")
	if err != nil || !compatibleSkills(v) {
		return errors.New("Skills requires a stable 1.12.x release (>=1.12.2) and Node on PATH")
	}
	out, err := run(ctx, s.CLI, "check", "-g", "--source", source.Name, "--json")
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
		return errors.New("Skills check failed; run skills check manually")
	}
	var rows []struct {
		Name, Scope, Source, Status string
		Modified                    bool
	}
	if json.Unmarshal([]byte(out), &rows) != nil || rows == nil || err != nil && len(rows) == 0 {
		return errors.New("invalid Skills report")
	}
	baseline := maps.Clone(s.Baseline)
	if baseline == nil {
		baseline = map[string]string{}
	}
	seen := map[string]bool{}
	updates, modified := 0, 0
	for _, r := range rows {
		if r.Scope != "global" || !strings.EqualFold(r.Source, source.Name) {
			return errors.New("unexpected Skills source or scope")
		}
		switch r.Status {
		case "up_to_date":
		case "modified":
			r.Modified = true
		case "outdated", "changed", "update_available":
			updates++
		default:
			return errors.New("Skills check incomplete; inspect skills check -g")
		}
		hash, e := treeHash(home, r.Name)
		if e != nil {
			return errors.New("cannot verify local Skill; check ~/.agents/skills")
		}
		if seen[r.Name] {
			return errors.New("duplicate Skill in report")
		}
		seen[r.Name] = true
		if accept || baseline[r.Name] == "" {
			baseline[r.Name] = hash
		}
		if r.Modified || baseline[r.Name] != hash {
			modified++
		}
	}
	if err != nil && updates == 0 && modified == 0 {
		return errors.New("Skills check returned an unexplained failure")
	}
	s.Baseline = baseline
	s.LastCheck = now()
	s.Summary = fmt.Sprintf("%s: %d checked, %d upstream changes, %d local changes", checkOnly, len(rows), updates, modified)
	return nil
}
