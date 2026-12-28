package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"
)

type Target struct {
	Path, Hash, Original, Previous, Separator, Revision string
	Whole                                               bool
}
type pending struct {
	Name, Before, After string
	Next                *Target           `json:",omitempty"`
	NextTargets         map[string]Target `json:",omitempty"`
	Remove              []string          `json:",omitempty"`
}

func (j *pending) isMulti() bool {
	return len(j.NextTargets) > 0 || len(j.Remove) > 0
}

func (j *pending) targetsPath(agentName, path string) bool {
	if !j.isMulti() {
		return j.Name == agentName && j.Next != nil && j.Next.Path == path
	}
	t, ok := j.NextTargets[agentName]
	return ok && t.Path == path
}

type State struct {
	Schema                              int
	Source                              Source
	Revision, Hash, LastSync, LastError string
	Targets                             map[string]Target
	Pending                             *pending `json:",omitempty"`
	Schedule                            Schedule
	Skills                              Skills
}
type store string

func (d store) path(parts ...string) string {
	return filepath.Join(append([]string{string(d)}, parts...)...)
}
func (d store) save(s *State) error { return writeJSON(d.path("state.json"), s) }
func (d store) load(agents []agent, background bool) (*State, error) {
	f, err := read(d.path("state.json"))
	if err != nil {
		return nil, err
	}
	s := &State{Schema: 1, Targets: map[string]Target{}}
	if !f.Exists {
		return s, nil
	}
	*s = State{}
	if err = json.Unmarshal([]byte(f.Text), s); err != nil || s.Schema != 1 || s.Targets == nil || s.Skills.CLI != "" && (!filepath.IsAbs(s.Skills.CLI) || !validCLIName(s.Skills.CLI)) {
		return nil, errors.New("invalid or unsupported state; inspect ~/.aprefs/state.json")
	}
	if s.Source.Name != "" {
		if err = s.Source.validate(); err != nil {
			return nil, err
		}
	} else if len(s.Targets) > 0 || s.Pending != nil {
		return nil, errors.New("state lacks source")
	}
	home := filepath.Dir(string(d))
	paths := map[string]string{}
	for i, a := range agents {
		// User schedulers need not inherit the shell's custom agent homes.
		if background && s.Schedule.Enabled && a.spec.AllowBackgroundPathRestore {
			path := s.Targets[a.Name].Path
			if filepath.Base(path) == filepath.Base(a.Path) && filepath.Clean(path) == path && filepath.IsAbs(path) {
				agents[i].Path = path
			}
		}
		// Keep existing installations on their recorded legacy path until explicit
		// removal. Moving a managed section silently could load it twice.
		for _, rel := range a.spec.LegacyRelPaths {
			legacy := filepath.Join(home, filepath.FromSlash(rel))
			if s.Targets[a.Name].Path == legacy || (s.Pending != nil && s.Pending.targetsPath(a.Name, legacy)) {
				agents[i].Path = legacy
				if a.spec.LegacyNote != "" {
					agents[i].Warnings = appendUniqueWarning(agents[i].Warnings, a.spec.LegacyNote)
				}
				break
			}
		}
		paths[a.Name] = agents[i].Path
	}
	for n, t := range s.Targets {
		if t.Path == "" || paths[n] != t.Path || !filepath.IsAbs(t.Path) || len(t.Hash) != 64 {
			return nil, fmt.Errorf("%s: target mismatch; restore original config directory environment", n)
		}
	}
	if j := s.Pending; j != nil {
		p := paths[j.Name]
		if !filepath.IsAbs(p) {
			return nil, errors.New("pending target mismatch")
		}
		if !j.isMulti() {
			if j.Next != nil && j.Next.Path != p {
				return nil, errors.New("pending target mismatch")
			}
		} else {
			for name, t := range j.NextTargets {
				if paths[name] != p || t.Path != p {
					return nil, errors.New("pending target mismatch")
				}
			}
			for _, name := range j.Remove {
				if paths[name] != p {
					return nil, errors.New("pending target mismatch")
				}
			}
		}
		f, err := read(p)
		if err != nil {
			return nil, err
		}
		switch f.id() {
		case j.After:
			s.finish(j)
		case j.Before:
			s.Pending = nil
		default:
			return nil, errors.New("interrupted write followed by external edits; inspect backups and pending state")
		}
	}
	return s, nil
}
func (s *State) finish(j *pending) {
	if !j.isMulti() {
		if j.Next == nil {
			delete(s.Targets, j.Name)
		} else {
			s.Targets[j.Name] = *j.Next
		}
	} else {
		for _, name := range j.Remove {
			delete(s.Targets, name)
		}
		for name, t := range j.NextTargets {
			s.Targets[name] = t
		}
	}
	s.Pending = nil
}
func (d store) blob(kind, id string) (string, error) {
	if len(id) != 64 || filepath.Base(id) != id {
		return "", errors.New("invalid snapshot ID")
	}
	f, err := read(d.path(kind, id))
	if err != nil {
		return "", err
	}
	if f.id() != id {
		return "", errors.New("missing or damaged " + kind + " snapshot")
	}
	return f.Text, nil
}
func (d store) put(kind, text string) error {
	p := d.path(kind, digest(text))
	f, err := read(p)
	if err != nil {
		return err
	}
	if f.Exists && f.Text == text {
		return nil
	}
	return atomic(p, []byte(text), 0600)
}
func (d store) write(s *State, p plan) error {
	return d.writeGroup(s, targetGroup{Path: filepath.Clean(p.Path), Plans: []*plan{&p}}, p.next == nil)
}

