package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

type SkillMode string

const (
	SkillModeOff   SkillMode = ""
	SkillModeCheck SkillMode = "check"
	SkillModeSync  SkillMode = "sync"
)

// SkillRecord stores per-skill local baseline, policy, status, and rollback backup.
type SkillRecord struct {
	Name        string       `json:"name"`
	Source      string       `json:"source,omitempty"`
	SourceType  string       `json:"sourceType,omitempty"`
	SourceURL   string       `json:"sourceUrl,omitempty"`
	Ref         string       `json:"ref,omitempty"`
	Commit      string       `json:"commit,omitempty"`
	SkillPath   string       `json:"skillPath,omitempty"`
	RenamedFrom string       `json:"renamedFrom,omitempty"`
	InstallMode string       `json:"installMode,omitempty"`
	Agents      []string     `json:"agents,omitempty"`
	Baseline    string       `json:"baseline,omitempty"`
	LastStatus  string       `json:"lastStatus,omitempty"`
	LastError   string       `json:"lastError,omitempty"`
	LastSync    string       `json:"lastSync,omitempty"`
	Paused      bool         `json:"paused,omitempty"`
	Excluded    bool         `json:"excluded,omitempty"`
	Previous    *SkillBackup `json:"previous,omitempty"`
}

// Skills holds global Skills configuration and runtime tracking inside State.
type Skills struct {
	Enabled                 bool
	Mode                    SkillMode `json:",omitempty"`
	AutoSync                bool      `json:",omitempty"`
	AllowUnaudited          bool      `json:",omitempty"`
	CLI, Summary, LastCheck string
	LastSync                string                 `json:",omitempty"`
	LastError               string                 `json:",omitempty"`
	Baseline                map[string]string      `json:",omitempty"`
	ManagedSources          []string               `json:",omitempty"`
	ManagedSkills           []string               `json:",omitempty"`
	PausedSources           []string               `json:",omitempty"`
	ExcludedSources         []string               `json:",omitempty"`
	Records                 map[string]SkillRecord `json:",omitempty"`
}

// SkillView is the user-facing and JSON representation of a globally installed skill.
type SkillView struct {
	Commit      string            `json:"commit,omitempty"`
	Name        string            `json:"name"`
	Source      string            `json:"source,omitempty"`
	SourceType  string            `json:"sourceType,omitempty"`
	Ref         string            `json:"ref,omitempty"`
	RenamedFrom string            `json:"renamedFrom,omitempty"`
	InstallMode string            `json:"installMode,omitempty"`
	Agents      []string          `json:"agents,omitempty"`
	Policy      string            `json:"policy"` // managed, paused, excluded, unmanaged, untracked, local
	Status      string            `json:"status"` // up_to_date, outdated, update_available, updated, modified, audit_blocked, audit_unverified, paused, excluded, skipped, failed, rolled_back
	Detail      string            `json:"detail,omitempty"`
	Modified    bool              `json:"modified,omitempty"`
	HasBackup   bool              `json:"hasBackup,omitempty"`
	Audit       *SkillAuditResult `json:"audit,omitempty"`
}

type discoveredSkill struct {
	Name        string
	Path        string
	Scope       string
	AgentIDs    []string
	Source      string
	SourceURL   string
	SourceType  string
	Ref         string
	Commit      string
	SkillPath   string
	RenamedFrom string
	InstallMode string
	FolderHash  string
	Status      string
}

type globalLockFile struct {
	Version int                        `json:"version"`
	Skills  map[string]globalLockEntry `json:"skills"`
}

type globalLockEntry struct {
	Source          string `json:"source"`
	SourceType      string `json:"sourceType"`
	SourceURL       string `json:"sourceUrl"`
	Ref             string `json:"ref"`
	Commit          string `json:"commit"`
	SkillPath       string `json:"skillPath"`
	SkillName       string `json:"skillName"`
	SkillFolderHash string `json:"skillFolderHash"`
	InstallMode     string `json:"installMode"`
}

type limitedBuffer struct{ data bytes.Buffer }

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.data.Len()+len(p) > 1<<20 {
		return 0, errors.New("output limit exceeded")
	}
	return b.data.Write(p)
}

func run(ctx context.Context, bin string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.WaitDelay = time.Second
	if home, err := os.UserHomeDir(); err == nil {
		cmd.Dir = home
	}
	var b limitedBuffer
	cmd.Stdout = &b
	cmd.Env = append(os.Environ(), "SKILLS_NO_TELEMETRY=1", "DO_NOT_TRACK=1")
	err := cmd.Run()
	return strings.TrimSpace(b.data.String()), err
}

func runSkillsCmd(ctx context.Context, home, bin string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.WaitDelay = time.Second
	if home != "" {
		cmd.Dir = home
	}
	var stdout, stderr limitedBuffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.Env = append(os.Environ(), "SKILLS_NO_TELEMETRY=1", "DISABLE_TELEMETRY=1", "DO_NOT_TRACK=1")
	// launchd may omit the NVM directory containing both skills and node.
	dir := filepath.Dir(bin)
	if _, err := exec.LookPath("node"); err != nil && filepath.IsAbs(bin) && !strings.ContainsRune(dir, os.PathListSeparator) && exists(filepath.Join(dir, "node")) {
		path := dir
		if current := os.Getenv("PATH"); current != "" {
			path = current + string(os.PathListSeparator) + dir
		}
		cmd.Env = append(cmd.Env, "PATH="+path)
	}
	err := cmd.Run()
	out := strings.TrimSpace(stdout.data.String())
	if err != nil && out == "" {
		out = strings.TrimSpace(stderr.data.String())
	}
	return out, err
}

