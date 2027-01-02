package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	flag "github.com/spf13/pflag"
)

const Version = "0.2.0"
const usage = `aprefs — Your agent preferences, everywhere.

Usage: aprefs <command> [options]
  apply <source>  Trust GitHub owner/repo or a local Markdown file/directory
  sync            Refresh managed files or configure a user task
  skills          Manage, sync, export, restore, and roll back global Skills
  status          Inspect local files without fetching rules
  diff            Compare managed content with the source
  doctor          Check paths, dependencies, registration and source
  restore         Repair missing or edited managed content
  rollback        Revert clean targets to their previous snapshots
  uninstall       Remove managed rules and automatic sync

Run aprefs <command> --help for options. Use --version for the version.`

const skillsUsage = `Usage: aprefs skills <subcommand> [options]
  status          Show automatic updates, local changes and last results
  list            List installed Skills, sources and agents
  info <name>     Inspect one Skill and explain blocked updates
  check [name]    Check for updates without changing files
  update [name]   Update eligible Skills after safety checks
  auto [on|off]   Show settings, enable all tracked Skills or disable updates
  pause <name>    Pause updates for one Skill
  resume <name>   Remove a per-Skill pause

Advanced:
  sync            Sync managed Skills or configure Skills auto-sync and policy
  rollback        Revert Skills to their pre-update backup snapshots
  export          Export a portable Skills manifest for cross-machine restore
  restore <file>  Preview or restore Skills from a portable manifest

Run aprefs skills <subcommand> --help for options.`

type options struct {
	cmd, subcmd, name, path, ref           string
	agents                                 []string
	skillSources, skillNames               []string
	outFile, manifestFile                  string
	interval                               time.Duration
	all, whole, skills, skillsSet          bool
	skillsSync                             bool
	dry, yes, json, help, version          bool
	enable, disable, rulesOnly, skillsOnly bool
	pause, resume, exclude, include        bool
	allowUnaudited, allSkills              bool
	original, background, acceptBaseline   bool
	usage                                  string
}

func wantsJSON(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == "--json" || a == "--json=true" {
			return true
		}
	}
	return false
}

