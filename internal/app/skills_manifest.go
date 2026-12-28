package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
)

const skillsManifestSchema = 1

// SkillsManifest is a portable, machine-independent declaration of globally
// installed skills suitable for cross-machine preview and restoration.
// It intentionally excludes absolute paths, credentials, caches, and runtime state.
type SkillsManifest struct {
	Schema int                   `json:"schema"`
	Skills []SkillsManifestEntry `json:"skills"`
}

// SkillsManifestEntry captures only reproducible source, selection, and agent mapping.
type SkillsManifestEntry struct {
	Name        string   `json:"name"`
	Source      string   `json:"source"`
	SourceType  string   `json:"sourceType"`
	SourceURL   string   `json:"sourceUrl,omitempty"`
	Ref         string   `json:"ref,omitempty"`
	Commit      string   `json:"commit,omitempty"`
	SkillPath   string   `json:"skillPath,omitempty"`
	RenamedFrom string   `json:"renamedFrom,omitempty"`
	InstallMode string   `json:"installMode,omitempty"`
	Agents      []string `json:"agents,omitempty"`
	FolderHash  string   `json:"folderHash,omitempty"`
}

// SkillRestoreItem reports the planned or executed restore result for one manifest entry.
type SkillRestoreItem struct {
	Name   string            `json:"name"`
	Source string            `json:"source"`
	Agents []string          `json:"agents,omitempty"`
	Action string            `json:"action"` // install, installed, already_installed, audit_blocked, audit_unverified, failed, skipped
	Reason string            `json:"reason,omitempty"`
	Audit  *SkillAuditResult `json:"audit,omitempty"`
}

func sanitizePortableURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		return raw
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		u.User = nil
		u.RawQuery = ""
		u.Fragment = ""
	}
	return u.String()
}

