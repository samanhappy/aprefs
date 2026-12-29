package app

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

// ResourceKind identifies a managed preference resource domain.
// Only ResourceRules and check-only ResourceSkills are active today;
// future resources (e.g. MCP, subagents) extend this enum cleanly.
type ResourceKind string

const (
	ResourceRules  ResourceKind = "rules"
	ResourceSkills ResourceKind = "skills"
)

// Capabilities declares what a given agent supports for rule management.
type Capabilities struct {
	GlobalRules       bool
	SupportsImports   bool // interprets @file import directives in Markdown rules
	SupportsWholeFile bool
	MaxRuleChars      int // soft character limit (0 = unlimited)
	MaxRuleBytes      int // soft byte limit (0 = unlimited)
}

// PathEnv describes an environment variable that overrides an agent's config directory.
type PathEnv struct {
	Var       string // environment variable name
	Subdir    string // optional subdirectory appended under the env var value
	Dedicated bool   // true when the env var is specific to this agent
}

// AgentSpec centrally defines an AI coding agent's metadata, detection, paths, and diagnostics.
type AgentSpec struct {
	Name                       string
	Aliases                    []string
	Command                    string
	DefaultDir                 string   // relative to user home (slash-separated)
	DetectDir                  string   // optional home-relative dir for existence detection
	DetectMarkers              []string // optional relative entries inside resolved dir for shared-dir detection
	EnvOverrides               []PathEnv
	RulesFile                  string
	LegacyRelPaths             []string // optional legacy home-relative rule paths kept until uninstall
	LegacyNote                 string
	AllowBackgroundPathRestore bool
	Capabilities               Capabilities
	Inspect                    func(home, dir, targetPath string) []string
}

type agent struct {
	Name, Path string
	Detected   bool
	Warnings   []string
	spec       AgentSpec
}

