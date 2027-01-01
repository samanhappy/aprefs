package app

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestScheduledSkillsFindsSiblingNode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix shebang")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	path := t.TempDir()
	t.Setenv("PATH", path)
	bin := t.TempDir()
	for name, script := range map[string]string{"skills": "#!/usr/bin/env node\n", "node": "#!/bin/sh\necho 1.12.2\n"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := verifySkillsCLI(t.Context(), home, filepath.Join(bin, "skills")); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("PATH") != path {
		t.Fatal("changed parent PATH")
	}
}
