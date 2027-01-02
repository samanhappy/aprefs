package app

import (
	"fmt"
	"io"
	"strings"
	"time"
)

func unknownSkill(name string) error {
	return fmt.Errorf("expected one installed global Skill named %q; run aprefs skills list", name)
}

func (r report) skillAuto() string {
	if !r.Skills.AutoSync || r.Skills.effectiveMode() != SkillModeSync || !r.AutoSync.Enabled {
		return "off"
	}
	interval := strings.TrimSuffix(r.AutoSync.Interval, "0s")
	if strings.HasSuffix(r.AutoSync.Interval, "h0m0s") {
		interval = strings.TrimSuffix(r.AutoSync.Interval, "0m0s")
	}
	return "on · every " + interval
}

func (r report) showSkillSettings(out io.Writer) {
	s := r.Skills
	scope := "all tracked global Skills"
	filters := append([]string{}, s.ManagedSources...)
	filters = append(filters, s.ManagedSkills...)
	if len(filters) > 0 {
		scope = "selected: " + strings.Join(filters, ", ")
	}
	audit := "required"
	if s.AllowUnaudited {
		audit = "unverified updates allowed; flagged updates blocked"
	}
	checked := s.LastCheck
	if checked == "" {
		checked = "never"
	} else if t, err := time.Parse(time.RFC3339, checked); err == nil {
		checked = t.Local().Format("2006-01-02 15:04:05 MST")
	}
	fmt.Fprintf(out, "Auto-update     %s\nScope           %s\nSecurity audit  %s\nLocal edits     protected\nLast check      %s\n", r.skillAuto(), scope, audit, checked)
	if r.AutoSync.Error != "" {
		fmt.Fprintln(out, "Scheduler:", r.AutoSync.Error)
	}
}

func skillLabel(status string) string {
	switch status {
	case "tracked":
		return "not checked"
	case "audit_unverified":
		return "audit unavailable · update paused"
	case "audit_blocked":
		return "audit flagged · update blocked"
	case "modified":
		return "local changes · update paused"
	case "unmanaged":
		return "outside selected scope"
	case "untracked":
		return "no tracked source"
	case "update_available":
		return "update ready"
	}
	return strings.ReplaceAll(status, "_", " ")
}

func (r report) showDailySkills(out io.Writer) bool {
	switch r.skillCommand {
	case "info":
		if len(r.SkillItems) != 1 {
			return true
		}
		v := r.SkillItems[0]
		fmt.Fprintf(out, "%s\nSource          %s\n", v.Name, v.Source)
		if v.Commit != "" {
			fmt.Fprintf(out, "Installed       %.12s\n", v.Commit)
		}
		r.showSkillSettings(out)
		fmt.Fprintf(out, "Policy          %s\nStatus          %s\n", v.Policy, skillLabel(v.Status))
		if v.HasBackup {
			fmt.Fprintln(out, "Rollback backup available")
		}
		if v.Detail != "" {
			fmt.Fprintln(out, strings.TrimSuffix(v.Detail, " (update paused; review manually or pass --allow-unaudited)"))
		}
		switch v.Policy {
		case "paused":
			if containsFold(r.Skills.PausedSources, v.Source) {
				fmt.Fprintf(out, "Source paused. Review before running aprefs skills sync --resume --source %s\n", v.Source)
			} else {
				fmt.Fprintf(out, "To remove this pause, run aprefs skills resume %s\n", v.Name)
			}
		case "unmanaged":
			fmt.Fprintln(out, "Run aprefs skills auto on --dry-run to preview managing all tracked Skills.")
		case "managed":
			fmt.Fprintf(out, "Run aprefs skills check %s for a live check.\n", v.Name)
		}
		if strings.HasPrefix(v.Status, "audit_") {
			fmt.Fprintln(out, "Update available at last check.")
			slug := v.Name
			if v.RenamedFrom != "" {
				slug = v.RenamedFrom
			}
			if v.SourceType == "github" && repoName.MatchString(v.Source) {
				fmt.Fprintln(out, "Review:", skillAuditReviewURL(v.Source, slug))
			}
			if v.Policy == "managed" && r.Skills.AutoSync && r.AutoSync.Enabled {
				fmt.Fprintln(out, "The next scheduled run will check again.")
			}
		}
		if v.Modified {
			fmt.Fprintln(out, "Save your edits before restoring the original files.")
		}
	case "status", "auto":
		r.showSkillSettings(out)
		if r.skillCommand == "status" {
			managed, current, untracked := 0, 0, 0
			for _, v := range r.SkillItems {
				if v.Policy == "managed" {
					managed++
				}
				if v.Policy == "untracked" {
					untracked++
				}
				if v.Status == "up_to_date" || v.Status == "updated" {
					current++
				}
			}
			fmt.Fprintf(out, "\n%d installed · %d managed · %d untracked · %d current at last check\n", len(r.SkillItems), managed, untracked, current)
			for _, v := range r.SkillItems {
				if v.Status != "up_to_date" && v.Status != "updated" && v.Status != "untracked" {
					fmt.Fprintf(out, "  %-24s %s\n", v.Name, skillLabel(v.Status))
				}
			}
			fmt.Fprintln(out, "Run aprefs skills info <name> for details or aprefs skills check for live results.")
		}
	case "check", "update":
		for _, v := range r.SkillItems {
			fmt.Fprintf(out, "  %-24s %s\n", v.Name, skillLabel(v.Status))
			if v.Detail != "" {
				fmt.Fprintln(out, "    ", v.Detail)
			}
			if v.Audit != nil {
				for _, f := range v.Audit.Findings {
					fmt.Fprintf(out, "    Audit [%s %s]: %s\n", f.Provider, f.Severity, f.Summary)
				}
				if v.Audit.ReviewURL != "" {
					fmt.Fprintln(out, "    Review:", v.Audit.ReviewURL)
				}
			}
			if v.Status == "update_available" {
				fmt.Fprintf(out, "    Run aprefs skills update %s\n", v.Name)
			}
		}
		if len(r.SkillItems) > 0 {
			fmt.Fprintln(out, strings.TrimPrefix(strings.TrimPrefix(r.Skills.Summary, "auto-sync: "), "dry-run: "))
		}
	case "pause", "resume":
	default:
		return false
	}
	for _, note := range r.Notes {
		fmt.Fprintln(out, note)
	}
	return true
}