var agentRegistry = []AgentSpec{
	{
		Name:       "claude-code",
		Aliases:    []string{"claude"},
		Command:    "claude",
		DefaultDir: ".claude",
		EnvOverrides: []PathEnv{
			{Var: "CLAUDE_CONFIG_DIR", Dedicated: true},
		},
		RulesFile:                  "CLAUDE.md",
		AllowBackgroundPathRestore: true,
		Capabilities: Capabilities{
			GlobalRules:       true,
			SupportsImports:   true,
			SupportsWholeFile: true,
		},
		Inspect: func(home, dir, targetPath string) []string {
			var w []string
			if p := filepath.Join(dir, "rules"); exists(p) {
				w = append(w, "additional rules: "+p)
			}
			if f, err := read(targetPath); err == nil && importDirective.MatchString(f.Text) {
				w = append(w, "existing @ references may load other files")
			}
			return w
		},
	},
	{
		Name:       "codex",
		Command:    "codex",
		DefaultDir: ".codex",
		EnvOverrides: []PathEnv{
			{Var: "CODEX_HOME", Dedicated: true},
		},
		RulesFile:                  "AGENTS.md",
		AllowBackgroundPathRestore: true,
		Capabilities: Capabilities{
			GlobalRules:       true,
			SupportsWholeFile: true,
		},
		Inspect: func(home, dir, targetPath string) []string {
			if exists(filepath.Join(dir, "AGENTS.override.md")) {
				return []string{"AGENTS.override.md may shadow global instructions"}
			}
			return nil
		},
	},
	{
		Name:           "antigravity",
		Aliases:        []string{"agy"},
		Command:        "agy",
		DefaultDir:     ".gemini",
		DetectMarkers:  []string{"antigravity", "antigravity-ide"},
		RulesFile:      "GEMINI.md",
		LegacyRelPaths: []string{".gemini/config/GEMINI.md"},
		LegacyNote:     "Legacy CLI target. To migrate for IDE support, uninstall and reapply after reviewing local notes.",
		Capabilities: Capabilities{
			GlobalRules:       true,
			SupportsWholeFile: true,
		},
		Inspect: func(home, dir, targetPath string) []string {
			var w []string
			for _, other := range []string{"AGENTS.md", "config/GEMINI.md", "config/AGENTS.md", "config/rules"} {
				p := filepath.Join(dir, filepath.FromSlash(other))
				if exists(p) {
					w = append(w, "additional rules: "+p)
				}
			}
			return w
		},
	},
	{
		Name:          "gemini-cli",
		Aliases:       []string{"gemini"},
		Command:       "gemini",
		DefaultDir:    ".gemini",
		DetectMarkers: []string{"settings.json", "oauth_creds.json", "google_accounts.json"},
		EnvOverrides: []PathEnv{
			// Gemini CLI treats GEMINI_CLI_HOME as the home root and stores config under $GEMINI_CLI_HOME/.gemini.
			{Var: "GEMINI_CLI_HOME", Subdir: ".gemini", Dedicated: true},
		},
		RulesFile:                  "GEMINI.md",
		AllowBackgroundPathRestore: true,
		Capabilities: Capabilities{
			GlobalRules:       true,
			SupportsImports:   true,
			SupportsWholeFile: true,
		},
		Inspect: func(home, dir, targetPath string) []string {
			var w []string
			if f, err := read(targetPath); err == nil && importDirective.MatchString(f.Text) {
				w = append(w, "existing @ references may load other files")
			}
			if f, err := read(filepath.Join(dir, "settings.json")); err == nil && f.Exists {
				var cfg struct {
					Context struct {
						FileName any `json:"fileName"`
					} `json:"context"`
				}
				if json.Unmarshal([]byte(f.Text), &cfg) == nil && cfg.Context.FileName != nil {
					w = append(w, "settings.json overrides context.fileName; verify GEMINI.md is loaded")
				}
			}
			return w
		},
	},
	{
		Name:       "opencode",
		Aliases:    []string{"open-code"},
		Command:    "opencode",
		DefaultDir: ".config/opencode",
		EnvOverrides: []PathEnv{
			{Var: "OPENCODE_CONFIG_DIR", Dedicated: true},
			{Var: "XDG_CONFIG_HOME", Subdir: "opencode", Dedicated: false},
		},
		RulesFile:                  "AGENTS.md",
		AllowBackgroundPathRestore: true,
		Capabilities: Capabilities{
			GlobalRules:       true,
			SupportsWholeFile: true,
		},
		Inspect: func(home, dir, targetPath string) []string {
			var w []string
			if os.Getenv("OPENCODE_CONFIG_DIR") != "" {
				defaultBase := filepath.Join(home, ".config", "opencode")
				if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
					defaultBase = filepath.Join(filepath.Clean(xdg), "opencode")
				}
				defaultRules := filepath.Join(defaultBase, "AGENTS.md")
				if filepath.Clean(defaultRules) != filepath.Clean(targetPath) && exists(defaultRules) {
					w = append(w, "default OpenCode rules also exist at "+defaultRules+"; verify OPENCODE_CONFIG_DIR precedence")
				}
			}
			if !exists(targetPath) && !envTruthy("OPENCODE_DISABLE_CLAUDE_CODE") && !envTruthy("OPENCODE_DISABLE_CLAUDE_CODE_PROMPT") {
				claudeDir := filepath.Join(home, ".claude")
				if v := os.Getenv("CLAUDE_CONFIG_DIR"); v != "" {
					claudeDir = filepath.Clean(v)
				}
				claudeRules := filepath.Join(claudeDir, "CLAUDE.md")
				if exists(claudeRules) {
					w = append(w, "OpenCode falls back to "+claudeRules+" when AGENTS.md is absent (set OPENCODE_DISABLE_CLAUDE_CODE_PROMPT=1 to disable)")
				}
			}
			for _, cfgName := range []string{"opencode.json", "opencode.jsonc"} {
				if f, err := read(filepath.Join(dir, cfgName)); err == nil && f.Exists && strings.Contains(f.Text, `"instructions"`) {
					w = append(w, cfgName+" may load additional instruction files")
					break
				}
			}
			return w
		},
	},
	{
		Name:       "copilot-cli",
		Aliases:    []string{"copilot", "github-copilot", "github-copilot-cli"},
		Command:    "copilot",
		DefaultDir: ".copilot",
		EnvOverrides: []PathEnv{
			{Var: "COPILOT_HOME", Dedicated: true},
		},
		RulesFile:                  "copilot-instructions.md",
		AllowBackgroundPathRestore: true,
		Capabilities: Capabilities{
			GlobalRules:       true,
			SupportsWholeFile: true,
		},
		Inspect: func(home, dir, targetPath string) []string {
			if p := filepath.Join(dir, "instructions"); exists(p) {
				return []string{"additional rules: " + p}
			}
			return nil
		},
	},
	{
		Name:       "windsurf",
		Command:    "windsurf",
		DefaultDir: ".codeium/windsurf/memories",
		DetectDir:  ".codeium/windsurf",
		RulesFile:  "global_rules.md",
		Capabilities: Capabilities{
			GlobalRules:       true,
			SupportsWholeFile: true,
			MaxRuleChars:      6000,
		},
		Inspect: func(home, dir, targetPath string) []string {
			if f, err := read(targetPath); err == nil && f.Exists && utf8.RuneCountInString(f.Text) > 6000 {
				return []string{"Windsurf global_rules.md exceeds 6000-character limit and may be truncated"}
			}
			return nil
		},
	},
	{
		Name:       "deepseek-harness",
		Aliases:    []string{"dsh", "deepseek"},
		Command:    "dsh",
		DefaultDir: ".dsh",
		EnvOverrides: []PathEnv{
			{Var: "DSH_HOME", Dedicated: true},
		},
		RulesFile:                  "AGENTS.md",
		AllowBackgroundPathRestore: true,
		Capabilities: Capabilities{
			GlobalRules:       true,
			SupportsWholeFile: true,
			MaxRuleBytes:      65536,
		},
		Inspect: func(home, dir, targetPath string) []string {
			var w []string
			agentsHome := filepath.Join(home, ".agents")
			if v := os.Getenv("DSH_AGENTS_HOME"); v != "" {
				agentsHome = filepath.Clean(v)
			}
			sharedGlobal := filepath.Join(agentsHome, "AGENTS.md")
			if filepath.Clean(sharedGlobal) != filepath.Clean(targetPath) && exists(sharedGlobal) {
				w = append(w, "DeepSeek Harness also loads "+sharedGlobal+"; check for duplicate or conflicting global rules")
			}
			if f, err := read(targetPath); err == nil && f.Exists && len(f.Text) > 65536 {
				w = append(w, "DeepSeek Harness instruction file exceeds 64 KiB default bundle budget")
			}
			return w
		},
	},
	{
		Name:       "qoder",
		Aliases:    []string{"qoder-cli", "qodercli"},
		Command:    "qoder",
		DefaultDir: ".qoder",
		EnvOverrides: []PathEnv{
			{Var: "QODER_CONFIG_DIR", Dedicated: true},
		},
		RulesFile:                  "AGENTS.md",
		AllowBackgroundPathRestore: true,
		Capabilities: Capabilities{
			GlobalRules:       true,
			SupportsWholeFile: true,
		},
		Inspect: func(home, dir, targetPath string) []string {
			if p := filepath.Join(dir, "rules"); exists(p) {
				return []string{"additional rules: " + p}
			}
			return nil
		},
	},
}

