package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentRegistryAndAliases(t *testing.T) {
	h := sandbox(t)
	cases := map[string]string{
		"claude":             "claude-code",
		"claude-code":        "claude-code",
		"codex":              "codex",
		"agy":                "antigravity",
		"antigravity":        "antigravity",
		"gemini":             "gemini-cli",
		"gemini-cli":         "gemini-cli",
		"opencode":           "opencode",
		"open-code":          "opencode",
		"copilot":            "copilot-cli",
		"copilot-cli":        "copilot-cli",
		"github-copilot":     "copilot-cli",
		"github-copilot-cli": "copilot-cli",
		"windsurf":           "windsurf",
		"dsh":                "deepseek-harness",
		"deepseek":           "deepseek-harness",
		"deepseek-harness":   "deepseek-harness",
		"qoder":              "qoder",
		"qoder-cli":          "qoder",
		"qodercli":           "qoder",
	}
	for input, want := range cases {
		got, err := selectAgents([]string{input})
		if err != nil || !got[want] || len(got) != 1 {
			t.Fatalf("selectAgents(%q) = %v, %v; want %q", input, got, err, want)
		}
	}
	if _, err := selectAgents([]string{"nonexistent"}); err == nil {
		t.Fatal("expected error for unknown agent")
	}
	help := cli(t, 0, "apply", "--help")
	for _, name := range agentNames() {
		if !strings.Contains(help, name) {
			t.Fatalf("apply --help missing agent %q: %s", name, help)
		}
	}
	_ = h
}

