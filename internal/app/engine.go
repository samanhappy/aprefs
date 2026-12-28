package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func execute(ctx context.Context, home string, o options, r *report, confirm func() bool) (code int, failure error) {
	if o.background && !o.dry {
		defer func() {
			data := fmt.Sprintf("%s sync exit=%d\n", now(), code)
			_ = atomic(filepath.Join(home, ".aprefs", "logs", "last-run.log"), []byte(data), 0600)
		}()
	}
	selected, err := selectAgents(o.agents)
	if err != nil {
		return 2, err
	}
	d := store(filepath.Join(home, ".aprefs"))
	inspect := o.cmd == "status" || o.cmd == "doctor"
	mutate := !inspect && o.cmd != "diff" && !o.dry
	if mutate {
		unlock, err := lock(string(d))
		if err != nil {
			return 1, err
		}
		defer unlock()
	}
	agents := discover(home)
	s, err := d.load(agents, o.background)
	if err != nil {
		return 1, err
	}
	r.state(s)
	if o.background && !s.Schedule.Enabled {
		return 0, nil
	}
	if inspect {
		inspectEnvironment(ctx, d, home, s, r, o, agents)
	}
	if o.cmd == "sync" && o.disable || s.Source.Name == "" && o.cmd == "uninstall" && s.Schedule.Installed {
		return schedule(ctx, d, home, s, r, o, confirm)
	}
	if s.Source.Name == "" && o.cmd != "apply" {
		if inspect && r.AutoSync.Error != "" {
			return 1, errors.New(r.AutoSync.Error)
		}
		if inspect || o.cmd == "uninstall" {
			r.Notes = append(r.Notes, "No active source; run aprefs apply <source>")
			return 0, nil
		}
		return 1, errors.New("run aprefs apply <source> first")
	}
	if o.cmd == "sync" && o.enable {
		return schedule(ctx, d, home, s, r, o, confirm)
	}
	if o.skillsOnly && !s.Skills.Enabled {
		return 1, errors.New("Skills not enabled; apply with --with-skills")
	}
	source := s.Source
	if o.cmd == "apply" {
		source, err = parseSource(o.name, o.ref, o.path)
		if err != nil {
			return 2, err
		}
		if o.skills && !source.Remote {
			return 2, errors.New("--with-skills requires a GitHub repository")
		}
	}
	switching := source != s.Source
	removing := o.cmd == "uninstall" || o.original
	rules := !o.skillsOnly && (o.cmd == "apply" || o.cmd == "sync")
	var text, rev string
	if rules || o.cmd == "diff" || o.cmd == "doctor" {
		var cache string
		if !switching && source.Remote {
			cache, _ = d.blob("cache", s.Hash)
		}
		text, rev, err = source.resolve(ctx, s.Revision, cache)
		if err != nil {
			if mutate && o.cmd == "sync" {
				s.LastError = err.Error()
				err = errors.Join(err, d.save(s))
			}
			if o.cmd != "doctor" {
				return 1, err
			}
			r.Notes = append(r.Notes, "Source: "+err.Error())
		} else if o.cmd == "doctor" {
			r.Notes = append(r.Notes, "Source accessible")
		}
	}
	if o.cmd == "apply" {
		r.Preview = text
	}
	if rules {
		r.Source = source
		r.Revision = rev
	}
	conflicts, planErr := d.planTargets(s, r, o, agents, selected, text)
	if planErr != nil {
		return 3, planErr
	}
	if inspect {
		if conflicts {
			return 3, errors.New("inspect reported targets with aprefs diff")
		}
		if err != nil || r.AutoSync.Error != "" {
			return 1, errors.New("check diagnostics above")
		}
		return 0, nil
	}
	if (o.cmd == "restore" || o.cmd == "rollback") && !removing && len(r.Agents) > 0 && !conflicts {
		changes := false
		for _, p := range r.Agents {
			if p.old != p.newFile {
				changes = true
			}
		}
		if !changes {
			r.Notes = append(r.Notes, "Nothing to "+o.cmd+".")
			return 0, nil
		}
	}
	if !o.skillsOnly && len(r.Agents) == 0 && !removing {
		return 1, errors.New("no matching agents; use apply --agent <name>")
	}
	if conflicts && (o.cmd != "sync" || o.dry) {
		return 3, errors.New("resolve target conflicts before proceeding")
	}
	if o.cmd == "diff" {
		return 0, nil
	}
	describePlan(o, r, s, switching, removing)
	if (o.cmd != "sync" || o.acceptBaseline) && !confirm() {
		return 2, errors.New("confirmation required; use --yes after review")
	}
	if !mutate {
		return 0, nil
	}
	var cleanup error
	if (removing || o.cmd == "restore" || o.cmd == "rollback") && (s.Schedule.Installed || s.Schedule.Enabled) {
		var err error
		cleanup, err = stopSchedule(ctx, d, home, s, run)
		if err != nil {
			return 1, err
		}
		if cleanup != nil {
			r.Notes = append(r.Notes, "Automatic sync is off. Retry cleanup with aprefs sync --disable.")
		}
	}
	if rules {
		if err = d.put("cache", text); err != nil {
			return 1, err
		}
		if switching {
			s.Skills = Skills{}
			s.LastSync = ""
		}
		s.Source = source
		s.Revision = rev
		s.Hash = digest(text)
		if o.skills {
			s.Skills = Skills{Enabled: true, CLI: skillsCLI(), Summary: checkOnly, Baseline: s.Skills.Baseline}
		} else if o.skillsSet {
			s.Skills = Skills{}
		}
	}
	if err := writeTargets(ctx, d, s, r, o); err != nil {
		return 1, errors.Join(err, cleanup)
	}
	if removing {
		*s = State{Schema: 1, Targets: map[string]Target{}, Schedule: s.Schedule}
	} else if !o.skillsOnly {
		s.LastError = ""
		if conflicts {
			s.LastError = "local conflicts; run aprefs diff"
		} else if rules {
			s.LastSync = now()
		}
	}
	if err = d.save(s); err != nil {
		return 1, err
	}
	r.state(s)
	extra := cleanup
	if s.Skills.Enabled && !o.rulesOnly && (o.cmd == "sync" || o.cmd == "apply") {
		extra = s.Skills.check(ctx, home, source, o.acceptBaseline)
		if extra != nil {
			s.Skills.Summary = checkOnly + ": " + extra.Error()
		}
		if err = d.save(s); err != nil {
			return 1, err
		}
		r.state(s)
	}
	if o.enable {
		_, e := schedule(ctx, d, home, s, r, o, confirm)
		extra = errors.Join(extra, e)
	}
	if conflicts {
		return 3, errors.Join(errors.New(s.LastError), extra)
	}
	if extra != nil {
		return 1, extra
	}
	return 0, nil
}
func schedule(ctx context.Context, d store, home string, s *State, r *report, o options, confirm func() bool) (int, error) {
	if o.enable {
		if s.Schedule.Installed && !s.Schedule.Enabled {
			return 1, errors.New("retry sync --disable to finish cleanup before enabling")
		}
		r.Notes = append(r.Notes, "Enable every "+o.interval.String()+"; trust future source changes and install this executable.")
		if o.cmd == "sync" && !confirm() {
			return 2, errors.New("pass --yes to authorize automatic sync")
		}
	} else {
		r.Notes = append(r.Notes, "Disable automatic sync")
		if o.dry || !s.Schedule.Installed && !s.Schedule.Enabled {
			return 0, nil
		}
		cleanup, err := stopSchedule(ctx, d, home, s, run)
		r.state(s)
		if err != nil || cleanup != nil {
			return 1, errors.Join(err, cleanup)
		}
		return 0, nil
	}
	if o.dry {
		return 0, nil
	}
	err := s.Schedule.configure(ctx, home, o.interval, o.enable, run)
	if err != nil {
		s.Schedule.Error = err.Error()
	}
	r.state(s)
	if err = errors.Join(err, d.save(s)); err != nil {
		return 1, err
	}
	return 0, nil
}

