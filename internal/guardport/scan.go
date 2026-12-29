package guardport

import (
	"os"
	"path/filepath"
	"strings"
)

// ScanRoot walks the project root and scans every source file for
// prompt-injection-style writing. It returns the hits (relative paths) and
// the number of files scanned. The walk skips the ledger (.changes/), the
// Blood pseudocode folder (blood/), the grammar engine output
// (bloodgraph/) and binary/media extensions — those are data, not the
// source code an agent would edit directly. Files listed in a .cgcignore
// file (the project-wide ignore convention) are skipped the same way.
func ScanRoot(root string) ([]ScanResult, int) {
	var hits []ScanResult
	scanned := 0
	ignored := loadCgcIgnore(root)
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			name := info.Name()
			if name == ".changes" || name == "blood" || name == "bloodgraph" ||
				name == ".git" || name == "node_modules" || name == "vendor" {
				return filepath.SkipDir
			}
			// The guardport package IS the defense — scanning it for its own
			// pattern table is circular (every pattern definition would be a
			// hit). Skip it; the patterns are covered by unit tests instead.
			if name == "guardport" {
				return filepath.SkipDir
			}
			return nil
		}
		if !isSourceFile(path) {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			rel = path
		}
		if isIgnored(rel, ignored) {
			return nil
		}
		scanned++
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil
		}
		hits = append(hits, ScanContent(rel, string(data))...)
		return nil
	})
	return hits, scanned
}

// loadCgcIgnore reads the project-wide .cgcignore (CodeGraphContext's
// ignore convention, already used by every folder in the repo) and returns
// its patterns. A missing file yields an empty set.
func loadCgcIgnore(root string) []string {
	data, err := os.ReadFile(filepath.Join(root, ".cgcignore"))
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out
}

// isIgnored reports whether a relative file path matches a .cgcignore
// pattern. Patterns may be exact names ("design.blood"), extensions
// ("*.png"), directory prefixes ("node_modules/"), or full relative paths
// ("demo/proof/design.blood"). Path separators are normalized to "/" before
// matching.
func isIgnored(rel string, patterns []string) bool {
	if len(patterns) == 0 {
		return false
	}
	rel = filepath.ToSlash(rel)
	name := filepath.Base(rel)
	for _, p := range patterns {
		if strings.HasSuffix(p, "/") {
			// Directory prefix: match any path segment.
			dir := strings.TrimSuffix(p, "/")
			for _, seg := range strings.Split(rel, "/") {
				if seg == dir {
					return true
				}
			}
			continue
		}
		if strings.HasPrefix(p, "*.") {
			if strings.EqualFold(filepath.Ext(name), p[1:]) {
				return true
			}
			continue
		}
		if name == p || rel == p {
			return true
		}
		// Path pattern like "demo/proof/design.blood": match the tail.
		if strings.HasSuffix(rel, "/"+p) {
			return true
		}
	}
	return false
}

// sourceExts are the extensions treated as source code (the surface an
// agent would edit directly). Everything else (images, binaries, ledgers)
// is skipped.
var sourceExts = map[string]bool{
	".go": true, ".ts": true, ".js": true, ".tsx": true, ".jsx": true,
	".py": true, ".rs": true, ".c": true, ".h": true, ".cpp": true,
	".hpp": true, ".cs": true, ".java": true, ".rb": true, ".php": true,
	".sh": true, ".ps1": true, ".md": true, ".txt": true, ".yaml": true,
	".yml": true, ".json": true, ".toml": true, ".html": true, ".css": true,
	".blood": true,
}

func isSourceFile(path string) bool {
	return sourceExts[strings.ToLower(filepath.Ext(path))]
}