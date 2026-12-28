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

const Version = "0.1.0"
const usage = `aprefs — Your agent preferences, everywhere.

Usage: aprefs <command> [options]
  apply <source>  Trust GitHub owner/repo or a local Markdown file/directory
  sync            Refresh managed files or configure a user task
  status          Inspect local files without fetching rules
  diff            Compare managed content with the source
  doctor          Check paths, dependencies, registration and source
  restore         Repair missing or edited managed content
  rollback        Revert clean targets to their previous snapshots
  uninstall       Remove managed rules and automatic sync

Run aprefs <command> --help for options. Use --version for the version.`

type options struct {
	cmd, name, path, ref                   string
	agents                                 []string
	interval                               time.Duration
	all, whole, skills, skillsSet          bool
	dry, yes, json, help, version          bool
	enable, disable, rulesOnly, skillsOnly bool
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
		f.BoolVar(&o.skills, "with-skills", false, "Check installed global Skills from this repository")
		f.StringVar(&o.path, "path", "", "Relative Markdown path")
		f.StringVar(&o.ref, "ref", "", "GitHub branch, tag or commit")
	case "sync":
		f.BoolVar(&o.enable, "enable", false, "Install or refresh native user task")
		f.BoolVar(&o.disable, "disable", false, "Unregister user task")
		f.BoolVar(&o.rulesOnly, "rules-only", false, "Skip Skills")
		f.BoolVar(&o.skillsOnly, "skills-only", false, "Skip rules")
		f.BoolVar(&o.acceptBaseline, "accept-baseline", false, "Accept checked Skill files as the new local baseline (requires --skills-only)")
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
	Agents                        []plan
	Discovery                     []agent  `json:",omitempty"`
	Notes                         []string `json:",omitempty"`
	Error                         string   `json:",omitempty"`
	DryRun                        bool
}

func (r *report) state(s *State) {
	r.Source = s.Source
	r.Revision = s.Revision
	r.LastSync = s.LastSync
	r.LastError = s.LastError
	r.AutoSync = s.Schedule
	r.Skills = s.Skills
	r.Skills.Baseline = nil
}
func (r report) show(out io.Writer) {
	if r.DryRun {
		fmt.Fprintln(out, "Dry run — no changes")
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
		fmt.Fprintln(out, "\nSkills    ", r.Skills.Summary)
	} else {
		fmt.Fprintln(out, "\nSkills     off")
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
	r := &report{DryRun: o.dry}
	code := 2
	if err == nil {
		var home string
		home, err = os.UserHomeDir()
		if err == nil && filepath.IsAbs(home) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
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
		if o.json || wantsJSON(args) {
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
