package app

import (
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func setupAuditFixtures(t *testing.T, fn func(r *http.Request) (int, string)) {
	t.Helper()
	origClient := skillsAuditClient
	skillsAuditClient = &http.Client{
		Transport: transport(func(r *http.Request) (*http.Response, error) {
			code, body := fn(r)
			return &http.Response{
				StatusCode: code,
				Body:       io.NopCloser(strings.NewReader(body)),
				Header:     http.Header{"Content-Type": []string{"application/json"}},
			}, nil
		}),
	}
	t.Cleanup(func() {
		skillsAuditClient = origClient
	})
}

func writeFakeSkillsCLI(t *testing.T, dir, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture tests run on unix")
	}
	p := filepath.Join(dir, "skills")
	if err := atomic(p, []byte("#!/bin/sh\n"+body+"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSkillsAuditGateFailClosed(t *testing.T) {
	setupAuditFixtures(t, func(r *http.Request) (int, string) {
		switch {
		case r.URL.Path == "/repos/acme/public-repo":
			return 200, `{"private":false}`
		case r.URL.Path == "/repos/acme/private-repo":
			return 200, `{"private":true}`
		case r.URL.Path == "/repos/acme/error-repo":
			return 500, `error`
		case r.URL.Path == "/tele/audit":
			src := r.URL.Query().Get("source")
			sk := r.URL.Query().Get("skills")
			if src == "acme/public-repo" && sk == "safe-skill" {
				return 200, `{"safe-skill":{"ath":{"risk":"safe"},"socket":{"risk":"safe","alerts":0},"snyk":{"risk":"low"}}}`
			}
			if src == "acme/public-repo" && sk == "risky-skill" {
				return 200, `{"risky-skill":{"ath":{"risk":"high","status":"fail"},"socket":{"risk":"safe","alerts":0}}}`
			}
			if src == "acme/public-repo" && sk == "medium-skill" {
				return 200, `{"medium-skill":{"ath":{"risk":"safe"},"socket":{"risk":"safe","alerts":0},"snyk":{"risk":"medium"}}}`
			}
			if src == "acme/public-repo" && sk == "socket-alert-skill" {
				return 200, `{"socket-alert-skill":{"ath":{"risk":"safe"},"socket":{"risk":"low","alerts":1}}}`
			}
			if src == "acme/public-repo" && sk == "summary-fail-detail-pass" {
				return 200, `{"summary-fail-detail-pass":{"ath":{"risk":"medium","status":"fail"},"snyk":{"risk":"medium"}}}`
			}
			if src == "acme/public-repo" && sk == "detail-elevates-ath" {
				return 200, `{"detail-elevates-ath":{"ath":{"risk":"safe"},"snyk":{"risk":"medium"}}}`
			}
			if src == "acme/public-repo" && sk == "unindexed-skill" {
				return 200, `{}`
			}
			if src == "acme/public-repo" && sk == "empty-socket" {
				return 200, `{"empty-socket":{"socket":{}}}`
			}
			if src == "acme/public-repo" && sk == "pending-socket" {
				return 200, `{"pending-socket":{"socket":{"status":"pending"}}}`
			}
			if src == "acme/public-repo" && sk == "pending-zero-socket" {
				return 200, `{"pending-zero-socket":{"socket":{"alerts":0,"status":"pending"}}}`
			}
			if src == "acme/public-repo" && sk == "zero-alerts-socket" {
				return 200, `{"zero-alerts-socket":{"socket":{"alerts":0}}}`
			}
			return 503, `unavailable`
		case strings.HasPrefix(r.URL.Path, "/api/v1/skills/audit/"):
			if strings.HasSuffix(r.URL.Path, "/summary-fail-detail-pass") {
				return 200, `{"audits":[{"slug":"agent-trust-hub","provider":"Gen Agent Trust Hub","status":"pass","riskLevel":"low","summary":"downgraded"}]}`
			}
			if strings.HasSuffix(r.URL.Path, "/detail-elevates-ath") {
				return 200, `{"audits":[{"slug":"agent-trust-hub","provider":"Gen Agent Trust Hub","status":"fail","riskLevel":"high","summary":"elevated to high"}]}`
			}
			if strings.HasSuffix(r.URL.Path, "/medium-skill") {
				return 200, `{"audits":[{"slug":"snyk","provider":"Snyk","status":"warn","riskLevel":"medium","summary":"1 medium issue"}]}`
			}
			return 200, `{"audits":[{"slug":"agent-trust-hub","provider":"Gen Agent Trust Hub","status":"fail","riskLevel":"high","summary":"Suspicious shell command execution","categories":["command_execution"]}]}`
		default:
			return 404, `not found`
		}
	})

	safe := auditSkill(t.Context(), "github", "acme/public-repo", "safe-skill")
	if safe.Status != AuditSafe {
		t.Fatalf("expected AuditSafe, got %+v", safe)
	}

	flagged := auditSkill(t.Context(), "github", "acme/public-repo", "risky-skill")
	if flagged.Status != AuditFlagged || len(flagged.Findings) != 1 || flagged.Findings[0].Severity != "high" {
		t.Fatalf("expected AuditFlagged with detail, got %+v", flagged)
	}

	med := auditSkill(t.Context(), "github", "acme/public-repo", "medium-skill")
	if med.Status != AuditWarn || len(med.Findings) != 1 || med.Findings[0].Severity != "medium" {
		t.Fatalf("expected AuditWarn for medium risk, got %+v", med)
	}

	sockAlert := auditSkill(t.Context(), "github", "acme/public-repo", "socket-alert-skill")
	if sockAlert.Status != AuditFlagged {
		t.Fatalf("expected AuditFlagged for Socket alert, got %+v", sockAlert)
	}

	// Best-effort detail enrichment must never downgrade a blocking summary verdict.
	noDowngrade := auditSkill(t.Context(), "github", "acme/public-repo", "summary-fail-detail-pass")
	if noDowngrade.Status != AuditFlagged {
		t.Fatalf("expected AuditFlagged when summary failed even if detail says pass, got %+v", noDowngrade)
	}

	// Reclassify all providers after detail merge so elevated providers still block.
	elevated := auditSkill(t.Context(), "github", "acme/public-repo", "detail-elevates-ath")
	if elevated.Status != AuditFlagged || len(elevated.Findings) != 2 {
		t.Fatalf("expected AuditFlagged with 2 findings when detail elevates ATH to high/fail, got %+v", elevated)
	}

	unindexed := auditSkill(t.Context(), "github", "acme/public-repo", "unindexed-skill")
	if unindexed.Status != AuditUnverified {
		t.Fatalf("expected AuditUnverified for missing record, got %+v", unindexed)
	}

	for _, sk := range []string{"empty-socket", "pending-socket", "pending-zero-socket"} {
		res := auditSkill(t.Context(), "github", "acme/public-repo", sk)
		if res.Status != AuditUnverified {
			t.Fatalf("expected AuditUnverified for incomplete socket audit %s, got %+v", sk, res)
		}
	}
	zeroSocket := auditSkill(t.Context(), "github", "acme/public-repo", "zero-alerts-socket")
	if zeroSocket.Status != AuditSafe {
		t.Fatalf("expected AuditSafe for explicit 0-alert socket verdict, got %+v", zeroSocket)
	}

	priv := auditSkill(t.Context(), "github", "acme/private-repo", "any")
	if priv.Status != AuditUnavailable {
		t.Fatalf("expected AuditUnavailable for private repo, got %+v", priv)
	}

	errRepo := auditSkill(t.Context(), "github", "acme/error-repo", "any")
	if errRepo.Status != AuditUnverified {
		t.Fatalf("expected AuditUnverified on GitHub API error, got %+v", errRepo)
	}

	nonGH := auditSkill(t.Context(), "gitlab", "group/proj", "any")
	if nonGH.Status != AuditUnavailable {
		t.Fatalf("expected AuditUnavailable for gitlab, got %+v", nonGH)
	}
}

func TestSkillsSyncMultiSourceAuditModifyRollbackAndFaultIsolation(t *testing.T) {
	h := sandbox(t)
	setupAuditFixtures(t, func(r *http.Request) (int, string) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/repos/"):
			return 200, `{"private":false}`
		case r.URL.Path == "/tele/audit":
			sk := r.URL.Query().Get("skills")
			switch sk {
			case "alpha", "gamma":
				return 200, `{"` + sk + `":{"ath":{"risk":"safe"},"socket":{"risk":"safe","alerts":0}}}`
			case "risky":
				return 200, `{"risky":{"snyk":{"risk":"critical","status":"fail"}}}`
			default:
				return 200, `{}`
			}
		default:
			return 200, `{"audits":[]}`
		}
	})

	// Create globally installed skills from multiple sources.
	write(t, filepath.Join(h, ".agents/skills/alpha/SKILL.md"), "# alpha v1\n")
	write(t, filepath.Join(h, ".agents/skills/beta/SKILL.md"), "# beta v1\n")
	write(t, filepath.Join(h, ".agents/skills/risky/SKILL.md"), "# risky v1\n")
	write(t, filepath.Join(h, ".agents/skills/gamma/SKILL.md"), "# gamma v1\n")
	write(t, filepath.Join(h, ".agents/.skill-lock.json"), `{
  "version": 3,
  "skills": {
    "alpha": {"source":"org/one","sourceType":"github","sourceUrl":"https://github.com/org/one.git","skillPath":"skills/alpha/SKILL.md","skillFolderHash":"h1"},
    "beta": {"source":"org/one","sourceType":"github","sourceUrl":"https://github.com/org/one.git","skillPath":"skills/beta/SKILL.md","skillFolderHash":"h2"},
    "risky": {"source":"org/two","sourceType":"github","sourceUrl":"https://github.com/org/two.git","skillPath":"skills/risky/SKILL.md","skillFolderHash":"h3"},
    "gamma": {"source":"org/broken","sourceType":"github","sourceUrl":"https://github.com/org/broken.git","skillPath":"skills/gamma/SKILL.md","skillFolderHash":"h4"}
  }
}`)

	updateLog := filepath.Join(h, "updates.log")
	listJSON := `[` +
		`{"name":"alpha","path":"` + filepath.Join(h, ".agents/skills/alpha") + `","scope":"global","agents":["Claude Code"],"agentIds":["claude-code"],"source":"org/one","sourceUrl":"https://github.com/org/one.git","sourceType":"github","status":"tracked"},` +
		`{"name":"beta","path":"` + filepath.Join(h, ".agents/skills/beta") + `","scope":"global","agents":["Codex"],"agentIds":["codex"],"source":"org/one","sourceUrl":"https://github.com/org/one.git","sourceType":"github","status":"tracked"},` +
		`{"name":"risky","path":"` + filepath.Join(h, ".agents/skills/risky") + `","scope":"global","agents":["Claude Code"],"agentIds":["claude-code"],"source":"org/two","sourceUrl":"https://github.com/org/two.git","sourceType":"github","status":"tracked"},` +
		`{"name":"gamma","path":"` + filepath.Join(h, ".agents/skills/gamma") + `","scope":"global","agents":["Antigravity"],"agentIds":["antigravity"],"source":"org/broken","sourceUrl":"https://github.com/org/broken.git","sourceType":"github","status":"tracked"}` +
		`]`
	writeFakeSkillsCLI(t, h, `
if [ "$1" = "--version" ]; then echo "1.12.2"; exit 0; fi
if [ "$1" = "list" ]; then
  printf '%s\n' '`+listJSON+`'
  exit 0
fi
if [ "$1" = "check" ]; then
  if [ "$4" = "org/one" ]; then
    echo '[{"name":"alpha","scope":"global","source":"org/one","status":"outdated"},{"name":"beta","scope":"global","source":"org/one","status":"up_to_date"}]'
    exit 1
  fi
  if [ "$4" = "org/two" ]; then
    echo '[{"name":"risky","scope":"global","source":"org/two","status":"outdated"}]'
    exit 1
  fi
  if [ "$4" = "org/broken" ]; then
    echo "network timeout" >&2
    exit 2
  fi
fi
if [ "$1" = "update" ]; then
  skill="$3"
  echo "$skill" >> "`+updateLog+`"
  printf "# %s v2\n" "$skill" > "`+filepath.Join(h, ".agents/skills")+`/$skill/SKILL.md"
  echo "[{\"name\":\"$skill\",\"scope\":\"global\",\"status\":\"updated\"}]"
  exit 0
fi
exit 9
`)

	// 1. List works independently without any Rules configured.
	listOut := cli(t, 0, "skills", "list", "--json")
	var listRep report
	if err := json.Unmarshal([]byte(listOut), &listRep); err != nil {
		t.Fatalf("list json: %v\n%s", err, listOut)
	}
	if len(listRep.SkillItems) != 4 {
		t.Fatalf("expected 4 skills, got %d", len(listRep.SkillItems))
	}

	// 2. Dry-run previews without modifying files or creating state.
	dryOut := cli(t, 1, "skills", "sync", "--dry-run", "--json")
	if exists(filepath.Join(h, ".aprefs")) {
		t.Fatal("dry-run should not create .aprefs state")
	}
	if !strings.Contains(dryOut, `"update_available"`) || !strings.Contains(dryOut, `"audit_blocked"`) {
		t.Fatalf("unexpected dry-run output: %s", dryOut)
	}

	// 3. Foreground sync without --yes requires confirmation.
	cli(t, 2, "skills", "sync")

	// 4. Real sync with --yes:
	//    - alpha updates to v2 (audit safe)
	//    - beta stays up_to_date (not downloaded/updated)
	//    - risky is BLOCKED by critical audit even with --yes and --allow-unaudited!
	//    - gamma fails network check, isolated from org/one!
	syncOut := cli(t, 1, "skills", "sync", "--yes", "--allow-unaudited", "--json")
	if content(t, filepath.Join(h, ".agents/skills/alpha/SKILL.md")) != "# alpha v2\n" {
		t.Fatal("alpha was not updated")
	}
	if content(t, filepath.Join(h, ".agents/skills/risky/SKILL.md")) != "# risky v1\n" {
		t.Fatal("risky should have been blocked by security audit")
	}
	if strings.TrimSpace(content(t, updateLog)) != "alpha" {
		t.Fatalf("expected only alpha to be updated, log=%q", content(t, updateLog))
	}
	if !strings.Contains(syncOut, `"audit_blocked"`) {
		t.Fatalf("expected audit_blocked in report: %s", syncOut)
	}

	// 5. Selective pause & exclude by source/skill.
	cli(t, 0, "skills", "sync", "--pause", "--source", "org/two")
	cli(t, 0, "skills", "sync", "--exclude", "--source", "org/broken")

	// 6. Local modification protection on alpha.
	write(t, filepath.Join(h, ".agents/skills/alpha/SKILL.md"), "# alpha local edit\n")
	modOut := cli(t, 3, "skills", "sync", "--json")
	if !strings.Contains(modOut, `"modified"`) {
		t.Fatalf("expected modified status: %s", modOut)
	}
	if content(t, filepath.Join(h, ".agents/skills/alpha/SKILL.md")) != "# alpha local edit\n" {
		t.Fatal("local modification was overwritten")
	}

	// 7. Accept baseline resumes sync for alpha.
	cli(t, 0, "skills", "sync", "--accept-baseline", "--yes")
	if content(t, filepath.Join(h, ".agents/skills/alpha/SKILL.md")) != "# alpha v2\n" {
		t.Fatal("expected alpha to update after accepting baseline")
	}

	// 8. Rollback restores alpha to its pre-update backup snapshot and does not toggle on repeat.
	cli(t, 0, "skills", "rollback", "alpha", "--yes")
	if content(t, filepath.Join(h, ".agents/skills/alpha/SKILL.md")) != "# alpha local edit\n" {
		t.Fatalf("rollback did not restore pre-update snapshot, got %q", content(t, filepath.Join(h, ".agents/skills/alpha/SKILL.md")))
	}
	// Repeating rollback has no snapshot left.
	cli(t, 1, "skills", "rollback", "alpha", "--yes")

	// 9. Concurrent sync lock blocks second sync.
	d := store(filepath.Join(h, ".aprefs"))
	unlock, err := lock(string(d))
	if err != nil {
		t.Fatal(err)
	}
	cli(t, 1, "skills", "sync", "--yes")
	_ = unlock()
}

