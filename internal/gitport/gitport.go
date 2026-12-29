// Package gitport mirrors server/ledger/git.ts: git status, workspace diff,
// branch/worktree binding and the MARKLINE_HOOK git hooks.
package gitport

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"marktrail/internal/diaglog"
	"marktrail/internal/paths"
	"marktrail/internal/types"
)

var ignoredDirs = map[string]bool{
	".git": true, "node_modules": true, "dist": true,
	".changes": true, ".next": true, ".cache": true,
}

type gitResult struct {
	ok     bool
	stdout string
	stderr string
}

func runGit(root string, args ...string) gitResult {
	start := time.Now()
	cmd := exec.Command("git", args...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	diaglog.Log(root, diaglog.Event{Kind: "process_start", Flow: "system", Source: "gitport.runGit", Action: "git " + strings.Join(args, " "), Trigger: "gitport", Root: root, Command: append([]string{"git"}, args...), Cwd: root, Status: "running"})
	out, err := cmd.Output()
	res := gitResult{stdout: strings.TrimRight(string(out), "\r\n")}
	exit := 0
	if err != nil {
		res.ok = false
		exit = -1
		if ee, ok := err.(*exec.ExitError); ok {
			res.stderr = strings.TrimRight(string(ee.Stderr), "\r\n")
			exit = ee.ExitCode()
		} else {
			res.stderr = err.Error()
		}
		diaglog.Log(root, diaglog.Event{Kind: "process_end", Flow: "system", Source: "gitport.runGit", Action: "git " + strings.Join(args, " "), Trigger: "gitport", Root: root, Command: append([]string{"git"}, args...), Cwd: root, Status: "error", ExitCode: diaglog.IntPtr(exit), DurationMS: time.Since(start).Milliseconds(), Error: res.stderr})
		return res
	}
	res.ok = true
	diaglog.Log(root, diaglog.Event{Kind: "process_end", Flow: "system", Source: "gitport.runGit", Action: "git " + strings.Join(args, " "), Trigger: "gitport", Root: root, Command: append([]string{"git"}, args...), Cwd: root, Status: "ok", ExitCode: diaglog.IntPtr(0), DurationMS: time.Since(start).Milliseconds()})
	return res
}

// IsGitRepository mirrors isGitRepository.
func IsGitRepository(root string) bool {
	res := runGit(root, "rev-parse", "--is-inside-work-tree")
	return res.ok && strings.TrimSpace(res.stdout) == "true"
}

// InitGitRepository mirrors initGitRepository.
func InitGitRepository(root string) (bool, string) {
	if IsGitRepository(root) {
		return true, "Git repository already initialized."
	}
	res := runGit(root, "init")
	if !res.ok {
		msg := res.stderr
		if msg == "" {
			msg = "Failed to initialize git repository."
		}
		return false, msg
	}
	return true, "Initialized Git repository in workspace."
}

// GetGitStatusInfo mirrors getGitStatusInfo.
func GetGitStatusInfo(root string) types.GitStatusInfo {
	var info types.GitStatusInfo
	info.Branch = "no-git"
	info.HeadSHA = "workspace"
	if !IsGitRepository(root) {
		return info
	}

	branchRes := runGit(root, "rev-parse", "--abbrev-ref", "HEAD")
	shaRes := runGit(root, "rev-parse", "--short=10", "HEAD")
	statusRes := runGit(root, "status", "--porcelain")
	wtRes := runGit(root, "worktree", "list", "--porcelain")

	info.IsGitRepo = true
	if branchRes.ok && branchRes.stdout != "" {
		info.Branch = strings.TrimSpace(branchRes.stdout)
	} else {
		info.Branch = "main"
	}
	if shaRes.ok && shaRes.stdout != "" {
		info.HeadSHA = strings.TrimSpace(shaRes.stdout)
	} else {
		info.HeadSHA = "unborn"
	}

	if statusRes.ok && statusRes.stdout != "" {
		for _, line := range strings.Split(statusRes.stdout, "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			if !strings.HasPrefix(line[3:], ".changes/") {
				info.DirtyFilesCount++
			}
		}
	}

	if wtRes.ok && wtRes.stdout != "" {
		for _, block := range strings.Split(wtRes.stdout, "\n\n") {
			var wt types.WorktreeInfo
			for _, ln := range strings.Split(block, "\n") {
				switch {
				case strings.HasPrefix(ln, "worktree "):
					wt.Path = strings.TrimSpace(ln[9:])
				case strings.HasPrefix(ln, "branch "):
					wt.Branch = strings.TrimPrefix(strings.TrimSpace(ln[7:]), "refs/heads/")
				case strings.HasPrefix(ln, "HEAD "):
					wt.Head = strings.TrimSpace(ln[5:])
					if len(wt.Head) > 10 {
						wt.Head = wt.Head[:10]
					}
				}
			}
			if wt.Path != "" {
				if wt.Branch == "" {
					wt.Branch = "detached"
				}
				if wt.Head == "" {
					wt.Head = "unborn"
				}
				info.Worktrees = append(info.Worktrees, wt)
			}
		}
	}

	info.HooksInstalled.PostCommit = hasMarklineMarker(filepath.Join(root, ".git", "hooks", "post-commit"))
	info.HooksInstalled.PrepareCommitMsg = hasMarklineMarker(filepath.Join(root, ".git", "hooks", "prepare-commit-msg"))
	return info
}