func TestNewAgentsLifecycleAndEnvOverrides(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(h, "rules.md")
	write(t, src, "rule v1\n")

	// 1. Gemini CLI with GEMINI_CLI_HOME (must append .gemini/GEMINI.md)
	geminiHome := filepath.Join(h, "custom-gemini-home")
	t.Setenv("GEMINI_CLI_HOME", geminiHome)
	geminiTarget := filepath.Join(geminiHome, ".gemini", "GEMINI.md")
	write(t, filepath.Join(geminiHome, ".gemini", "settings.json"), `{"context":{"fileName":"CUSTOM.md"}}`)

	// 2. OpenCode with OPENCODE_CONFIG_DIR taking precedence over XDG_CONFIG_HOME
	xdgDir := filepath.Join(h, "xdg")
	opencodeDir := filepath.Join(h, "opencode-custom")
	t.Setenv("XDG_CONFIG_HOME", xdgDir)
	t.Setenv("OPENCODE_CONFIG_DIR", opencodeDir)
	opencodeTarget := filepath.Join(opencodeDir, "AGENTS.md")
	write(t, filepath.Join(xdgDir, "opencode", "AGENTS.md"), "default opencode rules")
	write(t, filepath.Join(opencodeDir, "opencode.json"), `{"instructions":["extra.md"]}`)

	// 3. GitHub Copilot CLI with COPILOT_HOME
	copilotDir := filepath.Join(h, "copilot-home")
	t.Setenv("COPILOT_HOME", copilotDir)
	copilotTarget := filepath.Join(copilotDir, "copilot-instructions.md")
	if err := os.MkdirAll(filepath.Join(copilotDir, "instructions"), 0700); err != nil {
		t.Fatal(err)
	}

	// 4. Windsurf (default path)
	windsurfTarget := filepath.Join(h, ".codeium", "windsurf", "memories", "global_rules.md")

	// 5. DeepSeek Harness with DSH_HOME and competing DSH_AGENTS_HOME
	dshDir := filepath.Join(h, "dsh-home")
	dshAgentsDir := filepath.Join(h, "dsh-agents")
	t.Setenv("DSH_HOME", dshDir)
	t.Setenv("DSH_AGENTS_HOME", dshAgentsDir)
	dshTarget := filepath.Join(dshDir, "AGENTS.md")
	write(t, filepath.Join(dshAgentsDir, "AGENTS.md"), "shared agents rules")

	// 6. Qoder with QODER_CONFIG_DIR and additional rules directory
	qoderDir := filepath.Join(h, "qoder-config")
	t.Setenv("QODER_CONFIG_DIR", qoderDir)
	qoderTarget := filepath.Join(qoderDir, "AGENTS.md")
	if err := os.MkdirAll(filepath.Join(qoderDir, "rules"), 0700); err != nil {
		t.Fatal(err)
	}

	out := cli(t, 0, "apply", src,
		"--agent", "gemini",
		"--agent", "opencode",
		"--agent", "copilot",
		"--agent", "windsurf",
		"--agent", "dsh",
		"--agent", "qoder",
		"--yes",
	)
	for _, wantWarn := range []string{
		"context.fileName",
		"OPENCODE_CONFIG_DIR precedence",
		"opencode.json may load additional instruction files",
		"additional rules: " + filepath.Join(copilotDir, "instructions"),
		"DeepSeek Harness also loads",
		"additional rules: " + filepath.Join(qoderDir, "rules"),
	} {
		if !strings.Contains(out, wantWarn) {
			t.Fatalf("expected warning %q in output:\n%s", wantWarn, out)
		}
	}

	targets := []string{geminiTarget, opencodeTarget, copilotTarget, windsurfTarget, dshTarget, qoderTarget}
	for _, p := range targets {
		if !strings.Contains(content(t, p), "rule v1") {
			t.Fatalf("missing rules in %s", p)
		}
	}

	// Verify sync, diff, restore, rollback, uninstall
	write(t, src, "rule v2\n")
	if diffOut := cli(t, 0, "diff", "--agent", "copilot"); !strings.Contains(diffOut, "+rule v2") {
		t.Fatalf("unexpected diff: %s", diffOut)
	}
	cli(t, 0, "sync")
	for _, p := range targets {
		if !strings.Contains(content(t, p), "rule v2") {
			t.Fatalf("sync did not update %s", p)
		}
	}

	// Background sync restores custom env paths for all env-overridable agents.
	d := store(filepath.Join(h, ".aprefs"))
	s, err := d.load(discover(h), false)
	if err != nil {
		t.Fatal(err)
	}
	s.Schedule.Enabled = true
	if err := d.save(s); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"GEMINI_CLI_HOME", "OPENCODE_CONFIG_DIR", "XDG_CONFIG_HOME", "COPILOT_HOME", "DSH_HOME", "QODER_CONFIG_DIR"} {
		t.Setenv(k, "")
	}
	write(t, src, "rule v3\n")
	cli(t, 0, "sync", "--background")
	for _, p := range targets {
		if !strings.Contains(content(t, p), "rule v3") {
			t.Fatalf("background sync did not update %s", p)
		}
	}

	// Restore env vars and uninstall cleanly
	t.Setenv("GEMINI_CLI_HOME", geminiHome)
	t.Setenv("OPENCODE_CONFIG_DIR", opencodeDir)
	t.Setenv("XDG_CONFIG_HOME", xdgDir)
	t.Setenv("COPILOT_HOME", copilotDir)
	t.Setenv("DSH_HOME", dshDir)
	t.Setenv("QODER_CONFIG_DIR", qoderDir)
	cli(t, 0, "uninstall", "--yes")
	for _, p := range targets {
		if exists(p) {
			t.Fatalf("expected %s to be removed on uninstall", p)
		}
	}
}

func TestDiscoveryIsolationAndFallbacks(t *testing.T) {
	h := sandbox(t)

	// Antigravity-only ~/.gemini/antigravity should NOT detect gemini-cli.
	if err := os.MkdirAll(filepath.Join(h, ".gemini", "antigravity"), 0700); err != nil {
		t.Fatal(err)
	}
	agents := discover(h)
	byName := map[string]agent{}
	for _, a := range agents {
		byName[a.Name] = a
	}
	if !byName["antigravity"].Detected {
		t.Fatal("expected antigravity to be detected")
	}
	if byName["gemini-cli"].Detected {
		t.Fatal("gemini-cli should not be falsely detected from antigravity directory")
	}

	// Adding ~/.gemini/settings.json detects gemini-cli too.
	write(t, filepath.Join(h, ".gemini", "settings.json"), `{}`)
	agents = discover(h)
	for _, a := range agents {
		byName[a.Name] = a
	}
	if !byName["gemini-cli"].Detected {
		t.Fatal("expected gemini-cli to be detected when settings.json exists")
	}

	// OpenCode implicit fallback to ~/.claude/CLAUDE.md
	write(t, filepath.Join(h, ".claude", "CLAUDE.md"), "claude rules")
	agents = discover(h)
	for _, a := range agents {
		byName[a.Name] = a
	}
	foundFallback := false
	for _, w := range byName["opencode"].Warnings {
		if strings.Contains(w, "falls back to") {
			foundFallback = true
		}
	}
	if !foundFallback {
		t.Fatalf("expected OpenCode fallback warning, got %v", byName["opencode"].Warnings)
	}

	// OPENCODE_DISABLE_CLAUDE_CODE_PROMPT=1 suppresses fallback warning
	t.Setenv("OPENCODE_DISABLE_CLAUDE_CODE_PROMPT", "1")
	agents = discover(h)
	for _, a := range agents {
		byName[a.Name] = a
	}
	for _, w := range byName["opencode"].Warnings {
		if strings.Contains(w, "falls back to") {
			t.Fatalf("expected fallback warning to be suppressed, got %v", byName["opencode"].Warnings)
		}
	}
}

