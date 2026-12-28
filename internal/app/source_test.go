package app

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestGitHub(t *testing.T) {
	h := sandbox(t)
	for _, n := range []string{"owner/repo", "https://github.com/owner/repo.git", "https://github.com/owner/repo/"} {
		s, e := parseSource(n, "topic/one", "rules/global.md")
		if e != nil || !s.Remote || s.Name != "owner/repo" {
			t.Fatal(n, e)
		}
	}
	for _, n := range []string{"https://example.org/o/r", "https://github.com/a/b/extra", "https://github.com/a/..", "https://user@github.com/a/b"} {
		if _, e := parseSource(n, "", ""); e == nil {
			t.Fatal(n)
		}
	}
	for _, p := range []string{"../a.md", "/a.md", "a\\b.md", "file.js"} {
		if _, e := parseSource("a/b", "", p); e == nil {
			t.Fatal(p)
		}
	}
	old := api
	t.Cleanup(func() { api = old })
	sha := strings.Repeat("a", 40)
	status := 200
	downloads := 0
	t.Setenv("GH_TOKEN", "test-only")
	api = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		if r.Host != "api.github.com" || r.Header.Get("Authorization") != "Bearer test-only" {
			t.Fatal("invalid request")
		}
		code := status
		body := `{"sha":"` + sha + `"}`
		if strings.Contains(r.URL.Path, "contents/") {
			downloads++
			if r.URL.Query().Get("ref") != sha {
				t.Fatal("not pinned")
			}
			if strings.HasSuffix(r.URL.Path, "global.md") {
				code = 404
			}
			body = fmt.Sprintf(`{"type":"file","encoding":"base64","content":"%s"}`, base64.StdEncoding.EncodeToString([]byte("safe")))
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	})}
	cli(t, 1, "apply", "owner/repo", "--agent", "codex", "--with-skills", "-y")
	cli(t, 0, "apply", "owner/repo", "--with-skills=false", "-y")
	if strings.Contains(content(t, filepath.Join(h, ".aprefs/state.json")), `"Enabled": true`) {
		t.Fatal("expected --with-skills=false to disable Skills")
	}
	cli(t, 0, "sync")
	if downloads != 2 {
		t.Fatal(downloads)
	}
	p := filepath.Join(h, ".codex/AGENTS.md")
	saved := content(t, p)
	status = 429
	cli(t, 1, "sync")
	if strings.Contains(content(t, filepath.Join(h, ".aprefs/state.json")), "test-only") {
		t.Fatal("credential stored")
	}
	status = 503
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := (Source{Name: "owner/repo", Remote: true}).resolve(ctx, "", ""); err == nil {
		t.Fatal("offline")
	}
	if saved != content(t, p) {
		t.Fatal("changed on failure")
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	status = 200
	cli(t, 3, "sync")
}