func (d store) writeGroup(s *State, g targetGroup, removing bool) error {
	if len(g.Plans) == 0 {
		return nil
	}
	primary := g.Plans[0]
	existingOwners := sharedOwners(s, primary.Path)

	if removing {
		selected := make([]string, 0, len(g.Plans))
		for _, p := range g.Plans {
			selected = append(selected, p.Name)
		}
		var remaining []string
		for _, owner := range existingOwners {
			if !slices.Contains(selected, owner) {
				remaining = append(remaining, owner)
			}
		}
		// Never delete or strip a shared file while another managed agent still owns it.
		if len(remaining) > 0 {
			for _, name := range selected {
				delete(s.Targets, name)
			}
			return d.save(s)
		}
	}

	if primary.old != primary.newFile && primary.old.Exists {
		if err := d.put("backups", primary.old.Text); err != nil {
			return err
		}
	}
	if !removing && primary.next != nil && primary.next.Original != "" && len(existingOwners) == 0 {
		if err := d.put("originals", primary.old.Text); err != nil {
			return err
		}
	}
	current, err := read(primary.Path)
	if err != nil {
		return err
	}
	if current != primary.old {
		return errors.New("target changed after preview; retry")
	}

	var j *pending
	if removing {
		if len(g.Plans) == 1 {
			j = &pending{Name: primary.Name, Before: primary.old.id(), After: primary.newFile.id()}
		} else {
			removeNames := make([]string, 0, len(g.Plans))
			for _, p := range g.Plans {
				removeNames = append(removeNames, p.Name)
			}
			j = &pending{Name: primary.Name, Before: primary.old.id(), After: primary.newFile.id(), Remove: removeNames}
		}
	} else {
		nextTargets := make(map[string]Target, len(g.Plans))
		for _, p := range g.Plans {
			if p.next != nil {
				nextTargets[p.Name] = *p.next
			}
		}
		// Keep unselected peer owners sharing the same physical file in sync on disk changes
		// (e.g. restore --agent antigravity when gemini-cli also shares ~/.gemini/GEMINI.md).
		if primary.old != primary.newFile && primary.next != nil {
			for _, owner := range existingOwners {
				if _, ok := nextTargets[owner]; !ok {
					nextTargets[owner] = *primary.next
				}
			}
		}
		if len(nextTargets) == 1 {
			t := nextTargets[primary.Name]
			j = &pending{Name: primary.Name, Before: primary.old.id(), After: primary.newFile.id(), Next: &t}
		} else {
			j = &pending{Name: primary.Name, Before: primary.old.id(), After: primary.newFile.id(), NextTargets: nextTargets}
		}
	}

	s.Pending = j
	if err := d.save(s); err != nil {
		return err
	}
	if primary.old != primary.newFile {
		if !primary.newFile.Exists {
			err = os.Remove(primary.Path)
		} else {
			err = atomic(primary.Path, []byte(primary.newFile.Text), primary.newFile.Mode)
		}
		if err != nil {
			return err
		}
	}
	s.finish(j)
	return d.save(s)
}
func now() string { return time.Now().UTC().Format(time.RFC3339) }
