package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func execute(ctx context.Context, home string, o options, r *report, confirm func() bool) (code int, failure error) {
	if o.background && !o.dry {
		defer func() {
			data := fmt.Sprintf("%s sync exit=%d\n", now(), code)
			_ = atomic(filepath.Join(home, ".aprefs", "logs", "last-run.log"), []byte(data), 0600)
		}()
	}
	var selected map[string]bool
	if o.cmd != "skills" {
		var err error
		selected, err = selectAgents(o.agents)
		if err != nil {
			return 2, err
		}
	}
	d := store(filepath.Join(home, ".aprefs"))
	inspect := o.cmd == "status" || o.cmd == "doctor"
	if o.cmd == "skills" {
		switch o.subcmd {
		case "list", "export", "status", "info":
			inspect = true
		case "auto":
			inspect = !o.enable && !o.disable
		}
	}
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
	if o.cmd == "skills" {
		return executeSkills(ctx, d, home, s, o, r, confirm)
	}
	if inspect {
		inspectEnvironment(ctx, d, home, s, r, o, agents)
	}
	if o.cmd == "sync" && o.disable || s.Source.Name == "" && !s.Skills.Enabled && o.cmd == "uninstall" && s.Schedule.Installed {
		return schedule(ctx, d, home, s, r, o, confirm)
	}
	if s.Source.Name == "" && o.cmd != "apply" {
		if s.Skills.Enabled {
			if o.cmd == "sync" && o.enable {
				return schedule(ctx, d, home, s, r, o, confirm)
			}
			if o.cmd == "sync" && !o.rulesOnly {
				return runStateSkillsSync(ctx, d, home, s, o, r)
			}
			if inspect {
				if r.AutoSync.Error != "" {
					return 1, errors.New(r.AutoSync.Error)
				}
				return 0, nil
			}
		}
		if inspect && r.AutoSync.Error != "" {
			return 1, errors.New(r.AutoSync.Error)
		}
		if inspect || o.cmd == "uninstall" {
			r.Notes = append(r.Notes, "No active source; run aprefs apply <source> or aprefs skills list")
			return 0, nil
		}
		return 1, errors.New("run aprefs apply <source> or aprefs skills sync first")
	}
	if o.cmd == "sync" && o.enable {
		return schedule(ctx, d, home, s, r, o, confirm)
	}
	if o.skillsOnly && !s.Skills.Enabled {
		return 1, errors.New("Skills not enabled; apply with --with-skills or run aprefs skills sync --enable")
	}
	source := s.Source
	if o.cmd == "apply" {
		source, err = parseSource(o.name, o.ref, o.path)
		if err != nil {
			return 2, err
		}
		if o.skills && !source.Remote && !o.skillsSync {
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
		if switching && s.Skills.effectiveMode() != SkillModeSync {
			s.Skills = Skills{}
			s.LastSync = ""
		} else if switching {
			s.LastSync = ""
		}
		s.Source = source
		s.Revision = rev
		s.Hash = digest(text)
		if o.skills {
			mode := SkillModeCheck
			autoSync := s.Skills.AutoSync
			summary := checkOnly
			if o.skillsSync {
				mode = SkillModeSync
				autoSync = o.enable || s.Schedule.Enabled || s.Skills.AutoSync
				summary = "auto-sync authorized"
			}
			cliPath := s.Skills.CLI
			if cliPath == "" {
				cliPath = skillsCLI()
			}
			s.Skills.Enabled = true
			s.Skills.Mode = mode
			s.Skills.AutoSync = autoSync
			s.Skills.CLI = cliPath
			s.Skills.Summary = summary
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
	skillsBlocked := false
	if s.Skills.Enabled && !o.rulesOnly && (o.cmd == "sync" || o.cmd == "apply") {
		if s.Skills.effectiveMode() == SkillModeSync {
			if !o.background || s.Skills.AutoSync {
				views, syncErr := s.Skills.syncManaged(ctx, d, home, o, func() error { return d.save(s) })
				r.SkillItems = views
				skillsBlocked = hasBlockedSkillView(views)
				extra = errors.Join(extra, syncErr)
			}
		} else {
			checkErr := s.Skills.check(ctx, home, source, o.acceptBaseline)
			if checkErr != nil {
				s.Skills.Summary = checkOnly + ": " + checkErr.Error()
				extra = errors.Join(extra, checkErr)
			}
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
	if skillsBlocked {
		return 3, errors.New("one or more Skills paused due to local edits or security audit; inspect output")
	}
	return 0, nil
}

func hasBlockedSkillView(views []SkillView) bool {
	for _, v := range views {
		if v.Status == "modified" || v.Status == "audit_blocked" || v.Status == "audit_unverified" {
			return true
		}
	}
	return false
}

func runStateSkillsSync(ctx context.Context, d store, home string, s *State, o options, r *report) (int, error) {
	if s.Skills.effectiveMode() != SkillModeSync {
		return 1, errors.New("Skills auto-sync is not enabled; run aprefs skills sync --enable")
	}
	if o.background && !s.Skills.AutoSync {
		return 0, nil
	}
	var persist func() error
	if !o.dry {
		persist = func() error { return d.save(s) }
	}
	views, err := s.Skills.syncManaged(ctx, d, home, o, persist)
	r.SkillItems = views
	if !o.dry {
		if saveErr := d.save(s); saveErr != nil {
			return 1, errors.Join(err, saveErr)
		}
	}
	r.state(s)
	if err != nil {
		return 1, err
	}
	if hasBlockedSkillView(views) {
		return 3, errors.New("one or more Skills paused due to local edits or security audit; inspect output")
	}
	return 0, nil
}

func executeSkills(ctx context.Context, d store, home string, s *State, o options, r *report, confirm func() bool) (int, error) {
	switch o.subcmd {
	case "auto":
		if !o.enable && !o.disable {
			return 0, nil
		}
		if o.enable && o.interval == 0 {
			o.interval = time.Hour
			if s.Schedule.Enabled {
				interval, err := time.ParseDuration(s.Schedule.Interval)
				if err != nil || interval < time.Minute || interval >= 24*time.Hour || interval%time.Minute != 0 {
					return 1, errors.New("invalid saved interval; specify --interval")
				}
				o.interval = interval
			}
		}
		return executeSkillsSync(ctx, d, home, s, o, r, confirm)
	case "list", "status", "info", "pause", "resume":
		views, err := s.Skills.listViews(ctx, home, o.skillSources, o.skillNames, o.agents)
		if err != nil {
			return 1, err
		}
		if o.subcmd == "info" || o.pause || o.resume {
			if len(views) != 1 {
				return 1, unknownSkill(o.skillNames[0])
			}
			if o.pause || o.resume {
				o.skillNames = []string{views[0].Name}
				code, err := executeSkillsSync(ctx, d, home, s, o, r, confirm)
				if err == nil {
					v := views[0]
					policy := s.Skills.skillPolicy(discoveredSkill{Name: v.Name, Source: v.Source, SourceType: v.SourceType})
					r.Notes = []string{fmt.Sprintf("%s: %s. Run aprefs skills info %s for details.", v.Name, policy, v.Name)}
				}
				return code, err
			}
		}
		r.SkillItems = views
		if len(views) == 0 {
			r.Notes = append(r.Notes, "No matching global Skills installed.")
		}
		return 0, nil

	case "export":
		cliPath, err := resolveSkillsCLI(s.Skills.CLI)
		if err != nil {
			return 1, err
		}
		if _, err := verifySkillsCLI(ctx, home, cliPath); err != nil {
			return 1, err
		}
		items, _, err := discoverGlobalSkills(ctx, home, cliPath)
		if err != nil {
			return 1, err
		}
		manifest, notes := exportSkillsManifest(items, o.skillSources, o.skillNames)
		r.SkillManifest = &manifest
		r.Notes = append(r.Notes, notes...)
		if o.outFile != "" && o.outFile != "-" {
			if err := writeManifestFile(o.outFile, manifest); err != nil {
				return 1, err
			}
			r.Notes = append(r.Notes, fmt.Sprintf("Exported %d skill(s) to %s", len(manifest.Skills), o.outFile))
		} else {
			r.rawManifest = true
		}
		return 0, nil

	case "restore":
		cliPath, err := resolveSkillsCLI(s.Skills.CLI)
		if err != nil {
			return 1, err
		}
		if _, err := verifySkillsCLI(ctx, home, cliPath); err != nil {
			return 1, err
		}
		manifest, err := readManifestInput(o.manifestFile)
		if err != nil {
			return 2, err
		}
		installed, _, err := discoverGlobalSkills(ctx, home, cliPath)
		if err != nil {
			return 1, err
		}
		r.Notes = append(r.Notes, fmt.Sprintf("Restore %d skill(s) from %s (audit-gated; already installed skills are skipped).", len(manifest.Skills), o.manifestFile))
		results, restoreErr := planAndRestoreSkills(ctx, home, cliPath, manifest, installed, o, confirm)
		r.SkillRestore = results
		if !o.dry && restoreErr == nil {
			// Record local baselines for newly restored skills so future syncs protect local edits.
			if refreshed, _, discErr := discoverGlobalSkills(ctx, home, cliPath); discErr == nil {
				for _, item := range refreshed {
					if s.Skills.baselineFor(item.Name) == "" {
						if h, hErr := treeHashDir(skillInstallDir(home, item)); hErr == nil {
							s.Skills.setBaseline(item.Name, h)
						}
					}
				}
				if s.Skills.CLI == "" {
					s.Skills.CLI = cliPath
				}
				_ = d.save(s)
				r.state(s)
			}
		}
		if restoreErr != nil {
			if strings.Contains(restoreErr.Error(), "confirmation required") {
				return 2, restoreErr
			}
			return 1, restoreErr
		}
		for _, item := range results {
			if item.Action == "audit_blocked" || item.Action == "audit_unverified" {
				return 3, errors.New("one or more manifest Skills were blocked by security audit")
			}
		}
		return 0, nil

	case "rollback":
		if len(s.Skills.Records) == 0 {
			return 1, errors.New("no skill rollback snapshots available")
		}
		if !o.dry {
			r.Notes = append(r.Notes, "Revert selected Skills to their pre-update snapshots and pause Skills auto-sync.")
			if !confirm() {
				return 2, errors.New("confirmation required; use --yes after review")
			}
		}
		views, rbErr := s.Skills.rollback(d, home, o.skillNames, o.dry)
		r.SkillItems = views
		if !o.dry {
			s.Skills.AutoSync = false
			if saveErr := d.save(s); saveErr != nil {
				return 1, errors.Join(rbErr, saveErr)
			}
			r.state(s)
		}
		if rbErr != nil {
			return 1, rbErr
		}
		return 0, nil

	case "sync", "check", "update":
		return executeSkillsSync(ctx, d, home, s, o, r, confirm)
	}
	return 2, errors.New("unknown skills subcommand")
}

func executeSkillsSync(ctx context.Context, d store, home string, s *State, o options, r *report, confirm func() bool) (int, error) {
	// Handle policy updates (--pause / --resume / --exclude / --include) without network.
	if o.pause || o.resume || o.exclude || o.include {
		if s.Skills.Records == nil {
			s.Skills.Records = map[string]SkillRecord{}
		}
		switch {
		case o.pause:
			s.Skills.PausedSources = addUniqueFold(s.Skills.PausedSources, o.skillSources...)
			for _, name := range o.skillNames {
				rec := s.Skills.Records[name]
				rec.Name = name
				rec.Paused = true
				s.Skills.Records[name] = rec
			}
			r.Notes = append(r.Notes, "Paused automatic updates for selected Skills/sources.")
		case o.resume:
			s.Skills.PausedSources = removeFold(s.Skills.PausedSources, o.skillSources...)
			for _, name := range o.skillNames {
				if rec, ok := s.Skills.Records[name]; ok {
					rec.Paused = false
					s.Skills.Records[name] = rec
				}
			}
			r.Notes = append(r.Notes, "Resumed automatic updates for selected Skills/sources.")
		case o.exclude:
			s.Skills.ExcludedSources = addUniqueFold(s.Skills.ExcludedSources, o.skillSources...)
			for _, name := range o.skillNames {
				rec := s.Skills.Records[name]
				rec.Name = name
				rec.Excluded = true
				s.Skills.Records[name] = rec
			}
			r.Notes = append(r.Notes, "Excluded selected Skills/sources from aprefs sync.")
		case o.include:
			s.Skills.ExcludedSources = removeFold(s.Skills.ExcludedSources, o.skillSources...)
			for _, name := range o.skillNames {
				if rec, ok := s.Skills.Records[name]; ok {
					rec.Excluded = false
					s.Skills.Records[name] = rec
				}
			}
			r.Notes = append(r.Notes, "Re-included selected Skills/sources in aprefs sync.")
		}
		if !o.dry {
			if err := d.save(s); err != nil {
				return 1, err
			}
		}
		r.state(s)
		return 0, nil
	}

	if o.disable {
		r.Notes = append(r.Notes, "Disable automatic Skills sync.")
		if o.dry {
			return 0, nil
		}
		s.Skills.AutoSync = false
		s.Skills.Summary = ""
		if s.Source.Name == "" && (s.Schedule.Installed || s.Schedule.Enabled) {
			cleanup, err := stopSchedule(ctx, d, home, s, run)
			r.state(s)
			if err != nil || cleanup != nil {
				return 1, errors.Join(err, cleanup)
			}
			return 0, nil
		}
		if s.Source.Name != "" && s.Schedule.Enabled {
			r.Notes = append(r.Notes, "Rules auto-sync remains active on the shared scheduler.")
		}
		if err := d.save(s); err != nil {
			return 1, err
		}
		r.state(s)
		return 0, nil
	}

	if o.enable {
		cliPath, err := resolveSkillsCLI(s.Skills.CLI)
		if err != nil {
			return 1, err
		}
		if _, err := verifySkillsCLI(ctx, home, cliPath); err != nil {
			return 1, err
		}
		if s.Schedule.Installed && !s.Schedule.Enabled {
			return 1, errors.New("retry sync --disable to finish cleanup before enabling")
		}
		scopeDesc := "all tracked global Skills (excluding paused/excluded items)"
		if o.allSkills {
			r.Notes = append(r.Notes, "Clear saved source and name filters and require verified audits. Keep local baselines, pauses and exclusions.")
		} else if len(o.skillSources)+len(o.skillNames)+len(s.Skills.ManagedSources)+len(s.Skills.ManagedSkills) > 0 {
			scopeDesc = "selected Skills/sources"
		}
		r.Notes = append(r.Notes,
			fmt.Sprintf("Authorize automatic audit-gated updates for %s every %s.", scopeDesc, o.interval.String()),
			"Flagged security audits and local modifications always pause updates. New upstream skills are never auto-installed.",
		)
		if !o.dry && !confirm() {
			return 2, errors.New("pass --yes to authorize Skills automatic sync")
		}
		if o.dry {
			return 0, nil
		}
		s.Skills.Enabled = true
		s.Skills.Mode = SkillModeSync
		s.Skills.AutoSync = true
		s.Skills.CLI = cliPath
		if o.allSkills {
			s.Skills.ManagedSources = nil
			s.Skills.ManagedSkills = nil
			s.Skills.AllowUnaudited = false
		} else if o.allowUnaudited {
			s.Skills.AllowUnaudited = true
		}
		if len(o.skillSources) > 0 {
			s.Skills.ManagedSources = addUniqueFold(s.Skills.ManagedSources, o.skillSources...)
			s.Skills.PausedSources = removeFold(s.Skills.PausedSources, o.skillSources...)
			s.Skills.ExcludedSources = removeFold(s.Skills.ExcludedSources, o.skillSources...)
		}
		if len(o.skillNames) > 0 {
			s.Skills.ManagedSkills = addUniqueFold(s.Skills.ManagedSkills, o.skillNames...)
			if s.Skills.Records != nil {
				for _, name := range o.skillNames {
					if rec, ok := s.Skills.Records[name]; ok {
						rec.Paused = false
						rec.Excluded = false
						s.Skills.Records[name] = rec
					}
				}
			}
		}
		// Capture local baselines for managed skills before activating the scheduler
		// so edits made after authorization are protected before the first scheduled run.
		if err := s.Skills.captureBaselines(ctx, home, cliPath); err != nil {
			return 1, err
		}
		if err := s.Schedule.configure(ctx, home, o.interval, true, run); err != nil {
			s.Schedule.Error = err.Error()
			_ = d.save(s)
			r.state(s)
			return 1, err
		}
		s.Skills.Summary = ""
		if err := d.save(s); err != nil {
			return 1, err
		}
		r.state(s)
		return 0, nil
	}

	// Foreground manual `aprefs skills sync`
	if !o.dry && (s.Skills.effectiveMode() != SkillModeSync || o.acceptBaseline) {
		if o.acceptBaseline {
			r.Notes = append(r.Notes, "Accept current local Skill files as the new baseline and sync eligible Skills.")
		} else {
			r.Notes = append(r.Notes, "Authorize audit-gated Skills updates (creates pre-update backups; pauses on local edits or flagged audits).")
		}
		if !confirm() {
			return 2, errors.New("confirmation required; use --yes after review")
		}
	}
	var persist func() error
	if !o.dry {
		s.Skills.Enabled = true
		s.Skills.Mode = SkillModeSync
		persist = func() error { return d.save(s) }
	}
	views, err := s.Skills.syncManaged(ctx, d, home, o, persist)
	if err != nil && views == nil {
		return 1, err
	}
	r.SkillItems = views
	if len(views) == 0 && err == nil {
		r.Notes = append(r.Notes, "No matching global Skills installed.")
	}
	if !o.dry {
		if saveErr := d.save(s); saveErr != nil {
			return 1, errors.Join(err, saveErr)
		}
		r.state(s)
	} else {
		r.Skills.Enabled = true
		r.Skills.Summary = s.Skills.Summary
	}
	if err != nil {
		return 1, err
	}
	if hasBlockedSkillView(views) {
		return 3, errors.New("one or more Skills paused due to local edits or security audit; inspect output")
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
		s.Skills.AutoSync = false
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
		if skillsCLI() == "" && s.Skills.CLI == "" {
			r.Notes = append(r.Notes, "Optional Skills CLI not on PATH")
		}
		if s.Skills.Enabled {
			if s.Skills.effectiveMode() == SkillModeSync {
				r.Notes = append(r.Notes, fmt.Sprintf("Skills mode: audit-gated sync (auto=%t)", s.Skills.AutoSync))
			} else {
				r.Notes = append(r.Notes, checkOnly)
			}
			cliPath, e := resolveSkillsCLI(s.Skills.CLI)
			if e != nil {
				r.Notes = append(r.Notes, "Skills CLI missing; install skills@"+supportedSkillsVersion+" globally")
			} else if _, e := verifySkillsCLI(ctx, home, cliPath); e != nil {
				r.Notes = append(r.Notes, "Skills CLI incompatible; install skills@"+supportedSkillsVersion+" globally")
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
		if o.skillsSync {
			r.Notes = append(r.Notes, "Global Skills: audit-gated automatic updates authorized (flagged or locally edited skills will pause).")
		} else if o.skills {
			r.Notes = append(r.Notes, "Global Skills: "+checkOnly+" (run 'aprefs skills sync --enable' to authorize automatic updates)")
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
		if s.Skills.effectiveMode() == SkillModeSync {
			r.Notes = append(r.Notes, "Sync managed global Skills (audit-gated)")
		} else {
			r.Notes = append(r.Notes, "Check global Skills from "+r.Source.Name)
		}
	}
}