func parseSkills(args []string, o *options) error {
	o.usage = skillsUsage
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		o.help = true
		return nil
	}
	o.subcmd = args[0]
	f := flag.NewFlagSet("skills "+o.subcmd, flag.ContinueOnError)
	f.SetOutput(io.Discard)
	f.BoolVarP(&o.help, "help", "h", false, "Show command usage")
	f.BoolVar(&o.json, "json", false, "Emit structured JSON")

	switch o.subcmd {
	case "status", "info":
	case "check":
		o.dry = true
	case "update":
		f.BoolVarP(&o.yes, "yes", "y", false, "Confirm updates without prompting (safety checks still apply)")
	case "auto":
		f.BoolVarP(&o.yes, "yes", "y", false, "Authorize all tracked global Skills with required audits")
		f.DurationVar(&o.interval, "interval", 0, "Shared schedule for auto on (default: current interval or 1h)")
		f.BoolVar(&o.dry, "dry-run", false, "Preview a schedule change")
	case "pause", "resume":
		o.pause, o.resume = o.subcmd == "pause", o.subcmd == "resume"
	case "list":
		f.StringArrayVar(&o.skillSources, "source", nil, "Filter by source repository (repeatable)")
		f.StringArrayVar(&o.skillNames, "skill", nil, "Filter by skill name (repeatable)")
		f.StringArrayVar(&o.agents, "agent", nil, "Filter by agent ID (repeatable)")
	case "sync":
		f.BoolVar(&o.dry, "dry-run", false, "Preview without writing")
		f.BoolVarP(&o.yes, "yes", "y", false, "Authorize the displayed operation")
		f.BoolVar(&o.enable, "enable", false, "Authorize Skills auto-sync and install/refresh native user task")
		f.BoolVar(&o.allSkills, "all", false, "With --enable, clear source/name limits and require audits for all tracked global Skills (keep pauses, exclusions and local baselines)")
		f.BoolVar(&o.disable, "disable", false, "Disable Skills auto-sync (unregisters task if Rules are not configured)")
		f.DurationVar(&o.interval, "interval", time.Hour, "Schedule interval in whole minutes (1m to 23h59m)")
		f.StringArrayVar(&o.skillSources, "source", nil, "Select or filter by source repository (repeatable)")
		f.StringArrayVar(&o.skillNames, "skill", nil, "Select or filter by skill name (repeatable)")
		f.BoolVar(&o.pause, "pause", false, "Pause automatic updates for matching --source or --skill")
		f.BoolVar(&o.resume, "resume", false, "Resume automatic updates for matching --source or --skill")
		f.BoolVar(&o.exclude, "exclude", false, "Exclude matching --source or --skill from aprefs sync")
		f.BoolVar(&o.include, "include", false, "Re-include matching --source or --skill in aprefs sync")
		f.BoolVar(&o.acceptBaseline, "accept-baseline", false, "Accept current local Skill files as the new baseline")
		f.BoolVar(&o.allowUnaudited, "allow-unaudited", false, "Allow updates when skills.sh has no audit record (never bypasses flagged findings)")
	case "rollback":
		f.BoolVar(&o.dry, "dry-run", false, "Preview without writing")
		f.BoolVarP(&o.yes, "yes", "y", false, "Authorize rollback without prompting")
	case "export":
		f.StringVarP(&o.outFile, "out", "o", "", "Write manifest JSON to file instead of stdout")
		f.StringArrayVar(&o.skillSources, "source", nil, "Filter exported skills by source (repeatable)")
		f.StringArrayVar(&o.skillNames, "skill", nil, "Filter exported skills by name (repeatable)")
	case "restore":
		f.BoolVar(&o.dry, "dry-run", false, "Preview without installing")
		f.BoolVarP(&o.yes, "yes", "y", false, "Authorize restore without prompting")
		f.StringVarP(&o.manifestFile, "file", "f", "", "Path to portable skills manifest (or '-' for stdin)")
		f.StringArrayVar(&o.skillSources, "source", nil, "Filter manifest entries by source (repeatable)")
		f.StringArrayVar(&o.skillNames, "skill", nil, "Filter manifest entries by name (repeatable)")
		f.StringArrayVar(&o.agents, "agent", nil, "Override target agent IDs (repeatable)")
		f.BoolVar(&o.allowUnaudited, "allow-unaudited", false, "Allow restoring skills when skills.sh has no audit record (never bypasses flagged findings)")
	default:
		return errors.New("unknown skills subcommand; see aprefs skills --help")
	}

	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	arg := ""
	switch o.subcmd {
	case "check", "update":
		arg = " [name]"
	case "info", "pause", "resume":
		arg = " <name>"
	case "auto":
		arg = " [on|off]"
	case "rollback":
		arg = " [skill...]"
	case "restore":
		arg = " <file>"
	}
	o.usage = "Usage: aprefs skills " + o.subcmd + arg + " [options]\n" + f.FlagUsages()
	switch o.subcmd {
	case "auto":
		o.usage += "\nShow settings with no arguments. Use auto on --dry-run to preview clearing filters and requiring audits. Auto off leaves scheduled Rules running."
	case "check", "update":
		o.usage += "\nOmit the name for all managed Skills. Missing audits and local edits pause updates. Use check for a read-only preview."
	case "info", "status":
		o.usage += "\nShows saved results and local changes. Use aprefs skills check for live results."
	}
	if o.help {
		return nil
	}

	switch o.subcmd {
	case "auto":
		switch {
		case f.NArg() == 0 && !f.Changed("interval") && !o.yes && !o.dry:
		case f.NArg() == 1 && f.Arg(0) == "on":
			o.enable, o.allSkills = true, true
		case f.NArg() == 1 && f.Arg(0) == "off" && !f.Changed("interval"):
			o.disable = true
		default:
			return errors.New(o.usage)
		}
	case "info", "pause", "resume", "check", "update":
		if f.NArg() == 1 && strings.TrimSpace(f.Arg(0)) != "" {
			o.skillNames = []string{strings.TrimSpace(f.Arg(0))}
		} else if f.NArg() != 0 || (o.subcmd != "check" && o.subcmd != "update") {
			return errors.New(o.usage)
		}
	case "rollback":
		o.skillNames = append(o.skillNames, f.Args()...)
	case "restore":
		if o.manifestFile == "" && f.NArg() == 1 {
			o.manifestFile = f.Arg(0)
		} else if o.manifestFile != "" && f.NArg() == 0 {
			// ok
		} else {
			return errors.New(o.usage)
		}
	default:
		if f.NArg() != 0 {
			return errors.New(o.usage)
		}
	}

	if o.subcmd == "sync" || (o.subcmd == "auto" && f.Changed("interval")) {
		if o.allSkills && (!o.enable || len(o.skillSources) > 0 || len(o.skillNames) > 0 || o.acceptBaseline || o.allowUnaudited) {
			return errors.New("--all requires --enable and cannot be combined with --source, --skill, --accept-baseline or --allow-unaudited")
		}
		policyOps := 0
		for _, b := range []bool{o.pause, o.resume, o.exclude, o.include} {
			if b {
				policyOps++
			}
		}
		if policyOps > 1 {
			return errors.New("choose only one of --pause, --resume, --exclude, or --include")
		}
		if policyOps > 0 && (o.enable || o.disable || o.acceptBaseline) {
			return errors.New("incompatible options; see aprefs skills sync --help")
		}
		if policyOps > 0 && len(o.skillSources) == 0 && len(o.skillNames) == 0 {
			return errors.New("specify at least one --source or --skill")
		}
		if o.enable && o.disable {
			return errors.New("incompatible options; see aprefs skills sync --help")
		}
		if f.Changed("interval") && !o.enable {
			return errors.New("incompatible options; --interval requires --enable")
		}
		if o.interval < time.Minute || o.interval >= 24*time.Hour || o.interval%time.Minute != 0 {
			return errors.New("interval must be 1 to 1439 whole minutes")
		}
	}
	return nil
}

