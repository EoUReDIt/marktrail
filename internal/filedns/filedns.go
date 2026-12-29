// Package filedns is the Marktrail v4.19 (CHG-078) internal file DNS: a local
// name-resolution table so agents (and humans) can refer to files, folders,
// projects, and tools by a SHORT NAME that resolves to the real absolute path
// — like DNS resolves a hostname to an IP.
//
// Concept source: Pirate Context Protocol (PCP) hands an agent a short, scoped
// address instead of the real location. Marktrail takes that CONCEPT only — no
// PCP server, no URLs, no HTTP. This is a local JSON name table + resolver,
// stored next to the project registry (same core-folder pattern), resolvable
// from anywhere via `marktrail dns resolve`.
//
// Design rules:
//   - Names are lowercase, 1–64 chars of [a-z0-9._-]. A name may be referenced
//     with a leading "@" (@blood); it is stored without it.
//   - Kinds: file, dir, project (synced from the registry), tool (an external
//     executable like blood/cgc/syft).
//   - Resolution is best-effort and never fails a command when the table is
//     missing — it reports "not found" with a hint to add the name.
package filedns

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Entry is one registered short name.
type Entry struct {
	Path    string `json:"path"`
	Kind    string `json:"kind"` // file|dir|project|tool
	AddedAt string `json:"addedAt"`
	Note    string `json:"note,omitempty"`
}

// Table is the on-disk name table.
type Table struct {
	Version int                `json:"version"`
	Names   map[string]Entry   `json:"names"`
}

const tableVersion = 1

// validName reports whether s is a legal short name (after stripping a
// leading "@"). Lowercase, 1–64 chars of [a-z0-9._-].
func validName(s string) bool {
	s = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(s), "@"))
	if s == "" || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			c == '.' || c == '_' || c == '-'
		if !ok {
			return false
		}
	}
	return true
}

// normalizeName strips a leading "@" and lowercases.
func normalizeName(s string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(s), "@"))
}

// configDir returns the user-wide config base (same as projects.configDir).
func configDir() (string, error) {
	if v := os.Getenv("MARKTRAIL_HOME"); v != "" {
		return v, nil
	}
	if v := os.Getenv("APPDATA"); v != "" {
		return v, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config"), nil
}

// CoreDir returns the Marktrail core folder (the directory holding the running
// binary), or the MARKTRAIL_HOME override.
func CoreDir() (string, error) {
	if v := os.Getenv("MARKTRAIL_HOME"); v != "" {
		return v, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.Dir(exe), nil
}

// CoreTablePath returns the core-local table location
// (<core folder>\config\filedns.json).
func CoreTablePath() (string, error) {
	core, err := CoreDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(core, "config", "filedns.json"), nil
}

// userTablePath returns the user-wide table location.
func userTablePath() (string, error) {
	base, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "marktrail", "filedns.json"), nil
}

// ActiveTablePath returns the table path in effect: the core-local file when
// it exists, otherwise the user-wide file.
func ActiveTablePath() (string, error) {
	if core, err := CoreTablePath(); err == nil {
		if _, err := os.Stat(core); err == nil {
			return core, nil
		}
	}
	return userTablePath()
}

// AdoptCoreTable copies the user-wide table into the core folder on first run
// (same pattern as the project registry). No-op when the core table already
// exists or no user-wide table is present.
func AdoptCoreTable() (string, bool, error) {
	core, err := CoreTablePath()
	if err != nil {
		return "", false, err
	}
	if _, err := os.Stat(core); err == nil {
		return core, false, nil
	}
	user, err := userTablePath()
	if err != nil {
		return "", false, err
	}
	data, err := os.ReadFile(user)
	if err != nil {
		if os.IsNotExist(err) {
			return "", false, nil
		}
		return "", false, err
	}
	if err := os.MkdirAll(filepath.Dir(core), 0o755); err != nil {
		return "", false, err
	}
	if err := os.WriteFile(core, data, 0o644); err != nil {
		return "", false, err
	}
	return core, true, nil
}

// Load reads the active table (or an empty one when neither exists).
func Load() (*Table, error) {
	p, err := ActiveTablePath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return &Table{Version: tableVersion, Names: map[string]Entry{}}, nil
		}
		return nil, err
	}
	var t Table
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, fmt.Errorf("corrupt file DNS table %s: %w", p, err)
	}
	if t.Names == nil {
		t.Names = map[string]Entry{}
	}
	if t.Version == 0 {
		t.Version = tableVersion
	}
	return &t, nil
}

