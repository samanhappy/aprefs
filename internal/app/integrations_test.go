package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestScheduler(t *testing.T) {
	h := sandbox(t)
	for _, platform := range []string{"darwin", "windows", "linux"} {
		j := registration(platform, h, 30)
		combined := strings.Join(j.enable[0], " ")
		for _, f := range j.files {
			combined += f
		}
		if !strings.Contains(strings.ReplaceAll(combined, `\\`, `\`), j.bin) || !strings.Contains(combined, "--background") || strings.Contains(combined, "npx") {
			t.Fatal(combined)
		}
	}
	j := registration(runtime.GOOS, h, 30)
	active := false
	runner := func(_ context.Context, bin string, args ...string) (string, error) {
		if bin != j.query[0] {
			t.Fatal(bin)
		}
		cmd := strings.Join(args, " ")
		switch cmd {
		case strings.Join(j.query[1:], " "):
			if !active {
				return "", errors.New("absent")
			}
		case strings.Join(j.remove[1:], " "):
			active = false
		case strings.Join(j.enable[len(j.enable)-1][1:], " "):
			active = true
		}
		return "", nil
	}
	var s Schedule
	for _, on := range []bool{true, true, false} {
		if e := s.configure(t.Context(), h, 30*time.Minute, on, runner); e != nil || s.Enabled != on || exists(j.bin) != on || active != on {
			t.Fatalf("%v %v %v", e, s, active)
		}
	}
	for p := range j.files {
		if exists(p) {
			t.Fatal(p)
		}
	}
}
func TestSkills(t *testing.T) {
	h := sandbox(t)
	s := Skills{Enabled: true}
	src := Source{Name: "owner/repo", Remote: true}
	if e := s.check(t.Context(), h, src, false); e == nil {
		t.Fatal("missing CLI")
	}
	if runtime.GOOS == "windows" {
		return
	}
	s.CLI = filepath.Join(h, "skills")
	script := `#!/bin/sh
if [ "$1" = --version ]; then echo 1.12.2; exit; fi
[ "$*" = "check -g --source owner/repo --json" ] || exit 4
echo '[{"name":"one","scope":"global","source":"owner/repo","status":"up_to_date"}]'
`
	install := func(text string) {
		if e := atomic(s.CLI, []byte(text), 0700); e != nil {
			t.Fatal(e)
		}
	}
	install(script)
	p := filepath.Join(h, ".agents/skills/one/SKILL.md")
	write(t, p, "first")
	if e := s.check(t.Context(), h, src, false); e != nil {
		t.Fatal(e)
	}
	write(t, p, "edited")
	if e := s.check(t.Context(), h, src, false); e != nil || !strings.Contains(s.Summary, "1 local") {
		t.Fatal(e, s)
	}
	original := s.Baseline["one"]
	install(strings.Replace(script, `}]'`, `},{"name":"two","scope":"global","source":"owner/repo","status":"failed"}]'`, 1))
	if e := s.check(t.Context(), h, src, true); e == nil || s.Baseline["one"] != original {
		t.Fatal("partial baseline reset")
	}
	install(strings.Replace(script, "1.12.2", "1.12.3", 1))
	if e := s.check(t.Context(), h, src, true); e != nil || !strings.Contains(s.Summary, "0 local") || s.Baseline["one"] == original {
		t.Fatal(e, s)
	}
	for _, bad := range []string{strings.Replace(script, "up_to_date", "failed", 1), strings.Replace(script, `"owner/repo"`, `"another/repo"`, 1), "#!/usr/bin/env node\n"} {
		install(bad)
		if e := s.check(t.Context(), h, src, false); e == nil {
			t.Fatal("unsafe report")
		}
	}
	if content(t, p) != "edited" {
		t.Fatal("overwrote skill")
	}
	if _, err := os.Stat(filepath.Join(h, ".agents/.skill-lock.json")); !os.IsNotExist(err) {
		t.Fatal("wrote lock")
	}
}