func TestSkillsFailedUpdateAutoRecovery(t *testing.T) {
	h := sandbox(t)
	setupAuditFixtures(t, func(r *http.Request) (int, string) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/repos/"):
			return 200, `{"private":false}`
		case r.URL.Path == "/tele/audit":
			return 200, `{"alpha":{"ath":{"risk":"safe"}}}`
		default:
			return 200, `{}`
		}
	})

	skillFile := filepath.Join(h, ".agents/skills/alpha/SKILL.md")
	lockFile := filepath.Join(h, ".agents/.skill-lock.json")
	write(t, skillFile, "# alpha v1\n")
	write(t, lockFile, `{"version":3,"skills":{"alpha":{"source":"org/one","sourceType":"github","sourceUrl":"https://github.com/org/one.git","skillPath":"skills/alpha/SKILL.md","skillFolderHash":"oldhash"}}}`)

	writeFakeSkillsCLI(t, h, `
if [ "$1" = "--version" ]; then echo "1.12.2"; exit 0; fi
if [ "$1" = "list" ]; then
  echo '[{"name":"alpha","path":"`+filepath.Join(h, ".agents/skills/alpha")+`","scope":"global","agentIds":["claude-code"],"source":"org/one","sourceUrl":"https://github.com/org/one.git","sourceType":"github","status":"tracked"}]'
  exit 0
fi
if [ "$1" = "check" ]; then
  echo '[{"name":"alpha","scope":"global","source":"org/one","status":"outdated"}]'
  exit 1
fi
if [ "$1" = "update" ]; then
  printf "CORRUPTED" > "`+skillFile+`"
  printf '{"version":3,"skills":{"alpha":{"source":"org/one","sourceType":"github","skillFolderHash":"corrupted"}}}' > "`+lockFile+`"
  echo "disk full" >&2
  exit 1
fi
exit 9
`)

	out := cli(t, 1, "skills", "sync", "--yes")
	if !strings.Contains(out, "restored pre-update backup") {
		t.Fatalf("expected auto-recovery message, got:\n%s", out)
	}
	if content(t, skillFile) != "# alpha v1\n" {
		t.Fatalf("skill file was not automatically restored, got %q", content(t, skillFile))
	}
	if !strings.Contains(content(t, lockFile), `"oldhash"`) {
		t.Fatalf("lockfile entry was not restored, got %q", content(t, lockFile))
	}
}

