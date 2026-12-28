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
	for _, k := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "GH_TOKEN", "GITHUB_TOKEN"} {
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
	cli(t, 0, "restore", "--yes")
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
	if exists(p) || !strings.Contains(content(t, filepath.Join(h, ".gemini/config/GEMINI.md")), "new") {
		t.Fatal("partial sync")
	}
	cli(t, 0, "restore", "-y")
	cli(t, 0, "sync")
	cli(t, 0, "doctor")
	cli(t, 0, "uninstall", "-y")
}
func TestIntegrity(t *testing.T) {
	h := sandbox(t)
	for _, v := range []string{start, end, start + start + end, end + start, start + "\n" + end + "\n" + start + "\n" + end} {
		if _, _, _, e := split(v); e == nil {
			t.Fatal(v)
		}
	}
	for _, v := range []string{"", "\xff", "\x00", start, "@other.md", strings.Repeat("a", maxRules+1)} {
		if validRules(v) == nil {
			t.Fatal("unsafe source")
		}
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
}
