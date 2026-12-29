// ignore.go adds .gitignore awareness (v4.4): the workspace scanner and the
// non-git diff fallback honor git's own ignore semantics — root .gitignore,
// per-directory .gitignore files and .git/info/exclude — instead of only the
// hardcoded directory list.
package gitport

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"marktrail/internal/types"
)

// isGlob reports whether pattern needs a path.Match test (contains wildcard
// or character-class syntax). Plain names and directory names do not.
func isGlob(pattern string) bool {
	return strings.ContainsAny(pattern, "*?[]")
}

// dirHasGitignore reports whether a directory (other than the root) carries
// its own .gitignore. Subdirectory ignore files take precedence over the
// root file, so the scanner needs to know where they exist.
func dirHasGitignore(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, ".gitignore")); err == nil {
		return true
	}
	// Windows: check-ignore also honors a case-insensitive name.
	if _, err := os.Stat(filepath.Join(dir, ".GitIgnore")); err == nil {
		return true
	}
	return false
}

// IsIgnored reports whether rel (slash-separated, root-relative) matches one
// of the workspace's ignore rules. rel must be relative to the workspace
// root and use forward slashes; a trailing slash marks a directory.
func IsIgnored(root, rel string) bool {
	rel = strings.TrimPrefix(strings.ReplaceAll(rel, "\\", "/"), "/")
	if rel == "" {
		return false
	}
	clean := strings.TrimSuffix(rel, "/")
	if clean == "" {
		return false
	}

	// Fast path: the hardcoded ignored directories (git semantics: a bare
	// name ignores any file or directory with that name at any depth, and
	// the hardcoded list matches both files and directories by name).
	parts := strings.Split(clean, "/")
	for _, seg := range parts {
		if ignoredDirs[seg] {
			return true
		}
	}

	// Candidate ignore files, most specific last (later wins, like git).
	// .git/info/exclude first: the root .gitignore takes precedence over it.
	var candidates []string
	seen := map[string]bool{}
	addCand := func(relPath string) {
		if relPath != "" && !seen[relPath] {
			seen[relPath] = true
			candidates = append(candidates, relPath)
		}
	}
	addCand(".git/info/exclude")
	addCand(".gitignore")
	for i := 1; i < len(parts); i++ {
		if dirHasGitignore(filepath.Join(root, filepath.FromSlash(strings.Join(parts[:i], "/")))) {
			addCand(strings.Join(parts[:i], "/") + "/.gitignore")
		}
	}

	for _, cand := range candidates {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(cand)))
		if err != nil {
			continue // missing or unreadable ignore file: skip it
		}
		base := filepath.Dir(filepath.FromSlash(cand)) // "." for the root file
		for _, line := range strings.Split(string(data), "\n") {
			pattern := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
			if pattern == "" || strings.HasPrefix(pattern, "#") || strings.HasPrefix(pattern, "!") {
				continue // negations are git check-ignore's job
			}
			pattern = strings.TrimSuffix(pattern, "/")
			if pattern == "" {
				continue
			}
			var match bool
			if isGlob(pattern) {
				// Glob pattern (git semantics): "*.log" matches any file
				// whose basename matches, at any depth. Also try the full
				// rel path for patterns containing a slash ("src/*.tmp").
				baseName := parts[len(parts)-1]
				if ok, _ := filepath.Match(pattern, baseName); ok {
					match = true
				} else if strings.Contains(pattern, "/") {
					if ok, _ := filepath.Match(pattern, clean); ok {
						match = true
					}
				}
			} else {
				// Plain name or directory prefix: matches any path segment
				// (git semantics) or a path prefix rooted at the base dir.
				// A trailing-slash pattern ("dist/") ignores the directory
				// and everything inside it, so it matches regardless of isDir.
				for _, seg := range parts {
					if seg == pattern {
						match = true
						break
					}
				}
				if !match && base != "." && strings.HasPrefix(clean, base+"/") {
					prefix := strings.TrimPrefix(clean, base+"/")
					for _, seg := range strings.Split(prefix, "/") {
						if seg == pattern {
							match = true
							break
						}
					}
				}
			}
			if match {
				return true
			}
		}
	}
	return false
}