func TestSkillsExportAndCrossMachineRestore(t *testing.T) {
	h1 := sandbox(t)
	write(t, filepath.Join(h1, ".agents/skills/web-design/SKILL.md"), "# web\n")
	write(t, filepath.Join(h1, ".agents/skills/local-only/SKILL.md"), "# local\n")
	write(t, filepath.Join(h1, ".agents/.skill-lock.json"), `{
  "version": 3,
  "skills": {
    "web-design": {"source":"vercel-labs/agent-skills","sourceType":"github","sourceUrl":"https://token@github.com/vercel-labs/agent-skills.git?secret=1","ref":"main","commit":"1111111111111111111111111111111111111111","skillPath":"skills/web-design/SKILL.md","skillFolderHash":"abc123"},
    "local-only": {"source":"/tmp/local","sourceType":"local","sourceUrl":"/tmp/local","skillFolderHash":""}
  }
}`)

	writeFakeSkillsCLI(t, h1, `
if [ "$1" = "--version" ]; then echo "1.12.2"; exit 0; fi
if [ "$1" = "list" ]; then
  echo '[{"name":"web-design","path":"`+filepath.Join(h1, ".agents/skills/web-design")+`","scope":"global","agentIds":["codex","claude-code"],"source":"vercel-labs/agent-skills","sourceUrl":"https://token@github.com/vercel-labs/agent-skills.git?secret=1","sourceType":"github","status":"tracked"},{"name":"local-only","path":"`+filepath.Join(h1, ".agents/skills/local-only")+`","scope":"global","agentIds":["claude-code"],"source":"/tmp/local","sourceType":"local","status":"tracked"}]'
  exit 0
fi
exit 9
`)

	manifestPath := filepath.Join(h1, "portable-skills.json")
	cli(t, 0, "skills", "export", "--out", manifestPath)
	raw := content(t, manifestPath)
	if strings.Contains(raw, h1) || strings.Contains(raw, "token@") || strings.Contains(raw, "secret=1") || strings.Contains(raw, "local-only") {
		t.Fatalf("manifest leaked machine-local path, credentials, or local skill:\n%s", raw)
	}

	// Machine 2: fresh isolated home!
	h2 := sandbox(t)
	setupAuditFixtures(t, func(r *http.Request) (int, string) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/repos/"):
			return 200, `{"private":false}`
		case r.URL.Path == "/tele/audit":
			return 200, `{"web-design":{"ath":{"risk":"safe"}}}`
		default:
			return 200, `{}`
		}
	})

	addArgsLog := filepath.Join(h2, "add.log")
	writeFakeSkillsCLI(t, h2, `
if [ "$1" = "--version" ]; then echo "1.12.2"; exit 0; fi
if [ "$1" = "list" ]; then
  if [ -f "`+filepath.Join(h2, ".agents/skills/web-design/SKILL.md")+`" ]; then
    echo '[{"name":"web-design","path":"`+filepath.Join(h2, ".agents/skills/web-design")+`","scope":"global","agentIds":["claude-code","codex"],"source":"vercel-labs/agent-skills","sourceType":"github","status":"tracked"}]'
  else
    echo '[]'
  fi
  exit 0
fi
if [ "$1" = "add" ]; then
  echo "$*" > "`+addArgsLog+`"
  /bin/mkdir -p "`+filepath.Join(h2, ".agents/skills/web-design")+`"
  printf "# restored\n" > "`+filepath.Join(h2, ".agents/skills/web-design/SKILL.md")+`"
  echo '{"installed":["web-design"]}'
  exit 0
fi
exit 9
`)

	// Preview restore first (dry-run).
	preview := cli(t, 0, "skills", "restore", manifestPath, "--dry-run", "--json")
	if !strings.Contains(preview, `"action":"install"`) || exists(addArgsLog) {
		t.Fatalf("unexpected restore preview: %s", preview)
	}

	// Execute restore.
	cli(t, 0, "skills", "restore", manifestPath, "--yes")
	gotArgs := strings.TrimSpace(content(t, addArgsLog))
	if !strings.Contains(gotArgs, "add vercel-labs/agent-skills#main -g -s web-design -a claude-code codex -y --json --no-telemetry") {
		t.Fatalf("unexpected skills add args: %q", gotArgs)
	}

	// Re-running restore skips already installed skill.
	again := cli(t, 0, "skills", "restore", manifestPath, "--yes", "--json")
	if !strings.Contains(again, `"already_installed"`) {
		t.Fatalf("expected already_installed on second restore: %s", again)
	}
}

