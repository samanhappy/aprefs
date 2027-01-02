package app

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const installedTree = `{"truncated":false,"tree":[
 {"path":"skills/demo","type":"tree","mode":"040000","sha":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"},
 {"path":"skills/demo/SKILL.md","type":"blob","mode":"100644","sha":"ce013625030ba8dba906f756967f9e9ca394464a"},
 {"path":"skills/demo/references","type":"tree","mode":"040000"},
 {"path":"skills/demo/references/doc","type":"blob","mode":"100644","sha":"cc628ccd10742baea8241c5924df992b5c019f71"},
 {"path":"skills/demo-other/SKILL.md","type":"blob","mode":"100644"}
]}`

func TestExternalSkillUpdate(t *testing.T) {
	h := sandbox(t)
	dir := filepath.Join(h, ".agents/skills/demo")
	write(t, filepath.Join(dir, "SKILL.md"), "hello\n")
	write(t, filepath.Join(dir, "references/doc"), "world\n")
	lock := globalSkillLockPath(h)
	write(t, lock, `{"version":3,"skills":{"demo":{"source":"org/repo","sourceType":"github","commit":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","skillFolderHash":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","skillPath":"skills/demo/SKILL.md"}}}`)
	lockBefore := content(t, lock)
	bin := writeFakeSkillsCLI(t, h, `
case "$1" in
 --version) echo 1.12.2 ;;
 list) echo '[{"name":"demo","scope":"global","source":"org/repo","sourceType":"github"}]' ;;
 check) echo '[{"name":"demo","scope":"global","source":"org/repo","status":"outdated"}]'; exit 1 ;;
 update) echo updated > "$HOME/.agents/skills/demo/SKILL.md"; echo '[{"name":"demo","scope":"global","status":"updated"}]' ;;
 *) exit 9 ;;
esac`)
	d := store(filepath.Join(h, ".aprefs"))
	// Older syncs already copied the new commit into Records but retained the old hash.
	s := &State{Schema: 1, Targets: map[string]Target{}, Schedule: Schedule{Enabled: true, Interval: "1h"}, Skills: Skills{
		CLI: bin, Enabled: true, AutoSync: true, Mode: SkillModeSync, Baseline: map[string]string{"demo": "old"},
		Records: map[string]SkillRecord{"demo": {Name: "demo", Source: "org/repo", SourceType: "github", Commit: strings.Repeat("a", 40), SkillPath: "skills/demo/SKILL.md", LastStatus: "modified"}},
	}}
	if err := d.save(s); err != nil {
		t.Fatal(err)
	}
	before := content(t, d.path("state.json"))
	tree := installedTree
	treeCode := 200
	editDuringAudit := false
	audit := `{"demo":{"snyk":{"risk":"critical","status":"fail"}}}`
	setupAuditFixtures(t, func(r *http.Request) (int, string) {
		switch r.URL.Path {
		case "/repos/org/repo/git/trees/" + strings.Repeat("a", 40):
			if r.URL.Query().Get("recursive") != "1" {
				t.Fatal("expected recursive tree")
			}
			return treeCode, tree
		case "/repos/org/repo":
			return 200, `{"private":false}`
		case "/tele/audit":
			if editDuringAudit {
				write(t, filepath.Join(dir, "references/doc"), "edited")
			}
			return 200, audit
		case "/api/v1/skills/audit":
			return 200, `{"audits":[]}`
		default:
			return 404, `{}`
		}
	})
	expectProtected := func() {
		t.Helper()
		if out := cli(t, 3, "skills", "check", "demo", "--json"); !strings.Contains(out, `"status":"modified"`) {
			t.Fatal(out)
		}
	}
	for _, bad := range []string{
		strings.Replace(installedTree, "false", "true", 1),
		strings.Replace(installedTree, "bbbb", "cccc", 1),
		strings.Replace(installedTree, "100644", "120000", 1),
		strings.Replace(installedTree, "references/doc", "references/other", 1),
		`{}`,
	} {
		tree = bad
		expectProtected()
	}
	tree = installedTree
	treeCode = 403
	expectProtected()
	treeCode = 200
	for _, badLock := range []string{
		strings.Replace(lockBefore, "org/repo", "org/other", 1),
		strings.Replace(lockBefore, "skills/demo/", "skills/other/", 1),
		strings.Replace(lockBefore, strings.Repeat("a", 40), "main", 1),
	} {
		write(t, lock, badLock)
		expectProtected()
	}
	write(t, lock, lockBefore)
	doc := filepath.Join(dir, "references/doc")
	write(t, doc, "actual local edit")
	expectProtected()
	write(t, doc, "world\n")
	write(t, filepath.Join(dir, "extra"), "personal")
	expectProtected()
	if err := os.Remove(filepath.Join(dir, "extra")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(doc); err != nil {
		t.Fatal(err)
	}
	expectProtected()
	write(t, doc, "world\n")
	if out := cli(t, 3, "skills", "check", "demo", "--json"); !strings.Contains(out, "audit_blocked") {
		t.Fatal(out)
	}
	if content(t, d.path("state.json")) != before {
		t.Fatal("preview changed state")
	}
	cli(t, 3, "sync", "--background")
	var saved State
	if err := json.Unmarshal([]byte(content(t, d.path("state.json"))), &saved); err != nil {
		t.Fatal(err)
	}
	hash, err := treeHashDir(dir)
	rec := saved.Skills.Records["demo"]
	if err != nil || rec.Baseline != hash || saved.Skills.Baseline["demo"] != hash || rec.LastStatus != "audit_blocked" || content(t, lock) != lockBefore || content(t, filepath.Join(dir, "SKILL.md")) != "hello\n" {
		t.Fatalf("audit or baseline: %+v", rec)
	}
	audit = `{"demo":{"ath":{"risk":"safe"}}}`
	editDuringAudit = true
	cli(t, 3, "sync", "--background")
	if content(t, doc) != "edited" || content(t, filepath.Join(dir, "SKILL.md")) != "hello\n" {
		t.Fatal("edit during audit was overwritten")
	}
	editDuringAudit = false
	write(t, doc, "world\n")
	cli(t, 0, "sync", "--background")
	if content(t, filepath.Join(dir, "SKILL.md")) != "updated\n" {
		t.Fatal("verified update did not reach official CLI")
	}
}