func inspectEnvironment(ctx context.Context, d store, home string, s *State, r *report, o options, agents []agent) {
	if o.cmd == "doctor" {
		if s.Hash != "" {
			if _, e := d.blob("cache", s.Hash); e != nil {
				r.Notes = append(r.Notes, "Source cache damaged; run sync")
			}
		}
		for name, t := range s.Targets {
			if _, e := d.blob("cache", t.Hash); e != nil {
				r.Notes = append(r.Notes, name+": managed snapshot missing; run sync")
			}
			if t.Original != "" {
				if _, e := d.blob("originals", t.Original); e != nil {
					r.Notes = append(r.Notes, name+": original backup missing or damaged")
				}
			}
		}
		annotateDiscoverySharedPaths(agents)
		r.Discovery = agents
		if skillsCLI() == "" {
			r.Notes = append(r.Notes, "Optional Skills CLI not on PATH")
		}
		if s.Skills.Enabled {
			r.Notes = append(r.Notes, checkOnly)
			if v, e := run(ctx, s.Skills.CLI, "--version"); e != nil || !compatibleSkills(v) {
				r.Notes = append(r.Notes, "Reapply --with-skills with a global Skills installation")
			}
		}
	}
	if s.Schedule.Installed && !s.Schedule.Enabled {
		r.AutoSync.Error = "automatic sync is off; cleanup pending, retry sync --disable"
	}
	if s.Schedule.Installed && s.Schedule.Enabled {
		j := registration(runtime.GOOS, home, 1)
		if st, e := os.Stat(j.bin); e != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0111 == 0 && runtime.GOOS != "windows" {
			r.AutoSync.Error = "missing persistent executable; run sync --enable"
		} else if next, e := j.status(ctx, run); e != nil {
			r.AutoSync.Error = e.Error()
		} else {
			r.Next = next
		}
	}
}

