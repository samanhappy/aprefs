package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type agent struct {
	Name, Path string
	Detected   bool
	Warnings   []string
}

func discover(home string) []agent {
	var agents []agent
	for _, spec := range []struct {
		name, command, env, dir, filename string
		others                            []string
	}{
		{"claude-code", "claude", "CLAUDE_CONFIG_DIR", ".claude", "CLAUDE.md", []string{"rules"}},
		{"codex", "codex", "CODEX_HOME", ".codex", "AGENTS.md", []string{"AGENTS.override.md"}},
		{"antigravity", "agy", "", ".gemini", "config/GEMINI.md", []string{"AGENTS.md", "GEMINI.md", "config/AGENTS.md", "config/rules"}},
	} {
		dir := filepath.Join(home, spec.dir)
		if v := os.Getenv(spec.env); v != "" {
			dir = filepath.Clean(v)
		}
		_, err := exec.LookPath(spec.command)
		a := agent{Name: spec.name, Path: filepath.Join(dir, spec.filename), Detected: err == nil}
		if info, e := os.Stat(dir); e == nil && info.IsDir() && (spec.name != "antigravity" || exists(filepath.Join(dir, "antigravity")) || exists(filepath.Join(dir, "antigravity-ide"))) {
			a.Detected = true
		}
		for _, other := range spec.others {
			p := filepath.Join(dir, other)
			if exists(p) {
				msg := "additional rules: " + p
				if a.Name == "codex" {
					msg = "AGENTS.override.md may shadow global instructions"
				}
				a.Warnings = append(a.Warnings, msg)
			}
		}
		if a.Name == "claude-code" {
			if f, e := read(a.Path); e == nil && importDirective.MatchString(f.Text) {
				a.Warnings = append(a.Warnings, "existing @ references may load other files")
			}
		}
		if err := safePath(a.Path); err != nil {
			a.Warnings = append(a.Warnings, err.Error())
		}
		for p := a.Path; ; p = filepath.Dir(p) {
			if info, e := os.Stat(p); e == nil {
				if info.Mode().Perm()&0222 == 0 {
					a.Warnings = append(a.Warnings, "read-only: "+p)
				}
				break
			}
			if filepath.Dir(p) == p {
				break
			}
		}
		agents = append(agents, a)
	}
	return agents
}
func exists(p string) bool { _, err := os.Lstat(p); return err == nil }
func selectAgents(args []string) (map[string]bool, error) {
	m := map[string]bool{}
	for _, s := range args {
		switch strings.ToLower(s) {
		case "claude", "claude-code":
			m["claude-code"] = true
		case "agy", "antigravity":
			m["antigravity"] = true
		case "codex":
			m["codex"] = true
		default:
			return nil, fmt.Errorf("unknown agent %q", s)
		}
	}
	return m, nil
}
