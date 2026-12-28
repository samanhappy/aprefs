package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

// ResourceDescriptor describes a managed preference resource domain.
// Keeping resource metadata explicit decouples the sync engine from
// resource-specific details so future domains (MCP, subagents) can plug in
// alongside rules and skills without rewriting core orchestration.
type ResourceDescriptor struct {
	Kind        ResourceKind
	Description string
	CheckOnly   bool
}

var registeredResources = []ResourceDescriptor{
	{Kind: ResourceRules, Description: "Global agent instruction Markdown files"},
	{Kind: ResourceSkills, Description: "Installed global Skills monitoring, audit-gated sync, and portable restore"},
}

// targetGroup groups one or more agent plans that resolve to the same physical file path.
// Grouping lets the sync engine perform a single backup, original snapshot, atomic write,
// and crash-recovery pending transaction per physical file.
type targetGroup struct {
	Path  string
	Plans []*plan
}

func groupPlansByPath(plans []plan) []targetGroup {
	index := map[string]int{}
	var groups []targetGroup
	for i := range plans {
		key := filepath.Clean(plans[i].Path)
		if idx, ok := index[key]; ok {
			groups[idx].Plans = append(groups[idx].Plans, &plans[i])
			continue
		}
		index[key] = len(groups)
		groups = append(groups, targetGroup{
			Path:  key,
			Plans: []*plan{&plans[i]},
		})
	}
	return groups
}

// peerOwnedTarget checks whether another agent already manages targetPath in state.
func peerOwnedTarget(s *State, agentName, targetPath string) (string, Target, bool) {
	clean := filepath.Clean(targetPath)
	names := make([]string, 0, len(s.Targets))
	for name := range s.Targets {
		if name != agentName {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		t := s.Targets[name]
		if filepath.Clean(t.Path) == clean {
			return name, t, true
		}
	}
	return "", Target{}, false
}

// sharedOwners returns sorted agent names in state currently owning targetPath.
func sharedOwners(s *State, targetPath string) []string {
	clean := filepath.Clean(targetPath)
	var owners []string
	for name, t := range s.Targets {
		if filepath.Clean(t.Path) == clean {
			owners = append(owners, name)
		}
	}
	slices.Sort(owners)
	return owners
}

func appendUniqueWarning(warnings []string, msg string) []string {
	if msg == "" || slices.Contains(warnings, msg) {
		return warnings
	}
	return append(warnings, msg)
}

func capabilityWarnings(spec AgentSpec, rendered string) []string {
	var w []string
	if spec.Capabilities.MaxRuleChars > 0 {
		if n := utf8.RuneCountInString(rendered); n > spec.Capabilities.MaxRuleChars {
			w = append(w, fmt.Sprintf("%s target exceeds %d-character limit (%d chars) and may be truncated", spec.Name, spec.Capabilities.MaxRuleChars, n))
		}
	}
	if spec.Capabilities.MaxRuleBytes > 0 {
		if n := len(rendered); n > spec.Capabilities.MaxRuleBytes {
			w = append(w, fmt.Sprintf("%s target exceeds %d-byte default budget (%d bytes)", spec.Name, spec.Capabilities.MaxRuleBytes, n))
		}
	}
	return w
}

func annotateSharedPaths(plans []plan, s *State) {
	byPath := map[string][]string{}
	for _, p := range plans {
		key := filepath.Clean(p.Path)
		if !slices.Contains(byPath[key], p.Name) {
			byPath[key] = append(byPath[key], p.Name)
		}
	}
	for name, t := range s.Targets {
		key := filepath.Clean(t.Path)
		if _, active := byPath[key]; active && !slices.Contains(byPath[key], name) {
			byPath[key] = append(byPath[key], name)
		}
	}
	for i := range plans {
		key := filepath.Clean(plans[i].Path)
		all := byPath[key]
		if len(all) <= 1 {
			continue
		}
		var peers []string
		for _, n := range all {
			if n != plans[i].Name {
				peers = append(peers, n)
			}
		}
		slices.Sort(peers)
		plans[i].Warnings = appendUniqueWarning(plans[i].Warnings, "shared target file with "+strings.Join(peers, ", "))
	}
}

func annotateDiscoverySharedPaths(agents []agent) {
	byPath := map[string][]string{}
	for _, a := range agents {
		if !a.Detected {
			continue
		}
		key := filepath.Clean(a.Path)
		byPath[key] = append(byPath[key], a.Name)
	}
	for i := range agents {
		if !agents[i].Detected {
			continue
		}
		key := filepath.Clean(agents[i].Path)
		all := byPath[key]
		if len(all) <= 1 {
			continue
		}
		var peers []string
		for _, n := range all {
			if n != agents[i].Name {
				peers = append(peers, n)
			}
		}
		slices.Sort(peers)
		agents[i].Warnings = appendUniqueWarning(agents[i].Warnings, "shared target file with "+strings.Join(peers, ", "))
	}
}