func parse(args []string) (o options, err error) {
	o.usage = usage
	if len(args) > 1 && (args[0] == "--json" || args[0] == "--json=true") {
		args = append(slices.Clone(args[1:]), args[0])
	}
	o.json = wantsJSON(args)
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		o.help = true
		return
	}
	if args[0] == "--version" || args[0] == "-v" {
		o.version = true
		return
	}
	o.cmd = args[0]
	if o.cmd == "skills" {
		err = parseSkills(args[1:], &o)
		return
	}
	f := flag.NewFlagSet(o.cmd, flag.ContinueOnError)
	f.SetOutput(io.Discard)
	f.BoolVarP(&o.help, "help", "h", false, "Show command usage")
	f.BoolVar(&o.version, "version", false, "Print version")
	f.BoolVar(&o.json, "json", false, "Emit structured JSON")
	if o.cmd != "status" && o.cmd != "doctor" && o.cmd != "diff" {
		f.BoolVar(&o.dry, "dry-run", false, "Preview without writing")
		f.BoolVarP(&o.yes, "yes", "y", false, "Authorize the displayed operation and trust future changes if scheduled")
	}
	if o.cmd == "apply" || o.cmd == "diff" || o.cmd == "restore" || o.cmd == "rollback" {
		f.StringArrayVar(&o.agents, "agent", nil, "Select agent ("+strings.Join(agentNames(), ", ")+") (repeatable)")
	}
	if o.cmd == "sync" || o.cmd == "apply" {
		f.DurationVar(&o.interval, "interval", time.Hour, "Schedule interval in whole minutes (1m to 23h59m)")
	}
	switch o.cmd {
	case "apply":
		f.BoolP("global", "g", true, "Use global instructions")
		f.BoolVar(&o.all, "all", false, "Include all supported agents")
		f.BoolVar(&o.whole, "whole-file", false, "Replace entire target instead of adding a section")
		f.BoolVar(&o.enable, "auto-sync", false, "Install native user task")
		f.BoolVar(&o.skills, "with-skills", false, "Enable Skills monitoring (check-only by default; add --skills-sync for auto-updates)")
		f.BoolVar(&o.skillsSync, "skills-sync", false, "Authorize audit-gated automatic Skills updates alongside --with-skills")
		f.StringVar(&o.path, "path", "", "Relative Markdown path")
		f.StringVar(&o.ref, "ref", "", "GitHub branch, tag or commit")
	case "sync":
		f.BoolVar(&o.enable, "enable", false, "Install or refresh native user task")
		f.BoolVar(&o.disable, "disable", false, "Unregister user task")
		f.BoolVar(&o.rulesOnly, "rules-only", false, "Skip Skills")
		f.BoolVar(&o.skillsOnly, "skills-only", false, "Skip rules")
		f.BoolVar(&o.acceptBaseline, "accept-baseline", false, "Accept checked Skill files as the new local baseline (requires --skills-only)")
		f.BoolVar(&o.allowUnaudited, "allow-unaudited", false, "Allow Skills updates when skills.sh has no audit record")
		f.BoolVar(&o.background, "background", false, "")
		_ = f.MarkHidden("background")
	case "restore":
		f.BoolVar(&o.original, "original", false, "Return ownership and restore original files as for uninstall")
	case "status", "doctor", "diff", "uninstall", "rollback":
	default:
		return o, errors.New("unknown command; see aprefs --help")
	}
	if err = f.Parse(args[1:]); err != nil {
		return
	}
	arg := ""
	if o.cmd == "apply" {
		arg = " <source>"
	}
	o.usage = "Usage: aprefs " + o.cmd + arg + " [options]\n" + f.FlagUsages()
	if o.help || o.version {
		return
	}
	if o.cmd == "apply" && f.NArg() == 1 {
		o.name = f.Arg(0)
	} else if o.cmd == "apply" || f.NArg() != 0 {
		return o, errors.New(o.usage)
	}
	if o.original && len(o.agents) > 0 {
		return o, errors.New("restore --original removes all targets and cannot use --agent")
	}
	if o.acceptBaseline && (!o.skillsOnly || o.background) {
		return o, errors.New("use sync --skills-only --accept-baseline in the foreground")
	}
	if o.all && len(o.agents) > 0 || o.rulesOnly && o.skillsOnly || o.enable && o.disable || (o.enable || o.disable) && (o.rulesOnly || o.skillsOnly || o.background) || (o.cmd == "sync" || o.cmd == "apply") && f.Changed("interval") && !o.enable {
		return o, errors.New("incompatible options; see command --help")
	}
	if o.cmd == "apply" {
		o.skillsSet = f.Changed("with-skills")
		if o.skillsSync {
			o.skills = true
		}
		if global, _ := f.GetBool("global"); !global {
			return o, errors.New("only global scope is supported")
		}
	}
	if o.cmd == "apply" || o.cmd == "sync" {
		if o.interval < time.Minute || o.interval >= 24*time.Hour || o.interval%time.Minute != 0 {
			return o, errors.New("interval must be 1 to 1439 whole minutes")
		}
	}
	return
}