// IsIgnoredByGit reports whether rel is ignored according to git itself
// (git check-ignore), covering the full rule set including negations.
// Falls back to the built-in matcher when git is unavailable.
func IsIgnoredByGit(root, rel string) bool {
	if !IsGitRepository(root) {
		return IsIgnored(root, rel)
	}
	cmd := exec.Command("git", "check-ignore", "-q", "--", rel)
	cmd.Dir = root
	err := cmd.Run()
	if err == nil {
		return true // exit 0: ignored
	}
	if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 {
		return false // exit 1: not ignored
	}
	return IsIgnored(root, rel) // other failure: fall back
}

// AddGitignore appends the given patterns to <root>/.gitignore, creating the
// file when missing. Patterns already present (exact line) are skipped, so
// running it twice is safe. Returns the patterns that were appended.
func AddGitignore(root string, patterns []string) ([]string, error) {
	path := filepath.Join(root, ".gitignore")
	var existing []string
	if data, err := os.ReadFile(path); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			existing = append(existing, strings.TrimSpace(strings.TrimSuffix(line, "\r")))
		}
	}
	set := map[string]bool{}
	for _, line := range existing {
		set[line] = true
	}
	var added []string
	for _, p := range patterns {
		p = strings.TrimSpace(p)
		if p == "" || set[p] {
			continue
		}
		set[p] = true
		added = append(added, p)
	}
	if len(added) == 0 {
		return nil, nil
	}
	content := strings.Join(existing, "\n")
	content = strings.TrimRight(content, "\n")
	if content != "" {
		content += "\n"
	}
	for _, p := range added {
		content += p + "\n"
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return nil, err
	}
	return added, nil
}

// CheckIgnoreStatus returns, for each requested path, whether it is ignored
// and by which rule/file git resolved it ("" when not ignored or git is
// unavailable). Uses git check-ignore -v (one call per path); falls back to
// the built-in matcher when git is unavailable.
func CheckIgnoreStatus(root string, pathsList []string) []types.IgnoreStatus {
	out := make([]types.IgnoreStatus, 0, len(pathsList))
	for _, p := range pathsList {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		st := types.IgnoreStatus{Path: p}
		if !IsGitRepository(root) {
			// No git repo: report the built-in matcher's verdict; the
			// source is reported as "builtin" when ignored.
			st.Ignored = IsIgnored(root, p)
			if st.Ignored {
				st.Source = "builtin"
			}
			out = append(out, st)
			continue
		}
		cmd := exec.Command("git", "check-ignore", "-v", "--non-matching", "--", p)
		cmd.Dir = root
		res, err := cmd.Output()
		// git check-ignore -v: exit 0 = ignored (prints the matching
		// rule), exit 1 = not ignored. Any other failure: fall back.
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 1 {
				out = append(out, st) // not ignored
				continue
			}
			st.Ignored = IsIgnored(root, p)
			if st.Ignored {
				st.Source = "builtin"
			}
			out = append(out, st)
			continue
		}
		// Format: <source> <TAB> <linenum> <TAB> <pattern> <TAB> <pathname>
		st.Ignored = true
		if len(res) > 0 {
			fields := strings.SplitN(strings.TrimRight(string(res), "\r\n"), "\t", 2)
			if len(fields) == 2 {
				st.Source = fields[0]
			} else {
				st.Source = "git"
			}
		}
		out = append(out, st)
	}
	return out
}

// IgnoredFileSources lists the .gitignore / exclude files that currently
// exist in the workspace (root + one level deep + .git/info/exclude), sorted.
func IgnoredFileSources(root string) []string {
	var found []string
	add := func(rel string) {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err == nil {
			found = append(found, rel)
		}
	}
	add(".gitignore")
	add(".git/info/exclude")
	ents, err := os.ReadDir(root)
	if err == nil {
		for _, ent := range ents {
			if ent.IsDir() && dirHasGitignore(filepath.Join(root, ent.Name())) {
				found = append(found, ent.Name()+"/.gitignore")
			}
		}
	}
	sort.Strings(found)
	return found
}

// ---------------------------------------------------------------------------
// v4.5: cached ignore rules for bulk walks.
//
// IsIgnored re-reads the ignore files for EVERY path it checks, which turns a
// full-tree walk (the web UI's ignored-file count, the workspace scanner) into
// thousands of syscalls. IgnoreRuleSet loads the rules ONCE per root and
// answers IsIgnored in memory; CountIgnored walks a tree with it.
// ---------------------------------------------------------------------------

// IgnorePattern is one parsed .gitignore line.
type IgnorePattern struct {
	Raw      string // the line as written
	BaseDir  string // directory the pattern is rooted at ("" = workspace root)
	Glob     bool   // pattern contains wildcard syntax
	HasSlash bool   // pattern contains a slash (anchored semantics)
}

