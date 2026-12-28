package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const maxSkillBackupsPerSkill = 3

// SkillBackup records a pre-update snapshot of a globally installed skill.
type SkillBackup struct {
	ID         string          `json:"id"`
	CreatedAt  string          `json:"createdAt"`
	Hash       string          `json:"hash"`
	FolderHash string          `json:"folderHash,omitempty"`
	Commit     string          `json:"commit,omitempty"`
	TargetPath string          `json:"targetPath"`
	BackupRel  string          `json:"backupRel"`
	LockEntry  json.RawMessage `json:"lockEntry,omitempty"`
}

func skillBackupDir(d store, skillFolder string) string {
	return d.path("skill-backups", skillFolder)
}

func sanitizeSkillFolder(name string) string {
	lower := strings.ToLower(strings.TrimSpace(name))
	var b strings.Builder
	lastDash := false
	for _, r := range lower {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '_' {
			b.WriteRune(r)
			lastDash = false
		} else {
			if !lastDash && b.Len() > 0 {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	out := strings.Trim(b.String(), ".-")
	if out == "" {
		return "skill"
	}
	return out
}

func copySkillDir(src, dst string) error {
	if err := safePath(src); err != nil {
		return err
	}
	if err := safePath(dst); err != nil {
		return err
	}
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("skill path is not a directory: %s", src)
	}
	if err := os.MkdirAll(dst, 0700); err != nil {
		return err
	}
	var total int64
	return filepath.WalkDir(src, func(p string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		target := filepath.Join(dst, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0700)
		}
		if !entry.Type().IsRegular() {
			return errors.New("unsupported non-regular file in skill directory")
		}
		fi, err := entry.Info()
		if err != nil {
			return err
		}
		if fi.Size() > 16<<20 {
			return errors.New("skill file exceeds 16 MiB limit")
		}
		total += fi.Size()
		if total > 64<<20 {
			return errors.New("skill directory exceeds 64 MiB limit")
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return atomic(target, data, fi.Mode().Perm())
	})
}

func readRawSkillLockEntry(lockPath, skillName string) json.RawMessage {
	if lockPath == "" {
		return nil
	}
	b, err := os.ReadFile(lockPath)
	if err != nil {
		return nil
	}
	var doc struct {
		Skills map[string]json.RawMessage `json:"skills"`
	}
	if json.Unmarshal(b, &doc) != nil || doc.Skills == nil {
		return nil
	}
	if raw, ok := doc.Skills[skillName]; ok {
		return raw
	}
	return nil
}

// restoreRawSkillLockEntry restores a single skill's pre-update lock entry during
// failed-update recovery or explicit user rollback so `skills check/update` stays consistent.
func restoreRawSkillLockEntry(lockPath, skillName string, raw json.RawMessage) error {
	if lockPath == "" || len(raw) == 0 {
		return nil
	}
	if !exists(lockPath) {
		return fmt.Errorf("global skill lockfile missing: %s", lockPath)
	}
	b, err := os.ReadFile(lockPath)
	if err != nil {
		return err
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(b, &top); err != nil {
		return err
	}
	var skillsMap map[string]json.RawMessage
	if rawSkills, ok := top["skills"]; ok {
		if err := json.Unmarshal(rawSkills, &skillsMap); err != nil {
			return err
		}
	}
	if skillsMap == nil {
		skillsMap = map[string]json.RawMessage{}
	}
	skillsMap[skillName] = raw
	encodedSkills, err := json.Marshal(skillsMap)
	if err != nil {
		return err
	}
	top["skills"] = encodedSkills
	out, err := json.MarshalIndent(top, "", "  ")
	if err != nil {
		return err
	}
	return atomic(lockPath, append(out, '\n'), 0600)
}

func backupSkill(d store, skillName, targetPath, hash, folderHash, commit, lockPath string) (*SkillBackup, error) {
	if targetPath == "" || !exists(targetPath) {
		return nil, fmt.Errorf("skill directory not found: %s", targetPath)
	}
	folder := sanitizeSkillFolder(skillName)
	id := fmt.Sprintf("%s-%s", time.Now().UTC().Format("20060102T150405.000000000Z"), hash[:min(12, len(hash))])
	rel := filepath.ToSlash(filepath.Join("skill-backups", folder, id))
	dst := d.path("skill-backups", folder, id)
	tmp := dst + ".tmp"
	_ = os.RemoveAll(tmp)
	if err := copySkillDir(targetPath, tmp); err != nil {
		_ = os.RemoveAll(tmp)
		return nil, err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.RemoveAll(tmp)
		return nil, err
	}
	pruneSkillBackups(skillBackupDir(d, folder), maxSkillBackupsPerSkill)
	return &SkillBackup{
		ID:         id,
		CreatedAt:  now(),
		Hash:       hash,
		FolderHash: folderHash,
		Commit:     commit,
		TargetPath: targetPath,
		BackupRel:  rel,
		LockEntry:  readRawSkillLockEntry(lockPath, skillName),
	}, nil
}

func pruneSkillBackups(dir string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) <= keep {
		return
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasSuffix(e.Name(), ".tmp") {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)
	for i := 0; i < len(names)-keep; i++ {
		_ = os.RemoveAll(filepath.Join(dir, names[i]))
	}
}

func restoreSkillBackup(d store, skillName string, b *SkillBackup, lockPath string) error {
	if b == nil || b.BackupRel == "" || b.TargetPath == "" {
		return errors.New("no backup snapshot available")
	}
	backupDir := d.path(filepath.FromSlash(b.BackupRel))
	if !exists(backupDir) {
		return fmt.Errorf("backup snapshot missing: %s", b.ID)
	}
	if err := safePath(b.TargetPath); err != nil {
		return err
	}
	parent := filepath.Dir(b.TargetPath)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	stage := filepath.Join(parent, ".aprefs-restore-"+sanitizeSkillFolder(skillName)+"-"+fmt.Sprintf("%d", time.Now().UnixNano()))
	if err := copySkillDir(backupDir, stage); err != nil {
		_ = os.RemoveAll(stage)
		return err
	}
	oldTmp := ""
	if exists(b.TargetPath) {
		oldTmp = b.TargetPath + ".aprefs-old-" + fmt.Sprintf("%d", time.Now().UnixNano())
		if err := os.Rename(b.TargetPath, oldTmp); err != nil {
			_ = os.RemoveAll(stage)
			return err
		}
	}
	if err := os.Rename(stage, b.TargetPath); err != nil {
		_ = os.RemoveAll(stage)
		if oldTmp != "" {
			_ = os.Rename(oldTmp, b.TargetPath)
		}
		return err
	}
	if oldTmp != "" {
		_ = os.RemoveAll(oldTmp)
	}
	if len(b.LockEntry) > 0 && lockPath != "" {
		if err := restoreRawSkillLockEntry(lockPath, skillName, b.LockEntry); err != nil {
			return fmt.Errorf("files restored, but lockfile recovery failed: %w", err)
		}
	}
	return nil
}