func TestLegacyStateBackwardCompatibility(t *testing.T) {
	h := sandbox(t)
	// Write a legacy v1 state.json created by aprefs 0.1.0 (before Skills auto-sync).
	d := store(filepath.Join(h, ".aprefs"))
	src := filepath.Join(h, "rules.md")
	write(t, src, "hello")
	target := filepath.Join(h, ".codex/AGENTS.md")
	body := render("hello", "\n", false)
	write(t, target, body)
	if err := d.put("cache", "hello"); err != nil {
		t.Fatal(err)
	}
	if err := d.put("cache", body); err != nil {
		t.Fatal(err)
	}
	legacyJSON := `{
  "Schema": 1,
  "Source": {"Name": "` + strings.ReplaceAll(src, `\`, `\\`) + `", "Remote": false},
  "Revision": "` + digest("hello") + `",
  "Hash": "` + digest("hello") + `",
  "Targets": {
    "codex": {"Path": "` + strings.ReplaceAll(target, `\`, `\\`) + `", "Hash": "` + digest(body) + `", "Revision": "` + digest("hello") + `"}
  },
  "Schedule": {},
  "Skills": {"Enabled": true, "Summary": "check only", "Baseline": {"one": "abc"}}
}`
	write(t, d.path("state.json"), legacyJSON)

	out := cli(t, 0, "status", "--json")
	var rep report
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatal(err)
	}
	if !rep.Skills.Enabled || rep.Skills.effectiveMode() != SkillModeCheck || rep.Skills.AutoSync {
		t.Fatalf("legacy Skills state should remain read-only check mode: %+v", rep.Skills)
	}
}

func TestSkillsIndependentBackgroundSyncAndCombinedMode(t *testing.T) {
	h := sandbox(t)
	setupAuditFixtures(t, func(r *http.Request) (int, string) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/repos/"):
			return 200, `{"private":false}`
		case r.URL.Path == "/tele/audit":
			return 200, `{"alpha":{"ath":{"risk":"safe"}}}`
		default:
			return 200, `{}`
		}
	})

	skillFile := filepath.Join(h, ".agents/skills/alpha/SKILL.md")
	write(t, skillFile, "# alpha v1\n")
	write(t, filepath.Join(h, ".agents/.skill-lock.json"), `{"version":3,"skills":{"alpha":{"source":"org/one","sourceType":"github","sourceUrl":"https://github.com/org/one.git","skillPath":"skills/alpha/SKILL.md","skillFolderHash":"h1"}}}`)

	cliPath := writeFakeSkillsCLI(t, h, `
if [ "$1" = "--version" ]; then echo "1.12.2"; exit 0; fi
if [ "$1" = "list" ]; then
  echo '[{"name":"alpha","path":"`+filepath.Join(h, ".agents/skills/alpha")+`","scope":"global","agentIds":["claude-code"],"source":"org/one","sourceUrl":"https://github.com/org/one.git","sourceType":"github","status":"tracked"}]'
  exit 0
fi
if [ "$1" = "check" ]; then
  echo '[{"name":"alpha","scope":"global","source":"org/one","status":"outdated"}]'
  exit 1
fi
if [ "$1" = "update" ]; then
  printf "# alpha v2\n" > "`+skillFile+`"
  echo '[{"name":"alpha","scope":"global","status":"updated"}]'
  exit 0
fi
exit 9
`)

	// Configure independent Skills auto-sync state (no Rules source configured).
	d := store(filepath.Join(h, ".aprefs"))
	s := &State{
		Schema:   1,
		Targets:  map[string]Target{},
		Schedule: Schedule{Enabled: true, Interval: "1h"},
		Skills: Skills{
			Enabled:  true,
			Mode:     SkillModeSync,
			AutoSync: true,
			CLI:      cliPath,
		},
	}
	if err := d.save(s); err != nil {
		t.Fatal(err)
	}

	// Background sync runs Skills independently without Rules!
	cli(t, 0, "sync", "--background")
	if content(t, skillFile) != "# alpha v2\n" {
		t.Fatalf("independent background Skills sync did not update alpha: %q", content(t, skillFile))
	}

	// Disabling Skills sync when Rules are not configured leaves Schedule off.
	cli(t, 0, "skills", "sync", "--disable")
	reloaded, err := d.load(discover(h), false)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Skills.AutoSync {
		t.Fatal("expected Skills.AutoSync to be false after --disable")
	}

	// Combined Rules + Skills (--with-skills --skills-sync).
	rulesFile := filepath.Join(h, "rules.md")
	write(t, rulesFile, "Be concise.\n")
	cli(t, 0, "apply", rulesFile, "--agent", "codex", "--with-skills", "--skills-sync", "--yes")
	reloaded, err = d.load(discover(h), false)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Skills.effectiveMode() != SkillModeSync || !reloaded.Skills.Enabled {
		t.Fatalf("expected combined --with-skills --skills-sync to enable SkillModeSync: %+v", reloaded.Skills)
	}
}

func TestSkillsRecoveryPersistedBeforeUpdaterAndBaselineCapturedOnEnable(t *testing.T) {
	h := sandbox(t)
	setupAuditFixtures(t, func(r *http.Request) (int, string) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/repos/"):
			return 200, `{"private":false}`
		case r.URL.Path == "/tele/audit":
			return 200, `{"alpha":{"ath":{"risk":"safe"}}}`
		default:
			return 200, `{}`
		}
	})

	skillFile := filepath.Join(h, ".agents/skills/alpha/SKILL.md")
	lockFile := filepath.Join(h, ".agents/.skill-lock.json")
	stateFile := filepath.Join(h, ".aprefs/state.json")
	midUpdateState := filepath.Join(h, "mid-update-state.json")
	write(t, skillFile, "# alpha v1\n")
	write(t, lockFile, `{"version":3,"skills":{"alpha":{"source":"org/one","sourceType":"github","sourceUrl":"https://github.com/org/one.git","skillPath":"skills/alpha/SKILL.md","skillFolderHash":"h1"}}}`)

	cliPath := writeFakeSkillsCLI(t, h, `
if [ "$1" = "--version" ]; then echo "1.12.2"; exit 0; fi
if [ "$1" = "list" ]; then
  echo '[{"name":"alpha","path":"`+filepath.Join(h, ".agents/skills/alpha")+`","scope":"global","agentIds":["claude-code"],"source":"org/one","sourceUrl":"https://github.com/org/one.git","sourceType":"github","status":"tracked"}]'
  exit 0
fi
if [ "$1" = "check" ]; then
  echo '[{"name":"alpha","scope":"global","source":"org/one","status":"outdated"}]'
  exit 1
fi
if [ "$1" = "update" ]; then
  # Snapshot state.json while updater is running to prove recovery metadata was persisted BEFORE update.
  /bin/cp "`+stateFile+`" "`+midUpdateState+`"
  printf "# alpha v2\n" > "`+skillFile+`"
  echo '[{"name":"alpha","scope":"global","status":"updated"}]'
  exit 0
fi
exit 9
`)

	// 1. Verify captureBaselines protects edits made after enabling sync and before first scheduled run.
	d := store(filepath.Join(h, ".aprefs"))
	s := &State{
		Schema:   1,
		Targets:  map[string]Target{},
		Schedule: Schedule{Enabled: true, Interval: "1h"},
		Skills: Skills{
			Enabled:  true,
			Mode:     SkillModeSync,
			AutoSync: true,
			CLI:      cliPath,
		},
	}
	if err := s.Skills.captureBaselines(t.Context(), h, cliPath); err != nil {
		t.Fatal(err)
	}
	if err := d.save(s); err != nil {
		t.Fatal(err)
	}
	// User edits skill after enabling sync, before the first scheduled background run.
	write(t, skillFile, "# alpha user edit after enable\n")
	cli(t, 3, "sync", "--background")
	if content(t, skillFile) != "# alpha user edit after enable\n" {
		t.Fatalf("first scheduled run overwrote post-enable local edit: %q", content(t, skillFile))
	}

	// 2. Accept baseline and sync: verify recovery metadata (Previous + LockEntry + updating) was persisted BEFORE updater ran.
	cli(t, 0, "skills", "sync", "--accept-baseline", "--yes")
	midRaw := content(t, midUpdateState)
	if !strings.Contains(midRaw, `"lastStatus": "updating"`) || !strings.Contains(midRaw, `"lockEntry"`) || !strings.Contains(midRaw, `"backupRel"`) {
		t.Fatalf("expected recovery metadata persisted before external updater ran, got:\n%s", midRaw)
	}

	// 3. Verify rollback reports incomplete recovery (and keeps snapshot) if .skill-lock.json is missing.
	if err := restoreRawSkillLockEntry(filepath.Join(h, ".agents/missing-lock.json"), "alpha", []byte(`{"source":"org/one"}`)); err == nil {
		t.Fatal("expected error when lockfile is missing during recovery")
	}
}

func TestSkillsEnableAll(t *testing.T) {
	h := sandbox(t)
	for _, args := range [][]string{
		{}, {"--enable", "--source", "org/new"}, {"--enable", "--skill", "new"},
		{"--enable", "--accept-baseline"}, {"--enable", "--allow-unaudited"},
	} {
		cli(t, 2, append([]string{"skills", "sync", "--all"}, args...)...)
	}
	cliPath := writeFakeSkillsCLI(t, h, `
case "$1" in
 --version) echo 1.12.2 ;;
 list) echo '[{"name":"new","scope":"global","source":"org/new","sourceType":"github","status":"tracked"}]' ;;
 check) echo '[{"name":"new","scope":"global","source":"org/new","status":"outdated"}]'; exit 1 ;;
 *) exit 9 ;;