func writeTargets(ctx context.Context, d store, s *State, r *report, o options) error {
	if !o.skillsOnly {
		s.LastError = "operation interrupted; retry " + o.cmd
	}
	removing := o.cmd == "uninstall" || o.original
	for _, g := range groupPlansByPath(r.Agents) {
		hasProblem := false
		allUnchanged := true
		for _, p := range g.Plans {
			if p.problem != nil {
				hasProblem = true
				break
			}
			if p.old != p.newFile {
				allUnchanged = false
			}
		}
		if hasProblem || (o.cmd == "restore" || o.cmd == "rollback") && !removing && allUnchanged {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		primary := g.Plans[0]
		if !removing && primary.next != nil {
			if err := d.put("cache", primary.body()); err != nil {
				return err
			}
			needsUpdate := primary.old != primary.newFile
			if !needsUpdate {
				for _, p := range g.Plans {
					if prev, ok := s.Targets[p.Name]; !ok || p.next == nil || prev != *p.next {
						needsUpdate = true
						break
					}
				}
			}
			if !needsUpdate {
				continue
			}
		}
		if err := d.writeGroup(s, g, removing); err != nil {
			names := make([]string, 0, len(g.Plans))
			for _, p := range g.Plans {
				names = append(names, p.Name)
			}
			return fmt.Errorf("%s: %w", strings.Join(names, ","), err)
		}
	}
	return nil
}

func (d store) planTargets(s *State, r *report, o options, agents []agent, selected map[string]bool, text string) (bool, error) {
	home := filepath.Dir(string(d))
	source := r.Source
	var conflicts bool
	if !o.skillsOnly {
		for _, a := range agents {
			_, owned := s.Targets[a.Name]
			include := owned
			if o.cmd == "apply" {
				include = owned || o.all || selected[a.Name] || len(selected) == 0 && len(s.Targets) == 0 && a.Detected
			}
			if o.cmd != "apply" && len(selected) > 0 {
				include = owned && selected[a.Name]
			}
			if !include {
				continue
			}
			if !filepath.IsAbs(a.Path) || filepath.Dir(a.Path) == home || strings.HasPrefix(a.Path, string(d)+string(filepath.Separator)) || strings.ContainsAny(a.Path, "\r\n\x1b") {
				return true, errors.New("unsafe configuration directory; use a dedicated absolute path")
			}
			if !source.Remote && (o.cmd == "apply" || o.cmd == "sync") {
				info, e := os.Stat(a.Path)
				src, _ := os.Stat(source.Name)
				if e == nil && src != nil && os.SameFile(info, src) || a.Path == filepath.Join(source.Name, source.Path) {
					return true, errors.New("source must not be a managed target")
				}
			}
			p := d.plan(a, s, o, text, r.Revision)
			if p.problem != nil {
				conflicts = true
			}
			r.Agents = append(r.Agents, p)
		}
		annotateSharedPaths(r.Agents, s)
		if (o.cmd == "restore" || o.cmd == "rollback") && !o.original {
			for _, g := range groupPlansByPath(r.Agents) {
				primary := g.Plans[0]
				if primary.problem != nil || primary.old == primary.newFile {
					continue
				}
				selectedInGroup := map[string]bool{}
				for _, p := range g.Plans {
					selectedInGroup[p.Name] = true
				}
				var peers []string
				for _, owner := range sharedOwners(s, g.Path) {
					if !selectedInGroup[owner] {
						peers = append(peers, owner)
					}
				}
				if len(peers) > 0 {
					r.Notes = append(r.Notes, fmt.Sprintf("Shared file %s is also managed by %s; their recorded state will be updated too.", g.Path, strings.Join(peers, ", ")))
				}
			}
		}
	}
	return conflicts, nil
}

func describePlan(o options, r *report, s *State, switching, removing bool) {
	if switching && s.Source.Name != "" {
		r.Notes = append(r.Notes, "Replace "+s.Source.Name+" for ALL managed agents; existing automatic sync settings carry over.")
	}
	if o.cmd == "apply" {
		r.Notes = append(r.Notes, "Trust these instructions? They may influence future agent tool execution.")
		if o.skills {
			r.Notes = append(r.Notes, "Global Skills: "+checkOnly)
		}
	}
	if o.cmd == "apply" && o.enable {
		r.Notes = append(r.Notes, "Schedule every "+o.interval.String()+" using a persistent copy of this executable.")
	}
	if o.enable || s.Schedule.Enabled && o.cmd == "apply" {
		r.Notes = append(r.Notes, "Automatic sync trusts future changes without prompting.")
	}
	if o.acceptBaseline {
		r.Notes = append(r.Notes, "Trust the current local contents of all checked Skills from this source as the new baseline.")
	}

	if o.cmd == "rollback" {
		r.Notes = append(r.Notes, "Revert selected targets with previous snapshots and disable automatic sync.")
	}
	if o.cmd == "restore" || removing {
		r.Notes = append(r.Notes, "Back up current files and disable automatic sync. Local edits inside managed content will be replaced.")
	}
	if o.skillsOnly {
		r.Notes = append(r.Notes, "Check global Skills from "+r.Source.Name)
	}
}