func treeHashDir(root string) (string, error) {
	return hashSkillFiles(root, nil)
}

func hashSkillFiles(root string, verify func(string, []byte) error) (string, error) {
	if err := safePath(root); err != nil {
		return "", err
	}
	h := sha256.New()
	var size int64
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return errors.New("unsupported skill entry")
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Size() > 16<<20 {
			return errors.New("skill file too large")
		}
		size += info.Size()
		if size > 64<<20 {
			return errors.New("skill too large")
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if verify != nil {
			if err := verify(rel, b); err != nil {
				return err
			}
		}
		fmt.Fprintf(h, "%q %x\n", rel, sha256.Sum256(b))
		return nil
	})
	return fmt.Sprintf("%x", h.Sum(nil)), err
}

func treeHash(home, name string) (string, error) {
	if !filepath.IsLocal(name) || name == "." || strings.ContainsAny(name, "/\\:") {
		return "", errors.New("invalid skill name")
	}
	root := filepath.Join(home, ".agents", "skills", name)
	return treeHashDir(root)
}

func skillInstallDir(home string, item discoveredSkill) string {
	if item.Path != "" && filepath.IsAbs(item.Path) && exists(item.Path) {
		return item.Path
	}
	folder := sanitizeSkillFolder(item.Name)
	p := filepath.Join(home, ".agents", "skills", folder)
	if exists(p) {
		return p
	}
	return filepath.Join(home, ".agents", "skills", item.Name)
}

func validCLIName(p string) bool {
	switch strings.ToLower(filepath.Base(p)) {
	case "skills", "skills.exe", "skills.cmd", "skills.bat":
		return true
	}
	return false
}

func skillsCLI() string {
	path, err := exec.LookPath("skills")
	if err != nil || !filepath.IsAbs(path) || strings.Contains(filepath.ToSlash(path), "/_npx/") {
		return ""
	}
	return path
}

func resolveSkillsCLI(saved string) (string, error) {
	if saved != "" && filepath.IsAbs(saved) && validCLIName(saved) && exists(saved) {
		return saved, nil
	}
	if p := skillsCLI(); p != "" {
		return p, nil
	}
	return "", errors.New("install skills@" + supportedSkillsVersion + " globally (npm install -g skills) and retry")
}

const supportedSkillsVersion = "1.12.2"
const checkOnly = "check only (unattended approval may bypass audit findings)"

// Accept stable patches with the same CLI contract. Validate every response
// before committing any observations, including on an explicit baseline reset.
func compatibleSkills(version string) bool {
	patch, ok := strings.CutPrefix(version, "1.12.")
	n, err := strconv.ParseUint(patch, 10, 32)
	return ok && err == nil && n >= 2 && strconv.FormatUint(n, 10) == patch
}

func verifySkillsCLI(ctx context.Context, home, cliPath string) (string, error) {
	if cliPath == "" {
		return "", errors.New("install skills@" + supportedSkillsVersion + " globally (npm install -g skills)")
	}
	v, err := runSkillsCmd(ctx, home, cliPath, "--version")
	if err != nil || !compatibleSkills(v) {
		return "", errors.New("Skills requires a stable >=1.12.2 release and Node on PATH")
	}
	return v, nil
}

func globalSkillLockPath(home string) string {
	if xdg := os.Getenv("XDG_STATE_HOME"); xdg != "" && filepath.IsAbs(xdg) {
		return filepath.Join(xdg, "skills", ".skill-lock.json")
	}
	return filepath.Join(home, ".agents", ".skill-lock.json")
}

func readGlobalSkillLock(home string) (globalLockFile, string) {
	p := globalSkillLockPath(home)
	b, err := os.ReadFile(p)
	if err != nil {
		return globalLockFile{}, p
	}
	var lock globalLockFile
	if json.Unmarshal(b, &lock) != nil || lock.Skills == nil {
		return globalLockFile{}, p
	}
	return lock, p
}