func exportSkillsManifest(items []discoveredSkill, sourceFilter, skillFilter []string) (SkillsManifest, []string) {
	m := SkillsManifest{Schema: skillsManifestSchema, Skills: []SkillsManifestEntry{}}
	var notes []string
	for _, item := range items {
		if !matchesAnySource(item.Source, sourceFilter) || !matchesAnySkill(item.Name, skillFilter) {
			continue
		}
		if item.Source == "" || item.SourceType == "" {
			notes = append(notes, fmt.Sprintf("Skipped untracked skill %q (no lockfile source)", item.Name))
			continue
		}
		if item.SourceType == "local" {
			notes = append(notes, fmt.Sprintf("Skipped local-path skill %q (machine-local paths are not portable)", item.Name))
			continue
		}
		agents := slices.Clone(item.AgentIDs)
		slices.Sort(agents)
		entry := SkillsManifestEntry{
			Name:        item.Name,
			Source:      item.Source,
			SourceType:  item.SourceType,
			SourceURL:   sanitizePortableURL(item.SourceURL),
			Ref:         item.Ref,
			Commit:      item.Commit,
			SkillPath:   item.SkillPath,
			RenamedFrom: item.RenamedFrom,
			InstallMode: item.InstallMode,
			Agents:      agents,
			FolderHash:  item.FolderHash,
		}
		m.Skills = append(m.Skills, entry)
	}
	slices.SortFunc(m.Skills, func(a, b SkillsManifestEntry) int {
		if c := strings.Compare(strings.ToLower(a.Source), strings.ToLower(b.Source)); c != 0 {
			return c
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return m, notes
}

func parseSkillsManifest(data []byte) (SkillsManifest, error) {
	var m SkillsManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return m, fmt.Errorf("invalid skills manifest: %w", err)
	}
	if m.Schema != skillsManifestSchema {
		return m, fmt.Errorf("unsupported skills manifest schema %d (expected %d)", m.Schema, skillsManifestSchema)
	}
	seen := map[string]bool{}
	for i, e := range m.Skills {
		if strings.TrimSpace(e.Name) == "" || strings.ContainsAny(e.Name, "/\\:\x00\r\n") {
			return m, fmt.Errorf("manifest entry %d has invalid skill name", i)
		}
		if strings.TrimSpace(e.Source) == "" || strings.TrimSpace(e.SourceType) == "" {
			return m, fmt.Errorf("manifest entry %q is missing source or sourceType", e.Name)
		}
		if e.SourceType == "local" {
			return m, fmt.Errorf("manifest entry %q uses unsupported local source", e.Name)
		}
		if e.InstallMode != "" && e.InstallMode != "copy" && e.InstallMode != "symlink" {
			return m, fmt.Errorf("manifest entry %q has invalid installMode %q", e.Name, e.InstallMode)
		}
		key := strings.ToLower(e.Name)
		if seen[key] {
			return m, fmt.Errorf("duplicate skill %q in manifest", e.Name)
		}
		seen[key] = true
	}
	return m, nil
}

func loadSkillsManifest(path string) (SkillsManifest, error) {
	f, err := read(path)
	if err != nil {
		return SkillsManifest{}, err
	}
	if !f.Exists {
		return SkillsManifest{}, fmt.Errorf("manifest file not found: %s", path)
	}
	return parseSkillsManifest([]byte(f.Text))
}

func manifestAddSource(e SkillsManifestEntry) string {
	base := e.Source
	if e.SourceType != "github" && e.SourceURL != "" {
		base = e.SourceURL
	}
	if e.Ref != "" {
		return base + "#" + url.PathEscape(e.Ref)
	}
	return base
}

func buildSkillsAddArgs(e SkillsManifestEntry, overrideAgents []string) []string {
	sourceSkill := e.Name
	if e.RenamedFrom != "" {
		sourceSkill = e.RenamedFrom
	}
	args := []string{"add", manifestAddSource(e), "-g", "-s", sourceSkill}
	targetAgents := e.Agents
	if len(overrideAgents) > 0 {
		targetAgents = overrideAgents
	}
	if len(targetAgents) > 0 {
		args = append(args, "-a")
		args = append(args, targetAgents...)
	}
	if e.InstallMode == "copy" {
		args = append(args, "--copy")
	}
	if e.RenamedFrom != "" {
		args = append(args, "--rename", e.Name)
	}
	args = append(args, "-y", "--json", "--no-telemetry")
	return args
}

func planAndRestoreSkills(
	ctx context.Context,
	home, cliPath string,
	manifest SkillsManifest,
	installed []discoveredSkill,
	o options,
	confirm func() bool,
) ([]SkillRestoreItem, error) {
	installedByName := map[string]discoveredSkill{}
	for _, item := range installed {
		installedByName[strings.ToLower(item.Name)] = item
	}

	var results []SkillRestoreItem
	type pendingRestore struct {
		index int
		entry SkillsManifestEntry
	}
	var toInstall []pendingRestore

	for _, entry := range manifest.Skills {
		if !matchesAnySource(entry.Source, o.skillSources) || !matchesAnySkill(entry.Name, o.skillNames) {
			continue
		}
		targetAgents := entry.Agents
		if len(o.agents) > 0 {
			targetAgents = o.agents
		}
		if _, ok := installedByName[strings.ToLower(entry.Name)]; ok {
			results = append(results, SkillRestoreItem{
				Name:   entry.Name,
				Source: entry.Source,
				Agents: targetAgents,
				Action: "already_installed",
				Reason: "already installed globally",
			})
			continue
		}
		slug := entry.Name
		if entry.RenamedFrom != "" {
			slug = entry.RenamedFrom
		}
		audit := auditSkill(ctx, entry.SourceType, entry.Source, slug)
		item := SkillRestoreItem{
			Name:   entry.Name,
			Source: entry.Source,
			Agents: targetAgents,
			Audit:  &audit,
		}
		switch audit.Status {
		case AuditFlagged:
			item.Action = "audit_blocked"
			item.Reason = audit.Reason
		case AuditUnverified, AuditUnavailable:
			if !o.allowUnaudited {
				item.Action = "audit_unverified"
				item.Reason = audit.Reason + " (pass --allow-unaudited after manual review)"
			} else {
				item.Action = "install"
				toInstall = append(toInstall, pendingRestore{index: len(results), entry: entry})
			}
		case AuditWarn:
			item.Action = "install"
			item.Reason = audit.Reason
			toInstall = append(toInstall, pendingRestore{index: len(results), entry: entry})
		default:
			item.Action = "install"
			toInstall = append(toInstall, pendingRestore{index: len(results), entry: entry})
		}
		results = append(results, item)
	}

	if o.dry || len(toInstall) == 0 {
		return results, nil
	}
	if !confirm() {
		return results, errors.New("confirmation required; use --yes after review")
	}

	var errs []error
	for _, p := range toInstall {
		args := buildSkillsAddArgs(p.entry, o.agents)
		out, err := runSkillsCmd(ctx, home, cliPath, args...)
		if err != nil {
			results[p.index].Action = "failed"
			msg := strings.TrimSpace(out)
			if msg == "" {
				msg = err.Error()
			}
			results[p.index].Reason = msg
			errs = append(errs, fmt.Errorf("%s: %s", p.entry.Name, msg))
			continue
		}
		results[p.index].Action = "installed"
	}
	return results, errors.Join(errs...)
}

func writeManifestFile(path string, m SkillsManifest) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if path == "" || path == "-" {
		return nil
	}
	if err := safePath(path); err != nil {
		return err
	}
	return atomic(path, append(b, '\n'), 0644)
}

func readManifestInput(path string) (SkillsManifest, error) {
	if path == "" {
		return SkillsManifest{}, errors.New("provide a manifest file path")
	}
	if path == "-" {
		b, err := os.ReadFile("/dev/stdin")
		if err != nil {
			return SkillsManifest{}, err
		}
		return parseSkillsManifest(b)
	}
	return loadSkillsManifest(path)
}
