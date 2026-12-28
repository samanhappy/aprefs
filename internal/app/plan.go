package app

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/pmezard/go-difflib/difflib"
)

type plan struct {
	Name, Path, Action string
	Warnings           []string `json:",omitempty"`
	Diff               string   `json:",omitempty"`
	old, newFile       file
	next               *Target
	problem            error
}

func (d store) plan(a agent, s *State, o options, text, rev string) plan {
	p := plan{Name: a.Name, Path: a.Path, Warnings: slices.Clone(a.Warnings)}
	p.problem = d.prepare(&p, a.spec, s, o, text, rev)
	if p.problem != nil {
		p.Action = p.problem.Error()
	}
	return p
}
func (d store) prepare(p *plan, spec AgentSpec, s *State, o options, text, rev string) error {
	t, owned := s.Targets[p.Name]
	f, err := read(p.Path)
	if err != nil {
		return err
	}
	p.old = f
	p.newFile = f
	sharedPeer := false
	if !owned {
		if _, peerTarget, ok := peerOwnedTarget(s, p.Name, p.Path); ok {
			if o.whole && !peerTarget.Whole {
				return errors.New("uninstall before changing ownership mode")
			}
			t = peerTarget
			sharedPeer = true
		} else {
			t = Target{Path: p.Path, Whole: o.whole, Original: f.id()}
		}
	} else if o.whole && !t.Whole {
		return errors.New("uninstall before changing ownership mode")
	}
	managedOnDisk := owned || sharedPeer
	before, managed, after := "", f.Text, ""
	if !managedOnDisk && t.Whole && strings.Contains(strings.ToLower(f.Text), "aprefs:managed:") {
		return errors.New("untracked managed markers; review manually")
	}
	if !t.Whole {
		before, managed, after, err = split(f.Text)
		if err != nil {
			return err
		}
		if !managedOnDisk && managed != "" {
			return errors.New("untracked managed block; review manually")
		}
	}
	drift := managedOnDisk && (!f.Exists || digest(managed) != t.Hash)
	if o.cmd == "diff" {
		candidate := render(text, eol(f.Text), t.Whole)
		p.Action = "unchanged"
		if managed != candidate {
			if strings.Count(managed, "\n") > 20000 || strings.Count(candidate, "\n") > 20000 {
				return errors.New("too many lines for inline diff; compare files manually")
			}
			p.Action = "diff"
			p.Diff, err = difflib.GetUnifiedDiffString(difflib.UnifiedDiff{A: difflib.SplitLines(managed), B: difflib.SplitLines(candidate), FromFile: p.Path, ToFile: "source", Context: 3})
		}
		return err
	}
	removing := o.cmd == "uninstall" || o.original
	if drift && o.cmd != "restore" {
		if !f.Exists {
			return errors.New("missing target; run restore")
		}
		if managed == "" && !t.Whole {
			return errors.New("missing managed block; run restore")
		}
		return errors.New("local changes; run aprefs diff")
	}
	if o.cmd == "status" || o.cmd == "doctor" {
		p.Action = "in sync"
		if t.Revision != s.Revision {
			p.Action = "pending sync"
		}
		return nil
	}
	if removing {
		p.Action = "remove managed rules"
		if t.Whole {
			p.newFile.Exists = t.Original != ""
			p.newFile.Text = ""
			if t.Original != "" {
				p.newFile.Text, err = d.blob("originals", t.Original)
			}
			return err
		}
		if !f.Exists && t.Original != "" {
			before, err = d.blob("originals", t.Original)
			if err != nil {
				return err
			}
		}
		if after == "" && t.Separator != "" && strings.HasSuffix(before, t.Separator) {
			prefix := strings.TrimSuffix(before, t.Separator)
			if digest(prefix) == t.Original {
				before = prefix
			}
		}
		p.newFile.Text = before + after
		p.newFile.Exists = p.newFile.Text != "" || t.Original != ""
		return nil
	}
	body := render(text, eol(f.Text), t.Whole)
	if o.cmd == "restore" || o.cmd == "rollback" {
		if o.cmd == "restore" && !drift || o.cmd == "rollback" && t.Previous == "" {
			p.Action = "unchanged"
			p.next = &t
			return nil
		}
		id := t.Hash
		rev = t.Revision
		if o.cmd == "rollback" {
			id = t.Previous
			rev = "restored"
		}
		body, err = d.blob("cache", id)
		if err != nil {
			return err
		}
		if !f.Exists && !t.Whole && t.Original != "" {
			before, err = d.blob("originals", t.Original)
			if err != nil {
				return err
			}
		}
	}
	if !t.Whole && managed == "" && before != "" && !strings.HasSuffix(before, "\n") {
		t.Separator = eol(before)
		before += t.Separator
	}
	p.newFile.Text = before + body + after
	p.newFile.Exists = true
	if len(p.newFile.Text) > maxFile {
		return errors.New("result exceeds 2 MiB")
	}
	for _, w := range capabilityWarnings(spec, p.newFile.Text) {
		p.Warnings = appendUniqueWarning(p.Warnings, w)
	}
	if t.Hash != digest(body) {
		t.Previous = t.Hash
		if o.cmd == "rollback" {
			t.Previous = ""
		}
		t.Hash = digest(body)
	}
	t.Revision = rev
	p.next = &t
	switch {
	case !f.Exists:
		p.Action = "create"
	case !owned && sharedPeer && f == p.newFile:
		p.Action = "share managed file"
	case !owned && t.Whole:
		p.Action = "replace entire file"
	case !owned:
		p.Action = "append managed section"
	case f == p.newFile:
		p.Action = "unchanged"
	default:
		p.Action = "update"
	}
	if o.cmd == "restore" || o.cmd == "rollback" {
		p.Action = fmt.Sprintf("%s %s (%s)", o.cmd, t.Hash[:8], p.Action)
	}
	return nil
}
func (p plan) body() string {
	if p.next.Whole {
		return p.newFile.Text
	}
	_, body, _, _ := split(p.newFile.Text)
	return body
}