func hasMarklineMarker(filePath string) bool {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return false
	}
	return strings.Contains(string(data), "MARKLINE_HOOK")
}

// ListWorkspaceFiles mirrors listWorkspaceFiles. v4.4: skips files ignored
// by the workspace's .gitignore rules (root file, per-directory files and
// .git/info/exclude) in addition to the hardcoded directory list, so the
// repo listing and the codebase map match what git would track.
func ListWorkspaceFiles(root string, maxFiles int) []string {
	var results []string
	var walk func(dir string)
	walk = func(dir string) {
		if len(results) >= maxFiles {
			return
		}
		ents, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		sort.Slice(ents, func(i, j int) bool { return ents[i].Name() < ents[j].Name() })
		for _, ent := range ents {
			if len(results) >= maxFiles {
				return
			}
			if ignoredDirs[ent.Name()] {
				continue
			}
			full := filepath.Join(dir, ent.Name())
			rel, err := filepath.Rel(root, full)
			if err != nil {
				continue
			}
			relSlash := filepath.ToSlash(rel)
			if ent.IsDir() {
				if IsIgnored(root, relSlash+"/") {
					continue
				}
				walk(full)
			} else {
				if IsIgnored(root, relSlash) {
					continue
				}
				results = append(results, relSlash)
			}
		}
	}
	walk(root)
	return results
}

func hashFile(filePath string) string {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return fmt.Sprintf("%x", sum)[:12]
}

func countLines(filePath string) int {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return 0
	}
	content := string(data)
	if content == "" {
		return 0
	}
	return strings.Count(content, "\n") + 1
}

type DiffResult struct {
	HeadSHA string
	Branch  string
	Files   []types.FileTouch
}