func discoverGlobalSkills(ctx context.Context, home, cliPath string) ([]discoveredSkill, string, error) {
	out, err := runSkillsCmd(ctx, home, cliPath, "list", "-g", "--json")
	if err != nil {
		return nil, "", fmt.Errorf("skills list -g --json failed: %w", err)
	}
	var rows []struct {
		Name        string   `json:"name"`
		Path        string   `json:"path"`
		Scope       string   `json:"scope"`
		Agents      []string `json:"agents"`
		AgentIDs    []string `json:"agentIds"`
		Source      string   `json:"source"`
		SourceURL   string   `json:"sourceUrl"`
		SourceType  string   `json:"sourceType"`
		RenamedFrom string   `json:"renamedFrom"`
		Status      string   `json:"status"`
	}
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		return nil, "", errors.New("invalid skills list JSON output")
	}
	lock, lockPath := readGlobalSkillLock(home)
	lockBySanitized := map[string]globalLockEntry{}
	for k, v := range lock.Skills {
		lockBySanitized[sanitizeSkillFolder(k)] = v
	}

	var items []discoveredSkill
	for _, r := range rows {
		if r.Scope != "" && r.Scope != "global" {
			continue
		}
		if r.Status == "missing" {
			continue
		}
		entry, ok := lock.Skills[r.Name]
		if !ok {
			entry = lockBySanitized[sanitizeSkillFolder(r.Name)]
		}
		agents := r.AgentIDs
		if len(agents) == 0 {
			agents = r.Agents
		}
		src := r.Source
		if src == "" {
			src = entry.Source
		}
		srcType := r.SourceType
		if srcType == "" {
			srcType = entry.SourceType
		}
		srcURL := r.SourceURL
		if srcURL == "" {
			srcURL = entry.SourceURL
		}
		renamed := r.RenamedFrom
		if renamed == "" {
			renamed = entry.SkillName
		}
		items = append(items, discoveredSkill{
			Name:        r.Name,
			Path:        r.Path,
			Scope:       "global",
			AgentIDs:    agents,
			Source:      src,
			SourceURL:   srcURL,
			SourceType:  srcType,
			Ref:         entry.Ref,
			Commit:      entry.Commit,
			SkillPath:   entry.SkillPath,
			RenamedFrom: renamed,
			InstallMode: entry.InstallMode,
			FolderHash:  entry.SkillFolderHash,
			Status:      r.Status,
		})
	}
	slices.SortFunc(items, func(a, b discoveredSkill) int {
		if c := strings.Compare(strings.ToLower(a.Source), strings.ToLower(b.Source)); c != 0 {
			return c
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return items, lockPath, nil
}

func matchesAnySource(source string, filters []string) bool {
	if len(filters) == 0 {
		return true
	}
	for _, f := range filters {
		if strings.EqualFold(strings.TrimSpace(source), strings.TrimSpace(f)) {
			return true
		}
	}
	return false
}

func matchesAnySkill(name string, filters []string) bool {
	if len(filters) == 0 {
		return true
	}
	for _, f := range filters {
		if strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(f)) {
			return true
		}
	}
	return false
}

func containsFold(list []string, target string) bool {
	for _, item := range list {
		if strings.EqualFold(strings.TrimSpace(item), strings.TrimSpace(target)) {
			return true
		}
	}
	return false
}

func addUniqueFold(list []string, values ...string) []string {
	out := slices.Clone(list)
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" || containsFold(out, v) {
			continue
		}
		out = append(out, v)
	}
	slices.Sort(out)
	return out
}

func removeFold(list []string, values ...string) []string {
	var out []string
	for _, item := range list {
		if !containsFold(values, item) {
			out = append(out, item)
		}
	}
	return out
}

func (s *Skills) effectiveMode() SkillMode {
	if !s.Enabled {
		return SkillModeOff
	}
	if s.Mode == SkillModeSync {
		return SkillModeSync
	}
	return SkillModeCheck
}

func (s *Skills) skillPolicy(item discoveredSkill) string {
	if item.Source == "" || item.SourceType == "" {
		return "untracked"
	}
	if item.SourceType == "local" {
		return "local"
	}
	rec := s.Records[item.Name]
	if rec.Excluded || containsFold(s.ExcludedSources, item.Source) {
		return "excluded"
	}
	if rec.Paused || containsFold(s.PausedSources, item.Source) {
		return "paused"
	}
	if len(s.ManagedSources) > 0 || len(s.ManagedSkills) > 0 {
		if containsFold(s.ManagedSources, item.Source) || containsFold(s.ManagedSkills, item.Name) {
			return "managed"
		}
		return "unmanaged"
	}
	return "managed"
}

func (s *Skills) baselineFor(name string) string {
	if rec, ok := s.Records[name]; ok && rec.Baseline != "" {
		return rec.Baseline
	}
	return s.Baseline[name]
}

func (s *Skills) setBaseline(name, hash string) {
	if s.Baseline == nil {
		s.Baseline = map[string]string{}
	}
	s.Baseline[name] = hash
	if s.Records == nil {
		s.Records = map[string]SkillRecord{}
	}
	rec := s.Records[name]
	rec.Name = name
	rec.Baseline = hash
	s.Records[name] = rec
}

