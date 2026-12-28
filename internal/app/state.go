package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type Target struct {
	Path, Hash, Original, Previous, Separator, Revision string
	Whole                                               bool
}
type pending struct {
	Name, Before, After string
	Next                *Target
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
	paths := map[string]string{}
	for i, a := range agents {
		// User schedulers need not inherit the shell's custom agent homes.
		if background && s.Schedule.Enabled && a.Name != "antigravity" {
			path := s.Targets[a.Name].Path
			if filepath.Base(path) == filepath.Base(a.Path) && filepath.Clean(path) == path && filepath.IsAbs(path) {
				agents[i].Path = path
			}
		}
		// Keep existing installations on their recorded path until explicit
		// removal. Moving a managed section silently could load it twice.
		if a.Name == "antigravity" {
			legacy := filepath.Join(filepath.Dir(a.Path), "config", "GEMINI.md")
			if s.Targets[a.Name].Path == legacy || (s.Pending != nil && s.Pending.Name == a.Name && s.Pending.Next != nil && s.Pending.Next.Path == legacy) {
				agents[i].Path = legacy
				agents[i].Warnings = append(a.Warnings, "Legacy CLI target. To migrate for IDE support, uninstall and reapply after reviewing local notes.")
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
		if !filepath.IsAbs(p) || j.Next != nil && j.Next.Path != p {
			return nil, errors.New("pending target mismatch")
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
	if j.Next == nil {
		delete(s.Targets, j.Name)
	} else {
		s.Targets[j.Name] = *j.Next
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
	if p.old != p.newFile && p.old.Exists {
		if err := d.put("backups", p.old.Text); err != nil {
			return err
		}
	}
	if p.next != nil && p.next.Original != "" {
		if _, owned := s.Targets[p.Name]; !owned {
			if err := d.put("originals", p.old.Text); err != nil {
				return err
			}
		}
	}
	current, err := read(p.Path)
	if err != nil {
		return err
	}
	if current != p.old {
		return errors.New("target changed after preview; retry")
	}
	j := &pending{p.Name, p.old.id(), p.newFile.id(), p.next}
	s.Pending = j
	if err := d.save(s); err != nil {
		return err
	}
	if p.old != p.newFile {
		if !p.newFile.Exists {
			err = os.Remove(p.Path)
		} else {
			err = atomic(p.Path, []byte(p.newFile.Text), p.newFile.Mode)
		}
		if err != nil {
			return err
		}
	}
	s.finish(j)
	return d.save(s)
}
func now() string { return time.Now().UTC().Format(time.RFC3339) }