// CollectWorkspaceDiff mirrors collectWorkspaceDiff.
func CollectWorkspaceDiff(root, baseSHA string, previousFiles []types.FileTouch) DiffResult {
	if IsGitRepository(root) {
		info := GetGitStatusInfo(root)
		filesMap := map[string]types.FileTouch{}
		var order []string

		add := func(ft types.FileTouch) {
			if _, exists := filesMap[ft.Path]; !exists {
				order = append(order, ft.Path)
			}
			filesMap[ft.Path] = ft
		}

		hasHead := info.HeadSHA != "unborn"
		if hasHead {
			targetRef := "HEAD"
			if baseSHA != "" && baseSHA != "workspace" && baseSHA != "unborn" && baseSHA != info.HeadSHA {
				targetRef = baseSHA + "...HEAD"
			}
			numstat := runGit(root, "diff", "--numstat", targetRef)
			if numstat.ok && numstat.stdout != "" {
				for _, line := range strings.Split(numstat.stdout, "\n") {
					if strings.TrimSpace(line) == "" {
						continue
					}
					parts := strings.Split(line, "\t")
					if len(parts) < 3 {
						continue
					}
					insRaw, delRaw := parts[0], parts[1]
					filePath := unquoteGitPath(strings.TrimSpace(strings.Join(parts[2:], "\t")))
					if filePath == "" || strings.HasPrefix(filePath, ".changes/") {
						continue
					}
					insertions := 0
					if insRaw != "-" {
						fmt.Sscanf(insRaw, "%d", &insertions)
					}
					deletions := 0
					if delRaw != "-" {
						fmt.Sscanf(delRaw, "%d", &deletions)
					}
					full, _ := paths.ResolveInsideDir(root, filePath)
					add(types.FileTouch{
						Path: filePath, Status: "modified",
						Insertions: insertions, Deletions: deletions,
						SHA256: hashFile(full),
					})
				}
			}
		}

		porcelain := runGit(root, "status", "--porcelain")
		if porcelain.ok && porcelain.stdout != "" {
			for _, line := range strings.Split(porcelain.stdout, "\n") {
				if strings.TrimSpace(line) == "" || len(line) < 4 {
					continue
				}
				code := line[:2]
				filePath := unquoteGitPath(strings.TrimSpace(line[3:]))
				if filePath == "" || strings.HasPrefix(filePath, ".changes/") {
					continue
				}
				if _, exists := filesMap[filePath]; !exists {
					isUntracked := code == "??" || strings.Contains(code, "A")
					isDeleted := strings.Contains(code, "D")
					full, _ := paths.ResolveInsideDir(root, filePath)
					status := "modified"
					if isDeleted {
						status = "deleted"
					} else if isUntracked {
						status = "added"
					}
					ins := 0
					if isUntracked {
						ins = countLines(full)
					}
					sha := ""
					if !isDeleted {
						sha = hashFile(full)
					}
					add(types.FileTouch{
						Path: filePath, Status: status,
						Insertions: ins, Deletions: 0, SHA256: sha,
					})
				}
			}
		}

		var files []types.FileTouch
		for _, p := range order {
			files = append(files, filesMap[p])
		}
		if len(files) == 0 {
			files = previousFiles
		}
		return DiffResult{HeadSHA: info.HeadSHA, Branch: info.Branch, Files: files}
	}

	// Non-git fallback: compare workspace files against previous snapshot
	// hashes. v4.4: .gitignore rules apply here too (ListWorkspaceFiles
	// already filters ignored files).
	workspaceFiles := ListWorkspaceFiles(root, 200)
	prevMap := map[string]types.FileTouch{}
	for _, f := range previousFiles {
		prevMap[f.Path] = f
	}
	var updated []types.FileTouch
	joined := strings.Join(workspaceFiles, "|")
	sum := sha256.Sum256([]byte(joined))
	headSHA := "snap-" + fmt.Sprintf("%x", sum)[:8]

	for _, rel := range workspaceFiles {
		full, _ := paths.ResolveInsideDir(root, rel)
		currentHash := hashFile(full)
		prev, exists := prevMap[rel]
		if !exists {
			if len(previousFiles) > 0 {
				updated = append(updated, types.FileTouch{
					Path: rel, Status: "added",
					Insertions: countLines(full), Deletions: 0, SHA256: currentHash,
				})
			}
		} else if prev.SHA256 != "" && currentHash != "" && prev.SHA256 != currentHash {
			ins := countLines(full) - prev.Insertions
			if ins < 1 {
				ins = 1
			}
			updated = append(updated, types.FileTouch{
				Path: rel, Status: "modified",
				Insertions: ins, Deletions: 0, SHA256: currentHash,
			})
		} else {
			updated = append(updated, prev)
		}
	}
	if len(updated) == 0 {
		updated = previousFiles
	}
	return DiffResult{HeadSHA: headSHA, Branch: "workspace", Files: updated}
}

type AttachResult struct {
	Branch   string
	Worktree *string
	Note     string
}

// AttachBranchOrWorktree mirrors attachBranchOrWorktree.
func AttachBranchOrWorktree(root, changeID, slug string, createWorktree bool) AttachResult {
	if !IsGitRepository(root) {
		return AttachResult{Branch: "workspace", Note: "No .git repository detected; tracking against workspace filesystem."}
	}

	branchName := fmt.Sprintf("chg/%s-%s", strings.ToLower(changeID), slug)
	if len(branchName) > 64 {
		branchName = branchName[:64]
	}
	info := GetGitStatusInfo(root)

	if info.HeadSHA == "unborn" {
		return AttachResult{Branch: info.Branch, Note: "Git repository has no commits yet; tracking on current branch."}
	}

	if createWorktree {
		wtRel := fmt.Sprintf(".changes/worktrees/%s", strings.ToLower(changeID))
		wtFull, _ := paths.ResolveInsideDir(root, wtRel)
		os.MkdirAll(filepath.Dir(wtFull), 0o755)
		res := runGit(root, "worktree", "add", "-b", branchName, wtFull)
		if res.ok {
			wt := wtRel
			return AttachResult{
				Branch: branchName, Worktree: &wt,
				Note: fmt.Sprintf("Created isolated git worktree at %s on branch %s.", wtRel, branchName),
			}
		}
	}

	return AttachResult{Branch: info.Branch, Note: fmt.Sprintf("Bound to active git branch %s.", info.Branch)}
}

