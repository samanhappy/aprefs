package app

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func sandbox(t *testing.T) string {
	t.Helper()
	h := t.TempDir()
	for _, k := range []string{"HOME", "USERPROFILE"} {
		t.Setenv(k, h)
	}
	for _, k := range []string{
		"CLAUDE_CONFIG_DIR", "CODEX_HOME", "GEMINI_CLI_HOME",
		"OPENCODE_CONFIG_DIR", "XDG_CONFIG_HOME",
		"OPENCODE_DISABLE_CLAUDE_CODE", "OPENCODE_DISABLE_CLAUDE_CODE_PROMPT",
		"COPILOT_HOME", "DSH_HOME", "DSH_AGENTS_HOME", "QODER_CONFIG_DIR",
		"GH_TOKEN", "GITHUB_TOKEN",
	} {
		t.Setenv(k, "")
	}
	t.Setenv("PATH", h)
	return h
}
func write(t *testing.T, p, v string) {
	t.Helper()
	if err := atomic(p, []byte(v), 0640); err != nil {
		t.Fatal(err)
	}
}
func content(t *testing.T, p string) string {
	t.Helper()
	f, err := read(p)
	if err != nil || !f.Exists {
		t.Fatalf("read %s: %v", p, err)
	}
	return f.Text
}
func cli(t *testing.T, code int, args ...string) string {
	t.Helper()
	var b bytes.Buffer
	if got := Main(args, strings.NewReader(""), &b, &b); got != code {
		t.Fatalf("%v: exit %d, want %d: %s", args, got, code, b.String())
	}
	return b.String()
}
func TestLifecycle(t *testing.T) {
	h := sandbox(t)
	rules := filepath.Join(h, "rules/global.md")
	target := filepath.Join(h, ".codex/AGENTS.md")
	orig := "personal\r\nnotes"
	write(t, target, orig)
	write(t, rules, "first\n")
	write(t, filepath.Join(h, "RULES.md"), "fallback")
	cli(t, 0, "apply", h, "--dry-run")
	if exists(filepath.Join(h, ".aprefs")) {
		t.Fatal("dry run wrote state")
	}
	cli(t, 2, "apply", h)
	if content(t, target) != orig {
		t.Fatal("unconfirmed adoption")
	}
	cli(t, 0, "apply", h, "--yes")
	info, _ := os.Stat(target)
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0640 {
		t.Fatal(info.Mode())
	}
	if !strings.Contains(content(t, target), "\r\nfirst\r\n") {
		t.Fatal("CRLF not preserved")
	}
	if !json.Valid([]byte(cli(t, 0, "status", "--json"))) {
		t.Fatal("json")
	}
	cli(t, 0, "apply", h, "--yes")
	cli(t, 0, "sync")
	again, _ := os.Stat(target)
	if !os.SameFile(info, again) {
		t.Fatal("rewritten")
	}
	write(t, rules, "second")
	if !strings.Contains(cli(t, 0, "diff", "--agent", "codex"), "+second") {
		t.Fatal("diff")
	}
	if strings.Contains(content(t, target), "second") {
		t.Fatal("diff wrote file")
	}
	cli(t, 0, "sync")
	write(t, target, strings.Replace(content(t, target), "second", "mine", 1)+"extra\r\n")
	write(t, rules, "third")
	cli(t, 3, "sync")
	cli(t, 3, "uninstall", "--yes")
	if !strings.Contains(content(t, target), "mine") {
		t.Fatal("overwrote local edit")
	}
	cli(t, 0, "restore", "--yes")
	if !strings.Contains(content(t, target), "second") {
		t.Fatal("restore current")
	}
	cli(t, 0, "rollback", "--yes")
	if !strings.Contains(content(t, target), "first") {
		t.Fatal("restore previous")
	}
	cli(t, 0, "uninstall", "--yes")
	if content(t, target) != orig+"\r\nextra\r\n" {
		t.Fatal(content(t, target))
	}
	cli(t, 0, "uninstall", "--yes")
}
func TestWholeAndSwitch(t *testing.T) {
	h := sandbox(t)
	dir := filepath.Join(h, "custom")
	t.Setenv("CODEX_HOME", dir)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(h, "claude"))
	p := filepath.Join(dir, "AGENTS.md")
	a, b := filepath.Join(h, "a.md"), filepath.Join(h, "b.md")
	write(t, a, "one")
	write(t, b, "two")
	write(t, p, "original")
	write(t, filepath.Join(dir, "AGENTS.override.md"), "override")
	if !strings.Contains(cli(t, 0, "apply", a, "--whole-file", "--agent", "codex", "--agent", "claude", "--yes"), "shadow") {
		t.Fatal("override warning")
	}
	cli(t, 2, "apply", b)
	if content(t, p) != "one" {
		t.Fatal("switch without trust")
	}
	cli(t, 0, "apply", b, "--yes")
	if content(t, p) != "two" {
		t.Fatal("switch")
	}
	cli(t, 0, "restore", "--original", "--yes")
	if content(t, p) != "original" || exists(filepath.Join(h, "claude/CLAUDE.md")) {
		t.Fatal("originals")
	}
}
func TestPartialConflict(t *testing.T) {
	h := sandbox(t)
	p := filepath.Join(h, ".codex/AGENTS.md")
	src := filepath.Join(h, "RULES.md")
	write(t, src, "a")
	cli(t, 0, "apply", h, "--all", "-y")
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	cli(t, 3, "sync")
	write(t, src, "new")
	cli(t, 3, "sync")
	if exists(p) || !strings.Contains(content(t, filepath.Join(h, ".gemini/GEMINI.md")), "new") {
		t.Fatal("partial sync")
	}
	cli(t, 0, "restore", "-y")
	cli(t, 0, "sync")
	cli(t, 0, "doctor")
	cli(t, 0, "uninstall", "-y")
}
func TestIntegrity(t *testing.T) {
	h := sandbox(t)
	for _, v := range []string{start, end, start + "extra\n" + end, start + start + end, end + start, start + "\n" + end + "\n" + start + "\n" + end} {
		if _, _, _, e := split(v); e == nil {
			t.Fatal(v)
		}
	}
	for _, v := range []string{"", "\xff", "\x00", start, "@other.md", "ok\n@other.md", strings.Repeat("a", maxRules+1)} {
		if validRules(v) == nil {
			t.Fatal("unsafe source")
		}
	}
	if err := validRules("first line\n@other.md"); err == nil || !strings.Contains(err.Error(), "line 2:") {
		t.Fatalf("expected line number in error, got %v", err)
	}
	if err := validRules("Use TypeScript:\n```ts\n// @ts-expect-error\nimport type {} from '@types/node'\n```\n"); err != nil {
		t.Fatalf("fenced code block @ should be allowed: %v", err)
	}
	d := store(filepath.Join(h, ".aprefs"))
	unlock, err := lock(string(d))
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	cli(t, 1, "sync")
	p := filepath.Join(h, ".codex/AGENTS.md")
	write(t, p, "before")
	s := State{Schema: 1, Targets: map[string]Target{}, Source: Source{Name: filepath.Join(h, "a.md")}, Pending: &pending{Name: "codex", Before: digest("before"), After: digest("after"), Next: &Target{Path: p, Whole: true, Hash: digest("after")}}}
	if e := d.save(&s); e != nil {
		t.Fatal(e)
	}
	agents := discover(h)
	got, e := d.load(agents, false)
	if e != nil || len(got.Targets) != 0 {
		t.Fatal(e)
	}
	write(t, p, "after")
	got, e = d.load(agents, false)
	if e != nil || got.Targets["codex"].Hash != digest("after") {
		t.Fatal(e)
	}
	write(t, p, "external")
	if _, e = d.load(agents, false); e == nil {
		t.Fatal("ambiguous recovery")
	}
}
func TestSymlink(t *testing.T) {
	h := sandbox(t)
	p := filepath.Join(h, ".codex")
	if err := os.Symlink(h, p); err != nil {
		t.Skip(err)
	}
	write(t, filepath.Join(h, "RULES.md"), "rule")
	cli(t, 3, "apply", h, "--agent", "codex", "-y")
	if exists(filepath.Join(h, "AGENTS.md")) {
		t.Fatal("followed symlink")
	}
	linkDir := filepath.Join(h, "linked-src")
	if err := os.Symlink(h, linkDir); err != nil {
		t.Skip(err)
	}
	out := cli(t, 1, "apply", linkDir, "--agent", "claude", "-y")
	if !strings.Contains(out, "symlink not supported") {
		t.Fatalf("expected symlink error, got %s", out)
	}
}
func TestCLIFlagsAndUnsafeDir(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(h, "rules.md")
	write(t, src, "hello")
	cli(t, 2, "apply", src, "--interval", "30m", "-y")
	cli(t, 2, "sync", "--interval", "30m")
	cli(t, 2, "apply", src, "--global=false", "-y")
	cli(t, 2, "sync", "--rules-only", "--skills-only")
	cli(t, 2, "apply", src, "--auto-sync", "--interval", "30s", "-y")
	if !json.Valid([]byte(cli(t, 2, "--json=true", "unknown"))) {
		t.Fatal("expected valid json on --json=true error")
	}
	args := []string{"--json", "status"}
	cli(t, 0, args...)
	if args[0] != "--json" || args[1] != "status" {
		t.Fatalf("parse mutated caller slice: %v", args)
	}
	t.Setenv("CODEX_HOME", "relative/codex")
	cli(t, 3, "apply", src, "--agent", "codex", "-y")
	t.Setenv("CODEX_HOME", h)
	cli(t, 3, "apply", src, "--agent", "codex", "-y")
}
func TestWriteConflictPreservesState(t *testing.T) {
	h := sandbox(t)
	p := filepath.Join(h, ".codex/AGENTS.md")
	write(t, p, "before")
	d := store(filepath.Join(h, ".aprefs"))
	s := &State{Schema: 1, Source: Source{Name: filepath.Join(h, "rules.md")}, Targets: map[string]Target{}}
	pl := plan{
		Name:    "codex",
		Path:    p,
		old:     file{Text: "before", Exists: true, Mode: 0640},
		newFile: file{Text: "after", Exists: true, Mode: 0640},
		next:    &Target{Path: p, Whole: true, Hash: digest("after")},
	}
	write(t, p, "changed concurrently")
	if err := d.write(s, pl); err == nil || !strings.Contains(err.Error(), "changed after preview") {
		t.Fatalf("expected preview conflict, got %v", err)
	}
	if exists(d.path("state.json")) {
		t.Fatal("state.json should not be created when preview conflict aborts before write")
	}
}
func TestBackgroundSyncAndDoctor(t *testing.T) {
	h := sandbox(t)
	custom := filepath.Join(h, "custom-codex")
	t.Setenv("CODEX_HOME", custom)
	src := filepath.Join(h, "rules.md")
	write(t, src, "v1")
	cli(t, 0, "apply", src, "--agent", "codex", "-y")
	// Background sync is a no-op when scheduling is disabled.
	cli(t, 0, "sync", "--background")
	if !exists(filepath.Join(h, ".aprefs/logs/last-run.log")) {
		t.Fatal("expected last-run.log")
	}
	// Simulate enabled schedule with missing CODEX_HOME in background environment.
	d := store(filepath.Join(h, ".aprefs"))
	s, err := d.load(discover(h), false)
	if err != nil {
		t.Fatal(err)
	}
	s.Schedule.Enabled = true
	if err := d.save(s); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_HOME", "")
	write(t, src, "v2")
	cli(t, 0, "sync", "--background")
	if !strings.Contains(content(t, filepath.Join(custom, "AGENTS.md")), "v2") {
		t.Fatal("background sync did not restore custom CODEX_HOME from state")
	}
	// Restore env and damage source cache to verify doctor diagnostics.
	t.Setenv("CODEX_HOME", custom)
	s, err = d.load(discover(h), false)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(d.path("cache", s.Hash)); err != nil {
		t.Fatal(err)
	}
	if out := cli(t, 0, "doctor"); !strings.Contains(out, "Source cache damaged") {
		t.Fatalf("expected cache warning in doctor output: %s", out)
	}
}