func (s *Skills) listViews(ctx context.Context, home string, sourceFilter, skillFilter, agentFilter []string) ([]SkillView, error) {
	cliPath, err := resolveSkillsCLI(s.CLI)
	if err != nil {
		return nil, err
	}
	if _, err := verifySkillsCLI(ctx, home, cliPath); err != nil {
		return nil, err
	}
	items, _, err := discoverGlobalSkills(ctx, home, cliPath)
	if err != nil {
		return nil, err
	}
	var views []SkillView
	for _, item := range items {
		if !matchesAnySource(item.Source, sourceFilter) || !matchesAnySkill(item.Name, skillFilter) {
			continue
		}
		if len(agentFilter) > 0 {
			matched := false
			for _, a := range item.AgentIDs {
				if containsFold(agentFilter, a) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		rec := s.Records[item.Name]
		policy := s.skillPolicy(item)
		status, detail := rec.LastStatus, rec.LastError
		if policy != "managed" {
			status, detail = policy, ""
		} else if slices.Contains([]string{"", "paused", "excluded", "unmanaged", "untracked", "local", "modified"}, status) {
			status, detail = "tracked", ""
		}
		modified := false
		if base := s.baselineFor(item.Name); base != "" {
			if hash, err := treeHashDir(skillInstallDir(home, item)); err != nil {
				status, detail = "failed", "cannot verify local files: "+err.Error()
			} else if base != hash {
				modified = true
				status, detail = "modified", "local modifications detected"
			}
		}
		views = append(views, SkillView{
			Name:        item.Name,
			Source:      item.Source,
			SourceType:  item.SourceType,
			Ref:         item.Ref,
			RenamedFrom: item.RenamedFrom,
			InstallMode: item.InstallMode,
			Agents:      item.AgentIDs,
			Policy:      policy,
			Status:      status,
			Detail:      detail,
			Commit:      item.Commit,
			Modified:    modified,
			HasBackup:   rec.Previous != nil,
		})
	}
	return views, nil
}

// Save the source and path with the baseline. A failed verification must
// not silently rebind an existing baseline to another installation.
func (rec *SkillRecord) describe(item discoveredSkill) {
	rec.Name = item.Name
	rec.Source = item.Source
	rec.SourceType = item.SourceType
	rec.SourceURL = sanitizePortableURL(item.SourceURL)
	rec.Ref = item.Ref
	rec.Commit = item.Commit
	rec.SkillPath = item.SkillPath
	rec.RenamedFrom = item.RenamedFrom
	rec.InstallMode = item.InstallMode
	rec.Agents = item.AgentIDs
}

// captureBaselines discovers currently installed managed Skills and records
// their local tree hashes if no baseline exists yet, so local edits made after
// authorization (e.g. `skills sync --enable`) are protected before the first run.
func (s *Skills) captureBaselines(ctx context.Context, home, cliPath string) error {
	items, _, err := discoverGlobalSkills(ctx, home, cliPath)
	if err != nil {
		return err
	}
	if s.Records == nil {
		s.Records = map[string]SkillRecord{}
	}
	if s.Baseline == nil {
		s.Baseline = map[string]string{}
	}
	for _, item := range items {
		if s.skillPolicy(item) != "managed" {
			continue
		}
		rec := s.Records[item.Name]
		base := s.baselineFor(item.Name)
		if base == "" || rec.Source == "" {
			rec.describe(item)
		}
		if base == "" {
			hash, hashErr := treeHashDir(skillInstallDir(home, item))
			if hashErr != nil {
				return fmt.Errorf("%s: cannot capture local baseline: %w", item.Name, hashErr)
			}
			rec.Baseline = hash
			s.Baseline[item.Name] = hash
		}
		s.Records[item.Name] = rec
	}
	return nil
}

// syncManaged executes incremental, audit-gated, backup-protected sync for
// globally installed Skills. Each source is checked independently so one failing
// source never blocks others.
func (s *Skills) syncManaged(ctx context.Context, d store, home string, o options, persist func() error) ([]SkillView, error) {
	cliPath, err := resolveSkillsCLI(s.CLI)
	if err != nil {
		return nil, err
	}
	if _, err := verifySkillsCLI(ctx, home, cliPath); err != nil {
		return nil, err
	}
	items, lockPath, err := discoverGlobalSkills(ctx, home, cliPath)
	if err != nil {
		return nil, err
	}
	if (o.subcmd == "update" || o.subcmd == "check") && len(o.skillNames) == 1 {
		found := false
		for _, item := range items {
			if matchesAnySkill(item.Name, o.skillNames) {
				if found {
					return nil, unknownSkill(o.skillNames[0])
				}
				found = true
				if policy := s.skillPolicy(item); policy != "managed" {
					return nil, fmt.Errorf("%s is %s; run aprefs skills info %s", item.Name, policy, item.Name)
				}
			}
		}
		if !found {
			return nil, unknownSkill(o.skillNames[0])
		}
	}
	if !o.dry && s.CLI == "" {
		s.CLI = cliPath
	}

	if s.Records == nil {
		s.Records = map[string]SkillRecord{}
	}
	if s.Baseline == nil {
		s.Baseline = map[string]string{}
	}

	type candidate struct {
		item discoveredSkill
		dir  string
		hash string
	}

	var views []SkillView
	var errs []error
	bySource := map[string][]candidate{}
	var sourceOrder []string

	for _, item := range items {
		if !matchesAnySource(item.Source, o.skillSources) || !matchesAnySkill(item.Name, o.skillNames) {
			continue
		}
		policy := s.skillPolicy(item)
		rec := s.Records[item.Name]
		base := s.baselineFor(item.Name)
		if base == "" {
			rec.describe(item)
		}

		if policy != "managed" {
			views = append(views, SkillView{
				Name:        item.Name,
				Source:      item.Source,
				SourceType:  item.SourceType,
				Ref:         item.Ref,
				RenamedFrom: item.RenamedFrom,
				InstallMode: item.InstallMode,
				Agents:      item.AgentIDs,
				Policy:      policy,
				Status:      policy,
				HasBackup:   rec.Previous != nil,
			})
			if !o.dry {
				rec.LastStatus = policy
				s.Records[item.Name] = rec
			}
			continue
		}

		dir := skillInstallDir(home, item)
		hash, hashErr := treeHashDir(dir)
		if hashErr != nil {
			msg := "cannot verify local skill directory: " + hashErr.Error()
			errs = append(errs, fmt.Errorf("%s: %s", item.Name, msg))
			views = append(views, SkillView{
				Name:       item.Name,
				Source:     item.Source,
				SourceType: item.SourceType,
				Agents:     item.AgentIDs,
				Policy:     policy,
				Status:     "failed",
				Detail:     msg,
				HasBackup:  rec.Previous != nil,
			})
			if !o.dry {
				rec.LastStatus = "failed"
				rec.LastError = msg
				s.Records[item.Name] = rec
			}
			continue
		}

		if o.acceptBaseline || base == "" || (base != hash && verifiedInstallation(ctx, home, dir, hash, item, rec)) {
			base = hash
			if !o.dry {
				rec.Baseline = hash
				s.Baseline[item.Name] = hash
			}
		}
		if base != hash {
			const reason = "local files differ from the baseline and could not be verified against the installed revision"
			views = append(views, SkillView{
				Name:        item.Name,
				Source:      item.Source,
				SourceType:  item.SourceType,
				Ref:         item.Ref,
				RenamedFrom: item.RenamedFrom,
				InstallMode: item.InstallMode,
				Agents:      item.AgentIDs,
				Policy:      policy,
				Status:      "modified",
				Detail:      reason + "; update paused",
				Modified:    true,
				HasBackup:   rec.Previous != nil,
			})
			if !o.dry {
				rec.LastStatus = "modified"
				rec.LastError = reason
				s.Records[item.Name] = rec
			}
			continue
		}

		if !o.dry {
			rec.describe(item)
			s.Records[item.Name] = rec
		}
		if _, seen := bySource[item.Source]; !seen {
			sourceOrder = append(sourceOrder, item.Source)
		}
		bySource[item.Source] = append(bySource[item.Source], candidate{item: item, dir: dir, hash: hash})
	}

	updatedCount, upToDateCount, outdatedCount, blockedCount, failedCount := 0, 0, 0, 0, 0
	for _, v := range views {
		switch v.Status {
		case "modified":
			blockedCount++
		case "failed":
			failedCount++
		}
	}

	allowUnaudited := o.allowUnaudited || s.AllowUnaudited
	// Daily commands never inherit exceptions granted to advanced sync.
	if o.subcmd == "check" || o.subcmd == "update" {
		allowUnaudited = false
	}

	for _, src := range sourceOrder {
		group := bySource[src]
		checkOut, checkErr := runSkillsCmd(ctx, home, cliPath, "check", "-g", "--source", src, "--json")
		var exitErr *exec.ExitError
		if checkErr != nil && (!errors.As(checkErr, &exitErr) || exitErr.ExitCode() != 1) {
			msg := "source check failed: " + checkErr.Error()
			errs = append(errs, fmt.Errorf("%s: %s", src, msg))
			for _, c := range group {
				failedCount++
				rec := s.Records[c.item.Name]
				if !o.dry {
					rec.LastStatus = "failed"
					rec.LastError = msg
					s.Records[c.item.Name] = rec
				}
				views = append(views, SkillView{
					Name:       c.item.Name,
					Source:     c.item.Source,
					SourceType: c.item.SourceType,
					Agents:     c.item.AgentIDs,
					Policy:     "managed",
					Status:     "failed",
					Detail:     msg,
					HasBackup:  rec.Previous != nil,
				})
			}
			continue
		}

		var checkRows []struct {
			Name       string `json:"name"`
			Scope      string `json:"scope"`
			Source     string `json:"source"`
			Status     string `json:"status"`
			Hash       string `json:"hash"`
			LatestHash string `json:"latestHash"`
			Error      string `json:"error"`
			Reason     string `json:"reason"`
		}
		if json.Unmarshal([]byte(checkOut), &checkRows) != nil {
			msg := "invalid skills check JSON response"
			errs = append(errs, fmt.Errorf("%s: %s", src, msg))
			for _, c := range group {
				failedCount++
				rec := s.Records[c.item.Name]
				if !o.dry {
					rec.LastStatus = "failed"
					rec.LastError = msg
					s.Records[c.item.Name] = rec
				}
				views = append(views, SkillView{
					Name:       c.item.Name,
					Source:     c.item.Source,
					SourceType: c.item.SourceType,
					Agents:     c.item.AgentIDs,
					Policy:     "managed",
					Status:     "failed",
					Detail:     msg,
					HasBackup:  rec.Previous != nil,
				})
			}
			continue
		}

		statusByName := map[string]struct {
			status, detail string
		}{}
		for _, row := range checkRows {
			if row.Scope != "" && row.Scope != "global" {
				continue
			}
			detail := row.Error
			if detail == "" {
				detail = row.Reason
			}
			statusByName[strings.ToLower(row.Name)] = struct{ status, detail string }{row.Status, detail}
		}

		for _, c := range group {
			rec := s.Records[c.item.Name]
			st, ok := statusByName[strings.ToLower(c.item.Name)]
			if !ok {
				failedCount++
				msg := "skill missing from check report"
				errs = append(errs, fmt.Errorf("%s: %s", c.item.Name, msg))
				if !o.dry {
					rec.LastStatus = "failed"
					rec.LastError = msg
					s.Records[c.item.Name] = rec
				}
				views = append(views, SkillView{
					Name:       c.item.Name,
					Source:     c.item.Source,
					SourceType: c.item.SourceType,
					Agents:     c.item.AgentIDs,
					Policy:     "managed",
					Status:     "failed",
					Detail:     msg,
					HasBackup:  rec.Previous != nil,
				})
				continue
			}

			switch st.status {
			case "up_to_date":
				upToDateCount++
				if !o.dry {
					rec.LastStatus = "up_to_date"
					rec.LastError = ""
					s.Records[c.item.Name] = rec
				}
				views = append(views, SkillView{
					Name:        c.item.Name,
					Source:      c.item.Source,
					SourceType:  c.item.SourceType,
					Ref:         c.item.Ref,
					RenamedFrom: c.item.RenamedFrom,
					InstallMode: c.item.InstallMode,
					Agents:      c.item.AgentIDs,
					Policy:      "managed",
					Status:      "up_to_date",
					HasBackup:   rec.Previous != nil,
				})
				continue

			case "skipped":
				if !o.dry {
					rec.LastStatus = "skipped"
					rec.LastError = st.detail
					s.Records[c.item.Name] = rec
				}
				views = append(views, SkillView{
					Name:       c.item.Name,
					Source:     c.item.Source,
					SourceType: c.item.SourceType,
					Agents:     c.item.AgentIDs,
					Policy:     "managed",
					Status:     "skipped",
					Detail:     st.detail,
					HasBackup:  rec.Previous != nil,
				})
				continue

			case "outdated", "changed", "update_available":
				// Proceed to security audit gate below.
			default:
				failedCount++
				msg := st.detail
				if msg == "" {
					msg = "check returned status " + st.status
				}
				errs = append(errs, fmt.Errorf("%s: %s", c.item.Name, msg))
				if !o.dry {
					rec.LastStatus = "failed"
					rec.LastError = msg
					s.Records[c.item.Name] = rec
				}
				views = append(views, SkillView{
					Name:       c.item.Name,
					Source:     c.item.Source,
					SourceType: c.item.SourceType,
					Agents:     c.item.AgentIDs,
					Policy:     "managed",
					Status:     "failed",
					Detail:     msg,
					HasBackup:  rec.Previous != nil,
				})
				continue
			}

			// Upstream update detected: run content security audit gate BEFORE updating.
			slug := c.item.Name
			if c.item.RenamedFrom != "" {
				slug = c.item.RenamedFrom
			}
			audit := auditSkill(ctx, c.item.SourceType, c.item.Source, slug)
			if audit.Status == AuditFlagged {
				blockedCount++
				if !o.dry {
					rec.LastStatus = "audit_blocked"
					rec.LastError = audit.Reason
					s.Records[c.item.Name] = rec
				}
				views = append(views, SkillView{
					Name:       c.item.Name,
					Source:     c.item.Source,
					SourceType: c.item.SourceType,
					Agents:     c.item.AgentIDs,
					Policy:     "managed",
					Status:     "audit_blocked",
					Detail:     audit.Reason,
					HasBackup:  rec.Previous != nil,
					Audit:      &audit,
				})
				continue
			}
			if (audit.Status == AuditUnverified || audit.Status == AuditUnavailable) && !allowUnaudited {
				blockedCount++
				detail := audit.Reason + " (update paused; review the audit before updating)"
				if !o.dry {
					rec.LastStatus = "audit_unverified"
					rec.LastError = detail
					s.Records[c.item.Name] = rec
				}
				views = append(views, SkillView{
					Name:       c.item.Name,
					Source:     c.item.Source,
					SourceType: c.item.SourceType,
					Agents:     c.item.AgentIDs,
					Policy:     "managed",
					Status:     "audit_unverified",
					Detail:     detail,
					HasBackup:  rec.Previous != nil,
					Audit:      &audit,
				})
				continue
			}

			if o.dry {
				outdatedCount++
				detail := "verified safe; ready to update"
				if audit.Status == AuditWarn {
					detail = audit.Reason
				}
				views = append(views, SkillView{
					Name:       c.item.Name,
					Source:     c.item.Source,
					SourceType: c.item.SourceType,
					Agents:     c.item.AgentIDs,
					Policy:     "managed",
					Status:     "update_available",
					Detail:     detail,
					HasBackup:  rec.Previous != nil,
					Audit:      &audit,
				})
				continue
			}

			// Discovery, installation verification and audits can take time.
			// Never replace files edited while those requests were in flight.
			if current, err := treeHashDir(c.dir); err != nil || current != c.hash {
				blockedCount++
				rec.LastStatus = "modified"
				rec.LastError = "local files changed or became unreadable during verification"
				s.Records[c.item.Name] = rec
				views = append(views, SkillView{
					Name: c.item.Name, Source: c.item.Source, SourceType: c.item.SourceType,
					Agents: c.item.AgentIDs, Policy: "managed", Status: rec.LastStatus,
					Detail: rec.LastError, Modified: true, HasBackup: rec.Previous != nil, Audit: &audit,
				})
				continue
			}

			// Back up current skill directory & lock entry before delegating to `skills update`.
			backup, backupErr := backupSkill(d, c.item.Name, c.dir, c.hash, c.item.FolderHash, c.item.Commit, lockPath)
			if backupErr != nil {
				failedCount++
				msg := "pre-update backup failed: " + backupErr.Error()
				errs = append(errs, fmt.Errorf("%s: %s", c.item.Name, msg))
				rec.LastStatus = "failed"
				rec.LastError = msg
				s.Records[c.item.Name] = rec
				views = append(views, SkillView{
					Name:       c.item.Name,
					Source:     c.item.Source,
					SourceType: c.item.SourceType,
					Agents:     c.item.AgentIDs,
					Policy:     "managed",
					Status:     "failed",
					Detail:     msg,
					HasBackup:  rec.Previous != nil,
					Audit:      &audit,
				})
				continue
			}

			// Persist pre-update recovery metadata BEFORE invoking external `skills update`
			// so an interrupted process or failed recovery still has a rollback snapshot.
			priorBackup := rec.Previous
			rec.Previous = backup
			rec.LastStatus = "updating"
			rec.LastError = "update interrupted; inspect or run aprefs skills rollback " + c.item.Name
			s.Records[c.item.Name] = rec
			if persist != nil {
				if saveErr := persist(); saveErr != nil {
					rec.Previous = priorBackup
					rec.LastStatus = "failed"
					rec.LastError = "persist pre-update recovery state failed: " + saveErr.Error()
					s.Records[c.item.Name] = rec
					failedCount++
					errs = append(errs, fmt.Errorf("%s: %s", c.item.Name, rec.LastError))
					views = append(views, SkillView{
						Name:       c.item.Name,
						Source:     c.item.Source,
						SourceType: c.item.SourceType,
						Agents:     c.item.AgentIDs,
						Policy:     "managed",
						Status:     "failed",
						Detail:     rec.LastError,
						HasBackup:  rec.Previous != nil,
						Audit:      &audit,
					})
					continue
				}
			}

			// Delegate the actual update to official `skills update -g <name> -y --json --no-telemetry`
			// ONLY after our fail-closed security audit passed and backup/recovery state persisted.
			// Never pass --discover or --prune.
			updOut, updErr := runSkillsCmd(ctx, home, cliPath, "update", "-g", c.item.Name, "-y", "--json", "--no-telemetry")
			updateFailed := updErr != nil
			failDetail := ""
			if !updateFailed && updOut != "" {
				var updRows []struct {
					Name   string `json:"name"`
					Status string `json:"status"`
					Error  string `json:"error"`
				}
				if json.Unmarshal([]byte(updOut), &updRows) == nil {
					for _, row := range updRows {
						if strings.EqualFold(row.Name, c.item.Name) && row.Status == "failed" {
							updateFailed = true
							failDetail = row.Error
						}
					}
				}
			}
			var newHash string
			if !updateFailed {
				var nhErr error
				newHash, nhErr = treeHashDir(c.dir)
				if nhErr != nil {
					updateFailed = true
					failDetail = "post-update verification failed: " + nhErr.Error()
				}
			}

			if updateFailed {
				if failDetail == "" {
					if updOut != "" {
						failDetail = updOut
					} else if updErr != nil {
						failDetail = updErr.Error()
					} else {
						failDetail = "skills update failed"
					}
				}
				if recErr := restoreSkillBackup(d, c.item.Name, backup, lockPath); recErr != nil {
					// Retain the new backup snapshot in rec.Previous so the user can retry rollback.
					failDetail += "; automatic recovery failed: " + recErr.Error()
				} else {
					rec.Previous = priorBackup
					failDetail += " (restored pre-update backup)"
				}
				failedCount++
				errs = append(errs, fmt.Errorf("%s: %s", c.item.Name, failDetail))
				rec.LastStatus = "failed"
				rec.LastError = failDetail
				s.Records[c.item.Name] = rec
				if persist != nil {
					_ = persist()
				}
				views = append(views, SkillView{
					Name:       c.item.Name,
					Source:     c.item.Source,
					SourceType: c.item.SourceType,
					Agents:     c.item.AgentIDs,
					Policy:     "managed",
					Status:     "failed",
					Detail:     failDetail,
					HasBackup:  rec.Previous != nil,
					Audit:      &audit,
				})
				continue
			}

			// Update succeeded!
			updatedCount++
			rec.Baseline = newHash
			rec.Previous = backup
			rec.LastStatus = "updated"
			rec.LastError = ""
			rec.LastSync = now()
			s.Baseline[c.item.Name] = newHash
			s.Records[c.item.Name] = rec
			if persist != nil {
				_ = persist()
			}
			updateDetail := ""
			if audit.Status == AuditWarn {
				updateDetail = audit.Reason
			}
			views = append(views, SkillView{
				Name:        c.item.Name,
				Source:      c.item.Source,
				SourceType:  c.item.SourceType,
				Ref:         c.item.Ref,
				RenamedFrom: c.item.RenamedFrom,
				InstallMode: c.item.InstallMode,
				Agents:      c.item.AgentIDs,
				Policy:      "managed",
				Status:      "updated",
				Detail:      updateDetail,
				HasBackup:   true,
				Audit:       &audit,
			})
		}
	}

	if !o.dry {
		s.LastCheck = now()
		if updatedCount > 0 || (failedCount == 0 && blockedCount == 0) {
			s.LastSync = now()
		}
		if err := errors.Join(errs...); err != nil {
			s.LastError = err.Error()
		} else {
			s.LastError = ""
		}
		s.Summary = fmt.Sprintf("auto-sync: %d updated, %d up to date, %d paused/blocked, %d failed",
			updatedCount, upToDateCount, blockedCount, failedCount)
	} else {
		s.Summary = fmt.Sprintf("dry-run: %d update(s) ready, %d up to date, %d paused/blocked, %d failed",
			outdatedCount, upToDateCount, blockedCount, failedCount)
	}
	return views, errors.Join(errs...)
}

func (s *Skills) rollback(d store, home string, names []string, dryRun bool) ([]SkillView, error) {
	lockPath := globalSkillLockPath(home)
	var targets []string
	if len(names) > 0 {
		targets = names
	} else {
		for name, rec := range s.Records {
			if rec.Previous != nil {
				targets = append(targets, name)
			}
		}
		slices.Sort(targets)
	}
	if len(targets) == 0 {
		return nil, errors.New("no skill rollback snapshots available")
	}

	var views []SkillView
	var errs []error
	for _, name := range targets {
		rec, ok := s.Records[name]
		if !ok || rec.Previous == nil {
			msg := "no rollback snapshot available"
			errs = append(errs, fmt.Errorf("%s: %s", name, msg))
			views = append(views, SkillView{Name: name, Status: "failed", Detail: msg})
			continue
		}
		if dryRun {
			views = append(views, SkillView{
				Name:      name,
				Source:    rec.Source,
				Agents:    rec.Agents,
				Policy:    "managed",
				Status:    "rollback_ready",
				Detail:    "would restore snapshot " + rec.Previous.ID,
				HasBackup: true,
			})
			continue
		}
		if err := restoreSkillBackup(d, name, rec.Previous, lockPath); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
			views = append(views, SkillView{Name: name, Source: rec.Source, Status: "failed", Detail: err.Error(), HasBackup: true})
			continue
		}
		restoredHash := rec.Previous.Hash
		if h, err := treeHashDir(rec.Previous.TargetPath); err == nil {
			restoredHash = h
		}
		rec.Baseline = restoredHash
		rec.Previous = nil
		rec.LastStatus = "rolled_back"
		rec.LastError = ""
		if s.Baseline == nil {
			s.Baseline = map[string]string{}
		}
		s.Baseline[name] = restoredHash
		s.Records[name] = rec
		views = append(views, SkillView{
			Name:      name,
			Source:    rec.Source,
			Agents:    rec.Agents,
			Policy:    "managed",
			Status:    "rolled_back",
			Detail:    "restored previous snapshot",
			HasBackup: false,
		})
	}
	return views, errors.Join(errs...)
}

// check preserves the original read-only check mode for `aprefs apply --with-skills`
// and `aprefs sync --skills-only` when Skills auto-sync has not been explicitly authorized.
func (s *Skills) check(ctx context.Context, home string, source Source, accept bool) error {
	if !source.Remote {
		return errors.New("Skills needs a GitHub source")
	}
	if s.CLI == "" {
		return errors.New("install skills@" + supportedSkillsVersion + " globally and reapply --with-skills")
	}
	if _, err := verifySkillsCLI(ctx, home, s.CLI); err != nil {
		return err
	}
	out, err := runSkillsCmd(ctx, home, s.CLI, "check", "-g", "--source", source.Name, "--json")
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
		return errors.New("Skills check failed; run skills check manually")
	}
	var rows []struct {
		Name, Scope, Source, Status string
		Modified                    bool
	}
	if json.Unmarshal([]byte(out), &rows) != nil || rows == nil || err != nil && len(rows) == 0 {
		return errors.New("invalid Skills report")
	}
	baseline := maps.Clone(s.Baseline)
	if baseline == nil {
		baseline = map[string]string{}
	}
	seen := map[string]bool{}
	updates, modified := 0, 0
	for _, r := range rows {
		if r.Scope != "global" || !strings.EqualFold(r.Source, source.Name) {
			return errors.New("unexpected Skills source or scope")
		}
		switch r.Status {
		case "up_to_date":
		case "modified":
			r.Modified = true
		case "outdated", "changed", "update_available":
			updates++
		default:
			return errors.New("Skills check incomplete; inspect skills check -g")
		}
		hash, e := treeHash(home, r.Name)
		if e != nil {
			return errors.New("cannot verify local Skill; check ~/.agents/skills")
		}
		if seen[r.Name] {
			return errors.New("duplicate Skill in report")
		}
		seen[r.Name] = true
		if accept || baseline[r.Name] == "" {
			baseline[r.Name] = hash
		}
		if r.Modified || baseline[r.Name] != hash {
			modified++
		}
	}
	if err != nil && updates == 0 && modified == 0 {
		return errors.New("Skills check returned an unexplained failure")
	}
	s.Baseline = baseline
	s.LastCheck = now()
	s.Summary = fmt.Sprintf("%s: %d checked, %d upstream changes, %d local changes", checkOnly, len(rows), updates, modified)
	return nil
}