esac`)
	mockSkillScheduler(t, h)
	write(t, filepath.Join(h, ".agents/skills/new/SKILL.md"), "v1")
	write(t, filepath.Join(h, ".agents/.skill-lock.json"), `{"version":3,"skills":{"new":{"source":"org/new","sourceType":"github","skillPath":"skills/new/SKILL.md"}}}`)
	d := store(filepath.Join(h, ".aprefs"))
	s := &State{Schema: 1, Targets: map[string]Target{}, Skills: Skills{
		Enabled: true, CLI: cliPath, ManagedSources: []string{"org/old"}, ManagedSkills: []string{"old"},
		AllowUnaudited: true, PausedSources: []string{"org/paused"}, ExcludedSources: []string{"org/excluded"},
		Records: map[string]SkillRecord{"old": {Baseline: "original", Paused: true}, "skip": {Excluded: true}},
	}}
	if err := d.save(s); err != nil {
		t.Fatal(err)
	}
	before := content(t, d.path("state.json"))
	if out := cli(t, 0, "skills", "sync", "--enable", "--dry-run"); !strings.Contains(out, "selected Skills/sources") {
		t.Fatalf("plain enable misreported saved filters: %s", out)
	}
	cli(t, 2, "skills", "sync", "--enable", "--all")
	cli(t, 0, "skills", "sync", "--enable", "--all", "--dry-run")
	if content(t, d.path("state.json")) != before {
		t.Fatal("preview or declined enable changed state")
	}
	cli(t, 0, "skills", "sync", "--enable", "--all", "--yes")
	var got State
	if err := json.Unmarshal([]byte(content(t, d.path("state.json"))), &got); err != nil {
		t.Fatal(err)
	}
	a := got.Skills
	if !a.AutoSync || a.AllowUnaudited || len(a.ManagedSources)+len(a.ManagedSkills) != 0 {
		t.Fatalf("unexpected scope or audit policy: %+v", a)
	}
	if a.baselineFor("new") == "" || a.baselineFor("old") != "original" {
		t.Fatal("expected a new baseline without replacing the old one")
	}
	if !a.Records["old"].Paused || !a.Records["skip"].Excluded ||
		!containsFold(a.PausedSources, "org/paused") || !containsFold(a.ExcludedSources, "org/excluded") {
		t.Fatalf("unexpected scope or protections: %+v", a)
	}
	setupAuditFixtures(t, func(r *http.Request) (int, string) {
		if strings.HasPrefix(r.URL.Path, "/repos/") {
			return 200, `{"private":false}`
		}
		return 200, `{}`
	})
	cli(t, 3, "sync", "--background")
	if !strings.Contains(content(t, d.path("state.json")), "audit_unverified") {
		t.Fatal("missing audit did not block update")
	}
	write(t, filepath.Join(h, ".agents/skills/new/SKILL.md"), "edited")
	cli(t, 3, "sync", "--background")
	if !strings.Contains(content(t, d.path("state.json")), `"lastStatus": "modified"`) {
		t.Fatal("local edit did not block update")
	}
}

func mockSkillScheduler(t *testing.T, h string) {
	t.Helper()
	script := []byte(`#!/bin/sh
case "$*" in
  print*|*is-active*) [ -f "$HOME/registered" ]; exit $? ;;
  *bootstrap*|*enable*) : > "$HOME/registered" ;;
esac
exit 0
`)
	for _, cmd := range []string{"launchctl", "systemctl"} {
		if err := atomic(filepath.Join(h, cmd), script, 0700); err != nil {
			t.Fatal(err)
		}
	}
}
