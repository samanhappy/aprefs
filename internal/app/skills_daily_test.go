package app

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

func TestDailySkillsArguments(t *testing.T) {
	sandbox(t)
	for _, args := range []string{"info", "pause", "resume", "auto maybe", "auto off --interval 1h", "auto on --interval 0s", "update a b", "check --yes", "update --allow-unaudited", "auto on --accept-baseline"} {
		cli(t, 2, append([]string{"skills"}, strings.Fields(args)...)...)
	}
	for _, cmd := range []string{"auto", "status", "pause", "resume", "check", "update", "info"} {
		if !strings.Contains(cli(t, 0, "skills", cmd, "--help"), "skills "+cmd) {
			t.Fatal(cmd)
		}
	}
}

func TestDailySkillsLifecycle(t *testing.T) {
	h := sandbox(t)
	mockSkillScheduler(t, h)
	setupAuditFixtures(t, func(r *http.Request) (int, string) {
		if strings.HasPrefix(r.URL.Path, "/repos/") {
			return 200, `{"private":false}`
		}
		if r.URL.Path == "/tele/audit" {
			return 200, `{"alpha":{"ath":{"risk":"safe"}}}`
		}
		return 200, `{}`
	})
	for _, name := range []string{"alpha", "beta"} {
		write(t, filepath.Join(h, ".agents/skills", name, "SKILL.md"), "v1")
	}
	write(t, filepath.Join(h, ".agents/.skill-lock.json"), `{"version":3,"skills":{"alpha":{"source":"org/repo","sourceType":"github","commit":"abc123"},"beta":{"source":"org/repo","sourceType":"github"}}}`)
	writeFakeSkillsCLI(t, h, `
case "$1" in
 --version) echo 1.12.2 ;;
 list) echo '[{"name":"alpha","scope":"global"},{"name":"beta","scope":"global"}]' ;;
 check) echo '[{"name":"alpha","scope":"global","source":"org/repo","status":"outdated"},{"name":"beta","scope":"global","source":"org/repo","status":"outdated"}]'; exit 1 ;;
 update) echo "$3" >> "$HOME/updates"; echo v2 > "$HOME/.agents/skills/$3/SKILL.md"; echo '[{"name":"alpha","scope":"global","status":"updated"}]' ;;
 *) exit 9 ;;
esac`)
	run := func(code int, args string) string {
		t.Helper()
		return cli(t, code, append([]string{"skills"}, strings.Fields(args)...)...)
	}
	expect := func(out, part string) {
		t.Helper()
		if !strings.Contains(out, part) {
			t.Fatalf("missing %q in %s", part, out)
		}
	}
	expect(run(0, "auto"), "off")
	expect(run(0, "status"), "2 installed")
	expect(run(0, "info alpha"), "abc123")
	expect(run(3, "check"), "audit unavailable")
	expect(run(0, "check alpha"), "update ready")
	expect(run(1, "info missing"), "skills list")
	if exists(filepath.Join(h, ".aprefs")) {
		t.Fatal("read-only commands created state")
	}
	run(2, "auto on")
	run(2, "update alpha")
	run(0, "auto on --interval 6h --yes")
	expect(run(0, "auto on --dry-run"), "6h0m0s")
	expect(run(0, "auto"), "on · every 6h")
	state := filepath.Join(h, ".aprefs/state.json")
	before := content(t, state)
	run(1, "update missing")
	run(1, "pause missing")
	run(3, "check")
	if content(t, state) != before {
		t.Fatal("check or typo changed state")
	}
	run(0, "pause ALPHA")
	expect(run(0, "info alpha"), "Policy          paused")
	run(1, "update alpha")
	run(0, "resume alpha")
	// A saved exception for advanced sync must not relax daily commands.
	var saved State
	if err := json.Unmarshal([]byte(content(t, state)), &saved); err != nil {
		t.Fatal(err)
	}
	saved.Skills.AllowUnaudited = true
	if err := store(filepath.Dir(state)).save(&saved); err != nil {
		t.Fatal(err)
	}
	run(3, "check beta")
	run(3, "update beta")
	expect(run(0, "info beta"), "https://skills.sh/org/repo/beta")
	run(0, "update alpha")
	write(t, filepath.Join(h, ".agents/skills/alpha/SKILL.md"), "local")
	run(3, "update")
	expect(run(0, "status"), "local changes")
	if content(t, filepath.Join(h, "updates")) != "alpha\n" {
		t.Fatal("unexpected skill update")
	}
	run(0, "auto off")
	expect(run(0, "auto"), "off")
	expect(run(0, "list"), "auto-update off")
}