func registeredAgents() []AgentSpec {
	return agentRegistry
}

func findAgentSpec(name string) (AgentSpec, bool) {
	needle := strings.ToLower(strings.TrimSpace(name))
	for _, spec := range agentRegistry {
		if spec.Name == needle || slices.Contains(spec.Aliases, needle) {
			return spec, true
		}
	}
	return AgentSpec{}, false
}

func agentNames() []string {
	names := make([]string, 0, len(agentRegistry))
	for _, spec := range agentRegistry {
		names = append(names, spec.Name)
	}
	return names
}

func resolveAgentDir(spec AgentSpec, home string) (dir string, dedicatedEnv bool) {
	for _, env := range spec.EnvOverrides {
		if v := os.Getenv(env.Var); v != "" {
			base := filepath.Clean(v)
			if env.Subdir != "" {
				base = filepath.Join(base, filepath.FromSlash(env.Subdir))
			}
			return base, env.Dedicated
		}
	}
	return filepath.Join(home, filepath.FromSlash(spec.DefaultDir)), false
}

func envTruthy(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes":
		return true
	}
	return false
}

func discover(home string) []agent {
	agents := make([]agent, 0, len(agentRegistry))
	for _, spec := range agentRegistry {
		dir, dedicatedEnv := resolveAgentDir(spec, home)
		targetPath := filepath.Join(dir, spec.RulesFile)

		detected := false
		if spec.Command != "" {
			if _, err := exec.LookPath(spec.Command); err == nil {
				detected = true
			}
		}
		if !detected {
			detectDir := dir
			if !dedicatedEnv && spec.DetectDir != "" {
				detectDir = filepath.Join(home, filepath.FromSlash(spec.DetectDir))
			}
			if info, err := os.Stat(detectDir); err == nil && info.IsDir() {
				if dedicatedEnv || len(spec.DetectMarkers) == 0 {
					detected = true
				} else {
					for _, marker := range spec.DetectMarkers {
						if exists(filepath.Join(detectDir, filepath.FromSlash(marker))) {
							detected = true
							break
						}
					}
				}
			}
		}

		a := agent{
			Name:     spec.Name,
			Path:     targetPath,
			Detected: detected,
			spec:     spec,
		}
		if spec.Inspect != nil {
			a.Warnings = append(a.Warnings, spec.Inspect(home, dir, targetPath)...)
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
		spec, ok := findAgentSpec(s)
		if !ok {
			return nil, fmt.Errorf("unknown agent %q (supported: %s)", s, strings.Join(agentNames(), ", "))
		}
		m[spec.Name] = true
	}
	return m, nil
}
