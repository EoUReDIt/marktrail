package gitport

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"marktrail/internal/paths"
	"marktrail/internal/types"
)

// Projects without git have nothing to diff against, so each change keeps a
// snapshot of the workspace taken when it started, in .changes/baselines/.

// baselineMaxFiles caps how many files a snapshot covers.
var baselineMaxFiles = 20000

type fileSnap struct {
	SHA256 string `json:"sha256"`
	Lines  int    `json:"lines"`
}

type baseline struct {
	Files     map[string]fileSnap `json:"files"`
	Truncated bool                `json:"truncated,omitempty"`
}

func baselinePath(root, id string) string {
	return filepath.Join(root, ".changes", "baselines", filepath.Base(id)+".json")
}

// WriteBaseline snapshots the workspace for a change. It does nothing in a git
// repository, where git itself is the baseline.
func WriteBaseline(root, id string) error {
	if IsGitRepository(root) {
		return nil
	}
	files := ListWorkspaceFiles(root, baselineMaxFiles+1)
	b := baseline{Files: map[string]fileSnap{}}
	if len(files) > baselineMaxFiles {
		files = files[:baselineMaxFiles]
		b.Truncated = true
	}
	for _, rel := range files {
		full, err := paths.ResolveInsideDir(root, rel)
		if err != nil {
			continue
		}
		b.Files[rel] = fileSnap{SHA256: hashFile(full), Lines: countLines(full)}
	}
	data, err := json.Marshal(b)
	if err != nil {
		return err
	}
	target := baselinePath(root, id)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	return os.WriteFile(target, data, 0o644)
}

// CollectChangeDiff is CollectWorkspaceDiff for one change: without git it
// compares the workspace with the change's baseline. Entries that have no
// baseline (started by an older build) keep the previous behaviour.
func CollectChangeDiff(root, id, baseSHA string, previousFiles []types.FileTouch) DiffResult {
	if !IsGitRepository(root) {
		if data, err := os.ReadFile(baselinePath(root, id)); err == nil {
			var b baseline
			if json.Unmarshal(data, &b) == nil && b.Files != nil {
				return diffBaseline(root, b)
			}
		}
	}
	return CollectWorkspaceDiff(root, baseSHA, previousFiles)
}

func diffBaseline(root string, b baseline) DiffResult {
	current := ListWorkspaceFiles(root, baselineMaxFiles)
	touched := []types.FileTouch{}
	for _, rel := range current {
		full, err := paths.ResolveInsideDir(root, rel)
		if err != nil {
			continue
		}
		before, existed := b.Files[rel]
		// In a truncated snapshot an unknown path may just have been past the cap.
		if !existed && b.Truncated {
			continue
		}
		hash := hashFile(full)
		if !existed {
			touched = append(touched, types.FileTouch{Path: rel, Status: "added", Insertions: countLines(full), SHA256: hash})
		} else if before.SHA256 != "" && hash != "" && before.SHA256 != hash {
			delta := countLines(full) - before.Lines
			ft := types.FileTouch{Path: rel, Status: "modified", Insertions: 1, SHA256: hash}
			if delta > 0 {
				ft.Insertions = delta
			} else if delta < 0 {
				ft.Deletions = -delta
			}
			touched = append(touched, ft)
		}
	}
	for rel, before := range b.Files {
		full, err := paths.ResolveInsideDir(root, rel)
		if err != nil {
			continue
		}
		if _, err := os.Stat(full); os.IsNotExist(err) {
			touched = append(touched, types.FileTouch{Path: rel, Status: "deleted", Deletions: before.Lines})
		}
	}
	sort.Slice(touched, func(i, j int) bool { return touched[i].Path < touched[j].Path })
	sum := sha256.Sum256([]byte(strings.Join(current, "|")))
	return DiffResult{HeadSHA: "snap-" + fmt.Sprintf("%x", sum)[:8], Branch: "workspace", Files: touched}
}