func TestCapabilityLimitWarnings(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(h, "big.md")
	// Over Windsurf 6000-char limit and over DeepSeek Harness 65536-byte budget
	write(t, src, strings.Repeat("a", 70000)+"\n")
	out := cli(t, 0, "apply", src, "--agent", "windsurf", "--agent", "deepseek-harness", "--dry-run")
	if !strings.Contains(out, "6000-character limit") {
		t.Fatalf("expected Windsurf 6000-char warning, got:\n%s", out)
	}
	if !strings.Contains(out, "65536-byte default budget") {
		t.Fatalf("expected DeepSeek Harness 64 KiB budget warning, got:\n%s", out)
	}
}

func TestSharedTargetFileLifecycle(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(h, "rules.md")
	sharedPath := filepath.Join(h, ".gemini", "GEMINI.md")
	write(t, sharedPath, "my personal notes\n")
	write(t, src, "v1\n")

	// Apply both antigravity and gemini-cli sharing ~/.gemini/GEMINI.md
	out := cli(t, 0, "apply", src, "--agent", "antigravity", "--agent", "gemini-cli", "--yes")
	if !strings.Contains(out, "shared target file with") {
		t.Fatalf("expected shared target warning, got:\n%s", out)
	}
	got := content(t, sharedPath)
	if strings.Count(got, start) != 1 || strings.Count(got, end) != 1 {
		t.Fatalf("expected exactly one managed block, got:\n%s", got)
	}
	if !strings.Contains(got, "my personal notes\n") || !strings.Contains(got, "v1") {
		t.Fatalf("unexpected shared file content:\n%s", got)
	}

	// Verify only 1 backup and 1 original snapshot created
	backups, err := os.ReadDir(filepath.Join(h, ".aprefs", "backups"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("expected 1 backup, got %d (%v)", len(backups), err)
	}
	originals, err := os.ReadDir(filepath.Join(h, ".aprefs", "originals"))
	if err != nil || len(originals) != 1 {
		t.Fatalf("expected 1 original, got %d (%v)", len(originals), err)
	}

	// Sync v2: single update, both agents in sync
	write(t, src, "v2\n")
	cli(t, 0, "sync")
	if !strings.Contains(content(t, sharedPath), "v2") {
		t.Fatal("shared file not updated on sync")
	}
	var st report
	if err := json.Unmarshal([]byte(cli(t, 0, "status", "--json")), &st); err != nil {
		t.Fatal(err)
	}
	if len(st.Agents) != 2 || st.Agents[0].Action != "in sync" || st.Agents[1].Action != "in sync" {
		t.Fatalf("unexpected status after sync: %+v", st.Agents)
	}

	// Conflict on shared file blocks both agents, while codex can still sync
	cli(t, 0, "apply", src, "--agent", "codex", "--yes")
	write(t, sharedPath, strings.Replace(content(t, sharedPath), "v2", "manual edit", 1))
	write(t, src, "v3\n")
	cli(t, 3, "sync")
	if !strings.Contains(content(t, sharedPath), "manual edit") {
		t.Fatal("conflict on shared file was overwritten")
	}
	if !strings.Contains(content(t, filepath.Join(h, ".codex", "AGENTS.md")), "v3") {
		t.Fatal("non-conflicting codex should still sync")
	}

	// Restore via single agent (--agent antigravity) must keep peer gemini-cli state in sync
	restoreOut := cli(t, 0, "restore", "--agent", "antigravity", "--yes")
	if !strings.Contains(restoreOut, "also managed by gemini-cli") {
		t.Fatalf("expected shared peer note on restore, got:\n%s", restoreOut)
	}
	if !strings.Contains(content(t, sharedPath), "v2") {
		t.Fatal("restore did not repair shared file")
	}
	cli(t, 0, "status")

	// Rollback via single agent (--agent antigravity) must also keep peer gemini-cli in sync
	rollbackOut := cli(t, 0, "rollback", "--agent", "antigravity", "--yes")
	if !strings.Contains(rollbackOut, "also managed by gemini-cli") {
		t.Fatalf("expected shared peer note on rollback, got:\n%s", rollbackOut)
	}
	if !strings.Contains(content(t, sharedPath), "v1") {
		t.Fatal("rollback did not revert shared file to v1")
	}
	cli(t, 0, "status")

	// Uninstall removes managed block once and restores personal notes
	cli(t, 0, "uninstall", "--yes")
	if content(t, sharedPath) != "my personal notes\n" {
		t.Fatalf("unexpected content after uninstall: %q", content(t, sharedPath))
	}
}

func TestSharedTargetIncrementalAdoptionAndPartialRemovalSafety(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(h, "rules.md")
	sharedPath := filepath.Join(h, ".gemini", "GEMINI.md")
	write(t, src, "shared rule\n")

	// Adopt antigravity first
	cli(t, 0, "apply", src, "--agent", "antigravity", "--yes")

	// Adding gemini-cli with incompatible --whole-file must fail
	cli(t, 3, "apply", src, "--agent", "gemini-cli", "--whole-file", "--yes")

	// Adding gemini-cli in default section mode succeeds and shares the file cleanly
	out := cli(t, 0, "apply", src, "--agent", "gemini-cli", "--yes")
	if !strings.Contains(out, "share managed file") {
		t.Fatalf("expected 'share managed file' action, got:\n%s", out)
	}
	if strings.Count(content(t, sharedPath), start) != 1 {
		t.Fatal("duplicate managed section created during incremental adoption")
	}

	// Verify partial removal via writeGroup does NOT delete shared file while another owner remains
	d := store(filepath.Join(h, ".aprefs"))
	s, err := d.load(discover(h), false)
	if err != nil {
		t.Fatal(err)
	}
	f, err := read(sharedPath)
	if err != nil {
		t.Fatal(err)
	}
	p := plan{Name: "gemini-cli", Path: sharedPath, old: f, newFile: file{Exists: false}}
	if err := d.writeGroup(s, targetGroup{Path: sharedPath, Plans: []*plan{&p}}, true); err != nil {
		t.Fatal(err)
	}
	if !exists(sharedPath) {
		t.Fatal("partial removal deleted shared file still owned by antigravity")
	}
	if _, ok := s.Targets["gemini-cli"]; ok {
		t.Fatal("gemini-cli should have been removed from state")
	}
	if _, ok := s.Targets["antigravity"]; !ok {
		t.Fatal("antigravity should remain in state")
	}
}

func TestSharedPendingCrashRecovery(t *testing.T) {
	h := sandbox(t)
	sharedPath := filepath.Join(h, ".gemini", "GEMINI.md")
	write(t, sharedPath, "before")
	d := store(filepath.Join(h, ".aprefs"))
	tAfter := Target{Path: sharedPath, Whole: true, Hash: digest("after"), Revision: "rev1"}
	s := State{
		Schema:  1,
		Source:  Source{Name: filepath.Join(h, "rules.md")},
		Targets: map[string]Target{},
		Pending: &pending{
			Name:   "antigravity",
			Before: digest("before"),
			After:  digest("after"),
			NextTargets: map[string]Target{
				"antigravity": tAfter,
				"gemini-cli":  tAfter,
			},
		},
	}
	if err := d.save(&s); err != nil {
		t.Fatal(err)
	}
	// Disk still has "before": pending rolled back cleanly
	got, err := d.load(discover(h), false)
	if err != nil || len(got.Targets) != 0 || got.Pending != nil {
		t.Fatalf("expected clean rollback, got %+v, %v", got, err)
	}
	// Disk has "after": both agents committed atomically
	write(t, sharedPath, "after")
	got, err = d.load(discover(h), false)
	if err != nil || got.Targets["antigravity"].Hash != digest("after") || got.Targets["gemini-cli"].Hash != digest("after") || got.Pending != nil {
		t.Fatalf("expected atomic multi-agent commit, got %+v, %v", got, err)
	}
	// External edits: rejected safely
	write(t, sharedPath, "tampered")
	if _, err = d.load(discover(h), false); err == nil {
		t.Fatal("expected error on ambiguous crash recovery")
	}
}

func TestUpgradeFromV01State(t *testing.T) {
	h := sandbox(t)
	src := filepath.Join(h, "rules.md")
	write(t, src, "legacy rule\n")
	body := render("legacy rule\n", "\n", false)
	codexPath := filepath.Join(h, ".codex", "AGENTS.md")
	legacyAgyPath := filepath.Join(h, ".gemini", "config", "GEMINI.md")
	write(t, codexPath, body)
	write(t, legacyAgyPath, body)

	d := store(filepath.Join(h, ".aprefs"))
	if err := d.put("cache", body); err != nil {
		t.Fatal(err)
	}
	if err := d.put("cache", "legacy rule\n"); err != nil {
		t.Fatal(err)
	}
	// Hand-crafted v0.1.0 state.json (no NextTargets/Remove fields)
	v01JSON := `{
  "Schema": 1,
  "Source": {"Name": "` + filepath.ToSlash(src) + `", "Ref": "", "Path": "", "Remote": false},
  "Revision": "` + digest("legacy rule\n") + `",
  "Hash": "` + digest("legacy rule\n") + `",
  "LastSync": "2026-01-01T00:00:00Z",
  "LastError": "",
  "Targets": {
    "codex": {"Path": "` + filepath.ToSlash(codexPath) + `", "Hash": "` + digest(body) + `", "Original": "", "Previous": "", "Separator": "", "Revision": "` + digest("legacy rule\n") + `", "Whole": false},
    "antigravity": {"Path": "` + filepath.ToSlash(legacyAgyPath) + `", "Hash": "` + digest(body) + `", "Original": "", "Previous": "", "Separator": "", "Revision": "` + digest("legacy rule\n") + `", "Whole": false}
  },
  "Schedule": {"Enabled": false, "Interval": "", "Error": "", "Installed": false, "Registered": false, "BinaryHash": ""},
  "Skills": {"Enabled": false, "CLI": "", "Summary": "", "LastCheck": ""}
}`
	// On Windows paths need native separators in state.json
	var st State
	if err := json.Unmarshal([]byte(v01JSON), &st); err != nil {
		t.Fatal(err)
	}
	st.Source.Name = src
	st.Targets["codex"] = Target{Path: codexPath, Hash: digest(body), Revision: digest("legacy rule\n")}
	st.Targets["antigravity"] = Target{Path: legacyAgyPath, Hash: digest(body), Revision: digest("legacy rule\n")}
	if err := d.save(&st); err != nil {
		t.Fatal(err)
	}

	// Status works immediately with zero migration
	statusOut := cli(t, 0, "status")
	if !strings.Contains(statusOut, "Legacy CLI target") {
		t.Fatalf("expected legacy antigravity warning, got:\n%s", statusOut)
	}

	// Adding gemini-cli writes ~/.gemini/GEMINI.md independently of legacy ~/.gemini/config/GEMINI.md
	cli(t, 0, "apply", src, "--agent", "gemini-cli", "--yes")
	if !strings.Contains(content(t, filepath.Join(h, ".gemini", "GEMINI.md")), "legacy rule") {
		t.Fatal("gemini-cli target not created")
	}
	if !strings.Contains(content(t, legacyAgyPath), "legacy rule") {
		t.Fatal("legacy antigravity target disturbed")
	}

	// Uninstall cleans up all three cleanly
	cli(t, 0, "uninstall", "--yes")
	for _, p := range []string{codexPath, legacyAgyPath, filepath.Join(h, ".gemini", "GEMINI.md")} {
		if exists(p) {
			t.Fatalf("expected %s to be removed", p)
		}
	}
}