// IgnoreRuleSet is the cached set of ignore rules for one workspace root.
type IgnoreRuleSet struct {
	root     string
	patterns []IgnorePattern
}

// NewIgnoreRuleSet loads every ignore rule that applies to root: the root
// .gitignore, per-directory .gitignore files (one level deep is enough for
// the matcher's segment semantics), and .git/info/exclude. Patterns starting
// with "!" (negations) and comments are skipped, matching IsIgnored's
// built-in semantics.
func NewIgnoreRuleSet(root string) *IgnoreRuleSet {
	rs := &IgnoreRuleSet{root: root}
	add := func(relFile string) {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(relFile)))
		if err != nil {
			return
		}
		base := filepath.Dir(filepath.FromSlash(relFile))
		if base == "." {
			base = ""
		}
		for _, line := range strings.Split(string(data), "\n") {
			pattern := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
			if pattern == "" || strings.HasPrefix(pattern, "#") || strings.HasPrefix(pattern, "!") {
				continue
			}
			pattern = strings.TrimSuffix(pattern, "/")
			if pattern == "" {
				continue
			}
			rs.patterns = append(rs.patterns, IgnorePattern{
				Raw:      pattern,
				BaseDir:  base,
				Glob:     isGlob(pattern),
				HasSlash: strings.Contains(pattern, "/"),
			})
		}
	}
	add(".git/info/exclude")
	add(".gitignore")
	// Per-directory .gitignore files (bounded depth: the matcher only needs
	// the segments of the path being tested, and deep trees are the reason
	// for the cache in the first place).
	if ents, err := os.ReadDir(root); err == nil {
		for _, ent := range ents {
			if ent.IsDir() && dirHasGitignore(filepath.Join(root, ent.Name())) {
				add(ent.Name() + "/.gitignore")
			}
		}
	}
	return rs
}

// IsIgnored reports whether rel (slash-separated, root-relative) matches any
// cached rule. Same semantics as IsIgnored, minus the per-call file reads.
func (rs *IgnoreRuleSet) IsIgnored(rel string) bool {
	rel = strings.TrimPrefix(strings.ReplaceAll(rel, "\\", "/"), "/")
	if rel == "" {
		return false
	}
	clean := strings.TrimSuffix(rel, "/")
	if clean == "" {
		return false
	}
	parts := strings.Split(clean, "/")
	for _, seg := range parts {
		if ignoredDirs[seg] {
			return true
		}
	}
	for _, p := range rs.patterns {
		// Patterns rooted in a subdirectory only apply below that directory.
		if p.BaseDir != "" && !strings.HasPrefix(clean, p.BaseDir+"/") {
			continue
		}
		var match bool
		if p.Glob {
			baseName := parts[len(parts)-1]
			if ok, _ := filepath.Match(p.Raw, baseName); ok {
				match = true
			} else if p.HasSlash {
				if ok, _ := filepath.Match(p.Raw, clean); ok {
					match = true
				}
			}
		} else {
			// Plain name: matches any path segment (git semantics).
			for _, seg := range parts {
				if seg == p.Raw {
					match = true
					break
				}
			}
			if !match && p.BaseDir != "" {
				prefix := strings.TrimPrefix(clean, p.BaseDir+"/")
				for _, seg := range strings.Split(prefix, "/") {
					if seg == p.Raw {
						match = true
						break
					}
				}
			}
		}
		if match {
			return true
		}
	}
	return false
}

// CountIgnored walks the tree under root (skipping .git and already-ignored
// directories) and counts the entries the rules exclude. Capped at maxFiles
// entries visited so a huge tree can never stall a request. Returns the count
// and whether the cap was hit.
func CountIgnored(root string, maxFiles int) (int, bool) {
	rs := NewIgnoreRuleSet(root)
	count := 0
	capped := false
	var walk func(dir string)
	walk = func(dir string) {
		ents, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, ent := range ents {
			if count >= maxFiles {
				capped = true
				return
			}
			if ent.Name() == ".git" {
				continue
			}
			full := filepath.Join(dir, ent.Name())
			rel, err := filepath.Rel(root, full)
			if err != nil {
				continue
			}
			relSlash := filepath.ToSlash(rel)
			if ent.IsDir() {
				if rs.IsIgnored(relSlash + "/") {
					count++
					continue
				}
				walk(full)
			} else if rs.IsIgnored(relSlash) {
				count++
			}
		}
	}
	walk(root)
	return count, capped
}