type report struct {
	Preview                       string `json:",omitempty"`
	Source                        Source
	Revision, LastSync, LastError string
	AutoSync                      Schedule
	Next                          string `json:",omitempty"`
	Skills                        Skills
	SkillItems                    []SkillView        `json:",omitempty"`
	SkillRestore                  []SkillRestoreItem `json:",omitempty"`
	SkillManifest                 *SkillsManifest    `json:",omitempty"`
	Agents                        []plan
	Discovery                     []agent  `json:",omitempty"`
	Notes                         []string `json:",omitempty"`
	Error                         string   `json:",omitempty"`
	DryRun                        bool
	rawManifest                   bool
	skillCommand                  string
}

func (r *report) state(s *State) {
	r.Source = s.Source
	r.Revision = s.Revision
	r.LastSync = s.LastSync
	r.LastError = s.LastError
	r.AutoSync = s.Schedule
	r.Skills = s.Skills
	r.Skills.Baseline = nil
	r.Skills.Records = nil
}
func (r report) show(out io.Writer) {
	if r.rawManifest && r.SkillManifest != nil {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		_ = enc.Encode(r.SkillManifest)
		return
	}
	if r.DryRun {
		fmt.Fprintln(out, "Dry run — no changes")
	}
	if r.showDailySkills(out) {
		return
	}
	if r.Source.Name != "" {
		ref := r.Source.Ref
		if ref == "" && r.Source.Remote {
			ref = "HEAD"
		}
		fmt.Fprintln(out, "Source    ", strings.TrimSpace(strings.Join([]string{r.Source.Name, ref, r.Source.Path}, " ")))
		fmt.Fprintf(out, "Revision   %.12s\n", r.Revision)
	}
	if r.LastSync != "" {
		fmt.Fprintln(out, "Last sync ", r.LastSync)
	}
	if r.LastError != "" {
		fmt.Fprintln(out, "Last error", r.LastError)
	}
	auto := "off"
	if r.AutoSync.Enabled {
		auto = "every " + r.AutoSync.Interval
	}
	fmt.Fprintln(out, "Auto-sync ", auto)
	if r.Next != "" {
		fmt.Fprintln(out, "Next run  ", r.Next)
	}
	if r.AutoSync.Error != "" {
		fmt.Fprintln(out, "Scheduler:", r.AutoSync.Error)
	}
	for _, a := range r.Discovery {
		fmt.Fprintf(out, "%-17s detected=%t %s\n", a.Name, a.Detected, a.Path)
		for _, w := range a.Warnings {
			fmt.Fprintln(out, "  Warning:", w)
		}
	}
	if len(r.Agents) > 0 {
		fmt.Fprintln(out, "\nAgents")
	}
	for _, p := range r.Agents {
		fmt.Fprintf(out, "  %-17s %-18s  %s\n", p.Name, p.Action, p.Path)
		if len(r.Discovery) == 0 {
			for _, w := range p.Warnings {
				fmt.Fprintln(out, "  Warning:", w)
			}
		}
		fmt.Fprint(out, p.Diff)
	}
	if r.Skills.Enabled {
		fmt.Fprintf(out, "\nSkills     %s · auto-update %s\n", r.Skills.effectiveMode(), r.skillAuto())
		if r.Skills.Summary != "" && !strings.HasPrefix(r.Skills.Summary, "auto-sync enabled") {
			fmt.Fprintln(out, "Last result", strings.TrimPrefix(r.Skills.Summary, "auto-sync: "))
		}
	} else if len(r.SkillItems) == 0 && len(r.SkillRestore) == 0 {
		fmt.Fprintln(out, "\nSkills     off")
	}
	if len(r.SkillItems) > 0 {
		fmt.Fprintln(out, "\nGlobal Skills")
		for _, item := range r.SkillItems {
			agents := "-"
			if len(item.Agents) > 0 {
				agents = strings.Join(item.Agents, ",")
			}
			src := item.Source
			if src == "" {
				src = "(untracked)"
			}
			fmt.Fprintf(out, "  %-24s %-16s %-10s  %s  [%s]\n", item.Name, item.Status, item.Policy, src, agents)
			if item.Detail != "" {
				fmt.Fprintln(out, "    ", item.Detail)
			}
			if item.Audit != nil && len(item.Audit.Findings) > 0 {
				for _, f := range item.Audit.Findings {
					fmt.Fprintf(out, "    Audit [%s %s]: %s\n", f.Provider, f.Severity, f.Summary)
				}
			}
		}
	}
	if len(r.SkillRestore) > 0 {
		fmt.Fprintln(out, "\nSkills Restore")
		for _, item := range r.SkillRestore {
			agents := "-"
			if len(item.Agents) > 0 {
				agents = strings.Join(item.Agents, ",")
			}
			fmt.Fprintf(out, "  %-24s %-18s  %s  [%s]\n", item.Name, item.Action, item.Source, agents)
			if item.Reason != "" {
				fmt.Fprintln(out, "    ", item.Reason)
			}
		}
	}
	if r.Preview != "" {
		fmt.Fprintln(out, "\n--- Incoming rules ---")
		for _, line := range strings.Split(strings.TrimSuffix(strings.ReplaceAll(r.Preview, "\r\n", "\n"), "\n"), "\n") {
			// Separate untrusted source text from the CLI's own prompts.
			var display strings.Builder
			display.WriteString("  | ")
			for _, ch := range line {
				if unicode.IsControl(ch) && ch != '\t' || unicode.Is(unicode.Bidi_Control, ch) {
					fmt.Fprintf(&display, "\\u%04x", ch)
				} else {
					display.WriteRune(ch)
				}
			}
			fmt.Fprintln(out, display.String())
		}
		fmt.Fprintln(out, "--- End of rules ---")
	}
	for _, n := range r.Notes {
		fmt.Fprintln(out, n)
	}
}
func Main(args []string, in io.Reader, out, stderr io.Writer) int {
	o, err := parse(args)
	if err == nil && (o.help || o.version) {
		msg := o.usage
		if o.version {
			msg = Version
		}
		if o.json {
			json.NewEncoder(out).Encode(map[string]string{"result": msg})
		} else {
			fmt.Fprintln(out, msg)
		}
		return 0
	}
	r := &report{DryRun: o.dry, skillCommand: o.subcmd}
	code := 2
	if err == nil {
		var home string
		home, err = os.UserHomeDir()
		if err == nil && filepath.IsAbs(home) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			code, err = execute(ctx, home, o, r, func() bool {
				if o.yes || o.dry {
					return true
				}
				if o.json || o.background {
					return false
				}
				if f, ok := in.(*os.File); ok {
					info, e := f.Stat()
					if e != nil || info.Mode()&os.ModeCharDevice == 0 {
						return false
					}
				}
				r.show(stderr)
				fmt.Fprint(stderr, "Proceed? [y/N] ")
				line, _ := bufio.NewReader(in).ReadString('\n')
				return slices.Contains([]string{"yes", "y"}, strings.ToLower(strings.TrimSpace(line)))
			})
		} else {
			err = errors.New("absolute user home required")
		}
	}
	if err != nil {
		r.Error = err.Error()
	}
	if !o.background {
		if !o.dry {
			r.Preview = ""
		}
		if r.rawManifest && r.SkillManifest != nil && err == nil {
			r.show(out)
			for _, n := range r.Notes {
				fmt.Fprintln(stderr, "aprefs:", n)
			}
		} else if o.json || wantsJSON(args) {
			json.NewEncoder(out).Encode(r)
		} else {
			if code != 2 {
				r.show(out)
			}
			if err != nil {
				fmt.Fprintln(stderr, "aprefs:", err)
			}
		}
	}
	return code
}
