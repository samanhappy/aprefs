package app

import (
	"context"
	"crypto/sha1"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

// A lock entry describes an installation, not proof of its contents. Verify the
// pinned directory against GitHub without downloading or executing upstream files.
func verifiedInstallation(ctx context.Context, home, dir, hash string, item discoveredSkill, prior SkillRecord) bool {
	if item.SourceType != "github" || !repoName.MatchString(item.Source) ||
		!commit.MatchString(item.Commit) || !commit.MatchString(item.FolderHash) ||
		!fs.ValidPath(item.SkillPath) || path.Base(item.SkillPath) != "SKILL.md" || strings.Contains(item.SkillPath, "\\") ||
		prior.SourceType != item.SourceType || !strings.EqualFold(prior.Source, item.Source) || prior.SkillPath != item.SkillPath || prior.LastStatus == "updating" {
		return false
	}
	lock, _ := readGlobalSkillLock(home)
	entry, ok := lock.Skills[item.Name]
	if !ok || !strings.EqualFold(entry.Source, item.Source) || entry.SourceType != item.SourceType ||
		entry.SkillPath != item.SkillPath || entry.SkillFolderHash != item.FolderHash || entry.Commit != item.Commit {
		return false
	}

	var tree struct {
		SHA       string
		Truncated *bool
		Tree      []struct{ Path, Mode, Type, SHA string }
	}
	url := skillsGitHubAPIBase + "/repos/" + item.Source + "/git/trees/" + item.Commit + "?recursive=1"
	if _, err := fetchJSON(ctx, url, token(ctx), &tree); err != nil || tree.Truncated == nil || *tree.Truncated {
		return false
	}
	folder := path.Dir(item.SkillPath)
	prefix := strings.TrimSuffix(item.SkillPath, "SKILL.md")
	matched := folder == "." && tree.SHA == item.FolderHash
	blobs := map[string]string{}
	for _, e := range tree.Tree {
		if e.Path == folder {
			matched = e.Type == "tree" && e.SHA == item.FolderHash
			continue
		}
		rel, inside := strings.CutPrefix(e.Path, prefix)
		if !inside || e.Type == "tree" {
			continue
		}
		if e.Type != "blob" || (e.Mode != "100644" && e.Mode != "100755") || !commit.MatchString(e.SHA) || blobs[rel] != "" {
			return false
		}
		blobs[rel] = e.SHA
	}
	if !matched || blobs["SKILL.md"] == "" {
		return false
	}
	// Compare the exact set of files, and recheck the SHA-256 baseline after I/O.
	current, err := hashSkillFiles(dir, func(name string, b []byte) error {
		// GitHub identifies Git blobs by SHA-1 of the Git object header and content.
		h := sha1.New()
		fmt.Fprintf(h, "blob %d\x00", len(b))
		h.Write(b)
		if blobs[name] != fmt.Sprintf("%x", h.Sum(nil)) {
			return fmt.Errorf("unexpected skill file %q", name)
		}
		delete(blobs, name)
		return nil
	})
	return err == nil && current == hash && len(blobs) == 0
}
