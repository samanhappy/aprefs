package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestReviewBeforeTrust(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(h, "rules.md")
	write(t, src, "Review me\n")
	args := []string{"apply", src, "--agent", "codex"}
	var output strings.Builder
	if Main(args, strings.NewReader("n\n"), &output, &output) != 2 {
		t.Fatal("decline")
	}
	before, _, ok := strings.Cut(output.String(), "Proceed?")
	if !ok || !strings.Contains(before, "Review me") || exists(filepath.Join(h, ".codex", "AGENTS.md")) {
		t.Fatal(output.String())
	}
	var r report
	if json.Unmarshal([]byte(cli(t, 0, append(args, "--dry-run", "--json")...)), &r) != nil || r.Preview != "Review me\n" {
		t.Fatal(r)
	}
	if out := cli(t, 0, append(args, "--yes")...); strings.Contains(out, "Review me") {
		t.Fatal("unexpected content in unattended output")
	}
}

func TestRepairIsNotRollback(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(h, "RULES.md")
	a, b := filepath.Join(h, ".codex/AGENTS.md"), filepath.Join(h, ".claude/CLAUDE.md")
	write(t, src, "one")
	cli(t, 0, "apply", src, "--all", "-y")
	write(t, src, "two")
	cli(t, 0, "sync")
	old := content(t, b)
	write(t, a, strings.Replace(content(t, a), "two", "local", 1))
	cli(t, 3, "rollback", "--agent", "codex", "-y")
	cli(t, 0, "restore", "-y")
	if content(t, b) != old || !strings.Contains(content(t, a), "two") {
		t.Fatal("repair affected clean target")
	}
	cli(t, 0, "status")
	write(t, a, strings.Replace(content(t, a), "two", "local", 1))
	write(t, b, strings.Replace(old, "two", "personal", 1))
	cli(t, 0, "restore", "--agent", "codex", "-y")
	if !strings.Contains(content(t, b), "personal") {
		t.Fatal("selection ignored")
	}
	cli(t, 0, "restore", "--agent", "claude", "-y")
	cli(t, 0, "rollback", "--agent", "codex", "-y")
	cli(t, 0, "rollback", "--agent", "codex", "-y")
	if !strings.Contains(content(t, a), "one") || content(t, b) != old {
		t.Fatal("unexpected rollback")
	}
	cli(t, 2, "restore", "--original", "--agent", "codex", "-y")
}

func TestLegacyAntigravityTarget(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(h, "RULES.md")
	write(t, src, "old")
	cli(t, 0, "apply", src, "--agent", "agy", "-y")
	d := store(filepath.Join(h, ".aprefs"))
	s, err := d.load(discover(h), false)
	if err != nil {
		t.Fatal(err)
	}
	target := s.Targets["antigravity"]
	current := filepath.Join(h, ".gemini/GEMINI.md")
	if target.Path != current {
		t.Fatal(target.Path)
	}
	target.Path = filepath.Join(h, ".gemini/config/GEMINI.md")
	write(t, target.Path, content(t, current))
	write(t, current, "my own notes")
	s.Targets["antigravity"] = target
	if err = d.save(s); err != nil {
		t.Fatal(err)
	}
	write(t, src, "updated")
	if out := cli(t, 0, "sync"); !strings.Contains(out, "Legacy CLI") {
		t.Fatal(out)
	}
	if content(t, current) != "my own notes" || !strings.Contains(content(t, target.Path), "updated") {
		t.Fatal("duplicate or lost rules")
	}
	cli(t, 0, "uninstall", "-y")
	if exists(target.Path) || content(t, current) != "my own notes" {
		t.Fatal("bad uninstall")
	}
}

func TestDisableBeforeCleanupAndRetry(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(h, "RULES.md")
	write(t, src, "approved")
	cli(t, 0, "apply", src, "--agent", "codex", "-y")
	d := store(filepath.Join(h, ".aprefs"))
	s, err := d.load(discover(h), false)
	if err != nil {
		t.Fatal(err)
	}
	s.Schedule = Schedule{Installed: true, Enabled: true}
	if err = d.save(s); err != nil {
		t.Fatal(err)
	}
	called := false
	fail := func(context.Context, string, ...string) (string, error) {
		called = true
		persisted, e := d.load(discover(h), false)
		if e != nil || persisted.Schedule.Enabled {
			t.Fatal("permission not revoked before cleanup")
		}
		return "", errors.New("offline")
	}
	cleanup, save := stopSchedule(t.Context(), d, h, s, fail)
	if !called || cleanup == nil || save != nil {
		t.Fatal(cleanup, save)
	}
	write(t, src, "new")
	cli(t, 0, "sync", "--background")
	if strings.Contains(content(t, s.Targets["codex"].Path), "new") {
		t.Fatal("stale task wrote rules")
	}
	// Simulate an edited unit or binary. No real scheduler can be reached.
	bin := registration(runtime.GOOS, h, 1).bin
	write(t, bin, "changed")
	cli(t, 1, "uninstall", "-y")
	if exists(s.Targets["codex"].Path) {
		t.Fatal("cleanup prevented uninstall")
	}
	if out := cli(t, 1, "status"); !strings.Contains(out, "cleanup pending") {
		t.Fatal(out)
	}
	if err = os.Remove(bin); err != nil {
		t.Fatal(err)
	}
	s, err = d.load(discover(h), false)
	if err != nil || !s.Schedule.Installed || s.Schedule.Enabled {
		t.Fatal(err)
	}
	cleanup, save = stopSchedule(t.Context(), d, h, s, func(context.Context, string, ...string) (string, error) { return "", nil })
	if cleanup != nil || save != nil || s.Schedule.Installed {
		t.Fatal(cleanup, save)
	}
	cli(t, 0, "status")
}

func TestSkillsCompatibility(t *testing.T) {
	for _, v := range []string{"1.12.2", "1.12.3", "1.12.10"} {
		if !compatibleSkills(v) {
			t.Fatal(v)
		}
	}
	for _, v := range []string{"", "1.12.1", "1.12.02", "1.13.0", "1.12.3-beta", "2.0.0"} {
		if compatibleSkills(v) {
			t.Fatal(v)
		}
	}
	sandbox(t)
	cli(t, 2, "sync", "--accept-baseline")
	cli(t, 2, "sync", "--skills-only", "--accept-baseline", "--background")
}