// Save writes the active table atomically (temp file + rename), preferring the
// core location once it exists.
func Save(t *Table) error {
	p, err := ActiveTablePath()
	if err != nil {
		return err
	}
	if _, statErr := os.Stat(p); statErr != nil {
		if core, coreErr := CoreTablePath(); coreErr == nil {
			p = core
		}
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	t.Version = tableVersion
	b, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// Add registers a short name → path. kind defaults to "file" when empty.
func Add(name, path, kind, note string) (*Table, error) {
	name = normalizeName(name)
	if !validName(name) {
		return nil, fmt.Errorf("invalid name %q (lowercase a-z0-9._-, 1-64 chars, optional leading @)", name)
	}
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("path is required")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if kind == "" {
		kind = "file"
	}
	t, err := Load()
	if err != nil {
		return nil, err
	}
	t.Names[name] = Entry{Path: abs, Kind: kind, AddedAt: time.Now().UTC().Format("2006-01-02T15:04:05.000Z"), Note: strings.TrimSpace(note)}
	if err := Save(t); err != nil {
		return nil, err
	}
	return t, nil
}

// Remove unregisters a short name.
func Remove(name string) (*Table, error) {
	name = normalizeName(name)
	t, err := Load()
	if err != nil {
		return nil, err
	}
	if _, ok := t.Names[name]; !ok {
		return nil, fmt.Errorf("no name %q in the file DNS", name)
	}
	delete(t.Names, name)
	if err := Save(t); err != nil {
		return nil, err
	}
	return t, nil
}

// List returns the table sorted by name.
func List() (*Table, error) {
	return Load()
}

// Resolve returns the absolute path + kind for a short name. Unknown names get
// a helpful error listing similar names (Levenshtein <= 2).
func Resolve(name string) (string, string, error) {
	name = normalizeName(name)
	t, err := Load()
	if err != nil {
		return "", "", err
	}
	if e, ok := t.Names[name]; ok {
		return e.Path, e.Kind, nil
	}
	// did-you-mean
	var similar []string
	for n := range t.Names {
		if levenshtein(name, n) <= 2 {
			similar = append(similar, n)
		}
	}
	sort.Strings(similar)
	msg := fmt.Sprintf("no name %q in the file DNS", name)
	if len(similar) > 0 {
		if len(similar) > 3 {
			similar = similar[:3]
		}
		msg += fmt.Sprintf(" — did you mean? %s", strings.Join(similar, ", "))
	} else {
		msg += " — add it with: marktrail dns add " + name + " <path>"
	}
	return "", "", fmt.Errorf("%s", msg)
}

// ResolvePath resolves a reference that may be "@name", "@name/relative/path",
// or a plain path (passed through unchanged). This is the "paths be resolved
// like DNS" entry point.
func ResolvePath(ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", fmt.Errorf("empty reference")
	}
	// A plain absolute/relative path passes through.
	if !strings.HasPrefix(ref, "@") {
		return filepath.Abs(ref)
	}
	// @name or @name/relative
	rest := strings.TrimPrefix(ref, "@")
	idx := strings.IndexAny(rest, "/\\")
	if idx < 0 {
		p, _, err := Resolve(rest)
		if err != nil {
			return "", err
		}
		return p, nil
	}
	name := rest[:idx]
	rel := rest[idx+1:]
	p, _, err := Resolve(name)
	if err != nil {
		return "", err
	}
	return filepath.Join(p, filepath.FromSlash(rel)), nil
}

// Sync re-syncs "project"-kind entries from a name→root map (the project
// registry) and reports stale entries (a name whose path no longer exists).
// Returns the updated table + the list of stale names.
func Sync(projectRoots map[string]string) (*Table, []string, error) {
	t, err := Load()
	if err != nil {
		return nil, nil, err
	}
	// Refresh project entries from the registry.
	for name, root := range projectRoots {
		name = normalizeName(name)
		if e, ok := t.Names[name]; ok && e.Kind == "project" {
			e.Path = root
			t.Names[name] = e
		}
	}
	// Report stale entries (path no longer exists).
	var stale []string
	for name, e := range t.Names {
		if _, err := os.Stat(e.Path); err != nil {
			stale = append(stale, name)
		}
	}
	sort.Strings(stale)
	if err := Save(t); err != nil {
		return nil, nil, err
	}
	return t, stale, nil
}

// Guide returns the agent-facing rule for the file DNS.
func Guide() string {
	return "File DNS (v4.19): short names resolve to real paths, like DNS. Use '@name' for a short path " +
		"(e.g. '@blood', '@marktrail', '@src/main.go'); resolve with 'marktrail dns resolve @blood'. " +
		"List with 'marktrail dns list'; add with 'marktrail dns add <name> <path> --kind file|dir|project|tool'. " +
		"The table lives beside the project registry; 'marktrail dns sync' refreshes project entries and reports stale paths. " +
		"This is advisory — it shortens paths, it never gates anything."
}

// levenshtein returns the edit distance between a and b (same hand-rolled
// implementation as the CLI's did-you-mean; kept local so filedns has no
// dependency on the cli package).
func levenshtein(a, b string) int {
	la, lb := len(a), len(b)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}
	prev := make([]int, lb+1)
	curr := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			m := prev[j] + 1
			if curr[j-1]+1 < m {
				m = curr[j-1] + 1
			}
			if prev[j-1]+cost < m {
				m = prev[j-1] + cost
			}
			curr[j] = m
		}
		prev, curr = curr, prev
	}
	return prev[lb]
}