// CleanupWorktree mirrors cleanupWorktree.
func CleanupWorktree(root string, worktreeRel *string) {
	if worktreeRel == nil || !IsGitRepository(root) {
		return
	}
	full, err := paths.ResolveInsideDir(root, *worktreeRel)
	if err != nil {
		return
	}
	if _, statErr := os.Stat(full); statErr == nil {
		runGit(root, "worktree", "remove", "--force", full)
	}
}

const postCommitScript = `#!/bin/sh
# MARKLINE_HOOK: Sync active Markline change after commit
if command -v npx >/dev/null 2>&1; then
  npx --no-install tsx cli/markline.ts sync-active --quiet >/dev/null 2>&1 || true
fi
`

const prepareCommitMsgScript = `#!/bin/sh
# MARKLINE_HOOK: Annotate commit message with active CHG-ID
MSG_FILE="$1"
if [ -n "$MSG_FILE" ] && [ -f "$MSG_FILE" ] && command -v npx >/dev/null 2>&1; then
  ACTIVE_ID=$(npx --no-install tsx cli/markline.ts active-id 2>/dev/null || true)
  if [ -n "$ACTIVE_ID" ] && ! grep -q "$ACTIVE_ID" "$MSG_FILE"; then
    printf "\nMarkline-Change: %s\n" "$ACTIVE_ID" >> "$MSG_FILE"
  fi
fi
`

// InstallGitHooks mirrors installGitHooks.
func InstallGitHooks(root string) (bool, string) {
	if !IsGitRepository(root) {
		return false, "Cannot install Git hooks because .git is not initialized in this workspace."
	}
	hooksDir := filepath.Join(root, ".git", "hooks")
	os.MkdirAll(hooksDir, 0o755)
	os.WriteFile(filepath.Join(hooksDir, "post-commit"), []byte(postCommitScript), 0o755)
	os.WriteFile(filepath.Join(hooksDir, "prepare-commit-msg"), []byte(prepareCommitMsgScript), 0o755)
	return true, "Installed .git/hooks/post-commit and .git/hooks/prepare-commit-msg."
}

// UninstallGitHooks mirrors uninstallGitHooks.
func UninstallGitHooks(root string) (bool, string) {
	if !IsGitRepository(root) {
		return true, "No .git directory present."
	}
	hooksDir := filepath.Join(root, ".git", "hooks")
	removed := 0
	for _, name := range []string{"post-commit", "prepare-commit-msg"} {
		filePath := filepath.Join(hooksDir, name)
		data, err := os.ReadFile(filePath)
		if err == nil && strings.Contains(string(data), "MARKLINE_HOOK") {
			os.Remove(filePath)
			removed++
		}
	}
	return true, fmt.Sprintf("Removed %d Markline Git hook(s).", removed)
}

// unquoteGitPath strips the C-style quoting git applies to paths containing
// special characters (spaces, quotes, non-ASCII) in --porcelain and --numstat
// output, e.g. ".changes/exports/obsidian/Ledger Index.md" -> the bare path.
// v3.1: without this, quoted paths kept their surrounding quotes in
// files_touched and in the folder breakdown.
func unquoteGitPath(p string) string {
	if len(p) >= 2 && p[0] == '"' && p[len(p)-1] == '"' {
		inner := p[1 : len(p)-1]
		// Unescape C-style sequences git uses: \" \\ \t \n and \nnn octal.
		var b strings.Builder
		for i := 0; i < len(inner); i++ {
			c := inner[i]
			if c != '\\' || i+1 >= len(inner) {
				b.WriteByte(c)
				continue
			}
			i++
			switch inner[i] {
			case '"':
				b.WriteByte('"')
			case '\\':
				b.WriteByte('\\')
			case 't':
				b.WriteByte('\t')
			case 'n':
				b.WriteByte('\n')
			case 'a':
				b.WriteByte('\a')
			case 'b':
				b.WriteByte('\b')
			case 'f':
				b.WriteByte('\f')
			case 'r':
				b.WriteByte('\r')
			case 'v':
				b.WriteByte('\v')
			case '0', '1', '2', '3', '4', '5', '6', '7':
				// Octal escape \ooo (up to 3 digits).
				j := i
				val := 0
				for j < len(inner) && j < i+3 && inner[j] >= '0' && inner[j] <= '7' {
					val = val*8 + int(inner[j]-'0')
					j++
				}
				b.WriteByte(byte(val))
				i = j - 1
			default:
				b.WriteByte(inner[i])
			}
		}
		return b.String()
	}
	return p
}