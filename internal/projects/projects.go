// Package projects is the Marktrail v4.2 multi-project registry with a core
// folder.
//
// A "project" is a directory that holds a Marktrail ledger (.changes/). The
// registry maps short names to roots so commands can be run without repeating
// --root every time:
//
//	marktrail projects add sage "F:/020 DEV Space/Sage/02_inbox/Sage/Sage-Window-Watcher"
//	marktrail projects use sage          # sets the default project
//	marktrail --project sage list        # one-off override
//	marktrail projects list
//
// The registry is looked up in this order (v4.2):
//
//  1. <core folder>\config\projects.json — the folder holding the running
//     marktrail.exe. When present it WINS: the install travels with its
//     project list.
//  2. %APPDATA%\marktrail\projects.json (Windows) / ~/.config/marktrail/
//     projects.json elsewhere — the v1 user-wide location, kept as a fallback
//     and auto-adopted (copied into the core folder) on first run.
//
// MARKTRAIL_HOME overrides both locations (test isolation). Neither registry
// ever touches a ledger's TS-compatible .changes/ layout.
package projects

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"marktrail/internal/engine"
	"marktrail/internal/types"
)

// Entry is one registered project.
type Entry struct {
	Name      string `json:"name"`
	Root      string `json:"root"`
	AddedAt   string `json:"addedAt"`
	// Archived marks a project that is no longer active but may be brought
	// back (v4.19, CHG-077). Archived projects are hidden from the default
	// list/overseer but stay resolvable; UnarchiveProject restores them.
	Archived bool `json:"archived,omitempty"`
	// FoldedInto names the project this one was folded into (v4.19, CHG-077).
	// A folded project is PERMANENTLY archived: its files were copied into
	// <survivor>/folded/ and the leftovers deleted, and even recover refuses
	// to bring its entries back. Empty for non-folded projects.
	FoldedInto string `json:"foldedInto,omitempty"`
	// FoldedAt records when the fold happened (UTC RFC3339).
	FoldedAt string `json:"foldedAt,omitempty"`
}

// Registry is the on-disk project registry.
type Registry struct {
	Version    int     `json:"version"`
	Projects   []Entry `json:"projects"`
}

const registryVersion = 1

// CoreDir returns the Marktrail core folder: the directory holding the
// running binary (marktrail.exe / marktrail-tray.exe). The core-local
// registry lives at <core>\config\projects.json so the install travels with
// its project list. MARKTRAIL_HOME overrides it (test isolation).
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

// CoreRegistryPath returns the core-local registry location
// (<core folder>\config\projects.json), or "" when the core folder cannot be
// determined.
func CoreRegistryPath() (string, error) {
	core, err := CoreDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(core, "config", "projects.json"), nil
}

// registryPath returns the user-wide (v1) registry file location.
func registryPath() (string, error) {
	base, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "marktrail", "projects.json"), nil
}

// ActiveRegistryPath returns the registry path in effect: the core-local file
// when it exists, otherwise the user-wide file (v1 behavior). When neither
// exists the user-wide path is returned (the default location for a fresh
// install).
func ActiveRegistryPath() (string, error) {
	if core, err := CoreRegistryPath(); err == nil {
		if _, err := os.Stat(core); err == nil {
			return core, nil
		}
	}
	return registryPath()
}

// AdoptCoreRegistry copies the user-wide registry into the core folder on
// first run (v4.2), so the install owns its project list from then on. It is
// a no-op when the core registry already exists or no user-wide registry is
// present. Returns the adopted path and whether a copy happened.
func AdoptCoreRegistry() (string, bool, error) {
	core, err := CoreRegistryPath()
	if err != nil {
		return "", false, err
	}
	if _, err := os.Stat(core); err == nil {
		return core, false, nil // already adopted
	}
	user, err := registryPath()
	if err != nil {
		return "", false, err
	}
	data, err := os.ReadFile(user)
	if err != nil {
		if os.IsNotExist(err) {
			return "", false, nil // nothing to adopt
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

// Load reads the active registry (core-local when present, else user-wide;
// or an empty one when neither exists).
func Load() (*Registry, error) {
	p, err := ActiveRegistryPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return &Registry{Version: registryVersion}, nil
		}
		return nil, err
	}
	var reg Registry
	if err := json.Unmarshal(data, &reg); err != nil {
		return nil, fmt.Errorf("corrupt project registry %s: %w", p, err)
	}
	if reg.Version == 0 {
		reg.Version = registryVersion
	}
	return &reg, nil
}

// Save writes the active registry atomically (temp file + rename). When the
// core folder is writable the core-local registry is used; otherwise the
// user-wide file. This keeps "add" working on a fresh install (no core file
// yet) while preferring the core location once it exists.
func Save(reg *Registry) error {
	p, err := ActiveRegistryPath()
	if err != nil {
		return err
	}
	// Fresh install: no registry anywhere yet → create the core-local one so
	// the install owns its project list from the start.
	if _, statErr := os.Stat(p); statErr != nil {
		if core, coreErr := CoreRegistryPath(); coreErr == nil {
			p = core
		}
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	reg.Version = registryVersion
	b, err := json.MarshalIndent(reg, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// Add registers a project (creating the ledger if missing is the caller's job;
// this only records the name → root mapping).
func Add(name, root string) (*Registry, error) {
	name = strings.TrimSpace(strings.ToLower(name))
	if name == "" {
		return nil, fmt.Errorf("project name is required")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(abs); err != nil {
		return nil, fmt.Errorf("project root does not exist: %s", abs)
	}
	reg, err := Load()
	if err != nil {
		return nil, err
	}
	for i := range reg.Projects {
		if reg.Projects[i].Name == name {
			// Re-adding an existing name updates its root.
			reg.Projects[i].Root = abs
			if err := Save(reg); err != nil {
				return nil, err
			}
			return reg, nil
		}
	}
	reg.Projects = append(reg.Projects, Entry{
		Name:    name,
		Root:    abs,
		AddedAt: time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
	})
	if err := Save(reg); err != nil {
		return nil, err
	}
	return reg, nil
}

// Remove unregisters a project.
func Remove(name string) (*Registry, error) {
	name = strings.TrimSpace(strings.ToLower(name))
	reg, err := Load()
	if err != nil {
		return nil, err
	}
	kept := reg.Projects[:0]
	found := false
	for _, e := range reg.Projects {
		if e.Name == name {
			found = true
			continue
		}
		kept = append(kept, e)
	}
	if !found {
		return nil, fmt.Errorf("no project named %q", name)
	}
	reg.Projects = kept
	if err := Save(reg); err != nil {
		return nil, err
	}
	return reg, nil
}

// Resolve returns the root for a project name, or an error when the name is
// unknown or no project is selected.
func Resolve(name string) (string, error) {
	reg, err := Load()
	if err != nil {
		return "", err
	}
	name = strings.TrimSpace(strings.ToLower(name))
	if name == "" {
		return "", fmt.Errorf("no project selected: run 'marktrail projects add <name> <root>' or pass --project/--root")
	}
	for _, e := range reg.Projects {
		if e.Name == name {
			return e.Root, nil
		}
	}
	return "", fmt.Errorf("no project named %q (see 'marktrail projects list')", name)
}

// RegistryNameToRoot builds a lowercased project-name -> root map from the
// active registry. Best effort: an unreadable registry yields an empty map
// (no misplacement detection, no false moves).
func RegistryNameToRoot() map[string]string {
	out := map[string]string{}
	reg, err := Load()
	if err != nil {
		return out
	}
	for _, e := range reg.Projects {
		if e.Name == "" || e.Root == "" {
			continue
		}
		out[strings.ToLower(strings.TrimSpace(e.Name))] = e.Root
	}
	return out
}

// List returns the registry sorted by name.
func List() ([]Entry, error) {
	reg, err := Load()
	if err != nil {
		return nil, err
	}
	out := make([]Entry, len(reg.Projects))
	copy(out, reg.Projects)
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// ListActive returns the non-archived, non-folded projects (the default list
// the overseer and "projects list" show). Archived/folded projects are hidden
// here but stay resolvable via Resolve (history must remain reachable).
func ListActive() ([]Entry, error) {
	all, err := List()
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(all))
	for _, e := range all {
		if e.Archived || e.FoldedInto != "" {
			continue
		}
		out = append(out, e)
	}
	return out, nil
}

// SetArchived marks a project archived (or unarchived when archived=false).
// Human-gated at the caller (CLI/engine); this is the registry write. Returns
// the updated registry.
func SetArchived(name string, archived bool) (*Registry, error) {
	name = strings.TrimSpace(strings.ToLower(name))
	reg, err := Load()
	if err != nil {
		return nil, err
	}
	for i := range reg.Projects {
		if reg.Projects[i].Name == name {
			reg.Projects[i].Archived = archived
			if err := Save(reg); err != nil {
				return nil, err
			}
			return reg, nil
		}
	}
	return nil, fmt.Errorf("no project named %q", name)
}

// MarkFolded permanently folds a project into another: it records the survivor
// name + timestamp and marks the project archived. A folded project can never
// be unarchived (the fold is permanent — even recover refuses its entries).
func MarkFolded(name, into string) (*Registry, error) {
	name = strings.TrimSpace(strings.ToLower(name))
	into = strings.TrimSpace(strings.ToLower(into))
	if name == "" || into == "" {
		return nil, fmt.Errorf("project name and target are required")
	}
	if name == into {
		return nil, fmt.Errorf("a project cannot be folded into itself")
	}
	reg, err := Load()
	if err != nil {
		return nil, err
	}
	for i := range reg.Projects {
		if reg.Projects[i].Name == name {
			if reg.Projects[i].FoldedInto != "" {
				return nil, fmt.Errorf("project %q is already folded into %q", name, reg.Projects[i].FoldedInto)
			}
			reg.Projects[i].FoldedInto = into
			reg.Projects[i].FoldedAt = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
			reg.Projects[i].Archived = true
			if err := Save(reg); err != nil {
				return nil, err
			}
			return reg, nil
		}
	}
	return nil, fmt.Errorf("no project named %q", name)
}

// Unarchive restores an archived project. It refuses a FOLDED project (the
// fold is permanent); only a plain archive can be undone.
func Unarchive(name string) (*Registry, error) {
	name = strings.TrimSpace(strings.ToLower(name))
	reg, err := Load()
	if err != nil {
		return nil, err
	}
	for i := range reg.Projects {
		if reg.Projects[i].Name == name {
			if reg.Projects[i].FoldedInto != "" {
				return nil, fmt.Errorf("project %q is permanently folded into %q and cannot be unarchived", name, reg.Projects[i].FoldedInto)
			}
			reg.Projects[i].Archived = false
			if err := Save(reg); err != nil {
				return nil, err
			}
			return reg, nil
		}
	}
	return nil, fmt.Errorf("no project named %q", name)
}

// IsFolded reports whether a project name is permanently folded (and into
// what). Used by the engine to refuse recover on folded projects.
func IsFolded(name string) (string, bool) {
	name = strings.TrimSpace(strings.ToLower(name))
	reg, err := Load()
	if err != nil {
		return "", false
	}
	for _, e := range reg.Projects {
		if e.Name == name && e.FoldedInto != "" {
			return e.FoldedInto, true
		}
	}
	return "", false
}

// ProjectSummary is the per-project status line used by "projects sync" and
// the web UI's multi-project overview. The friendly counts (v4.6) use the
// words the user sees: Pending = in progress (active + verified), ForReview
// = submitted, Approved = landed. Active is kept for compatibility with the
// web UI (it reads `active` as "in progress").
type ProjectSummary struct {
	Name        string `json:"name"`
	Root        string `json:"root"`
	Exists      bool   `json:"exists"`       // the root directory is present
	Initialized bool   `json:"initialized"`  // a .changes/ ledger exists
	Active      int    `json:"active"`       // entries with status active (kept for the web UI)
	Pending     int    `json:"pending"`      // in progress: active + verified
	ForReview   int    `json:"forReview"`    // submitted
	Approved    int    `json:"approved"`     // landed
	Total       int    `json:"total"`        // all entries in the ledger
	LastUpdate  string `json:"lastUpdate,omitempty"` // newest entry updated_at
	// Archived / FoldedInto report the v4.19 project state (CHG-077): an
	// archived project is quieted but recoverable; a folded project was
	// permanently consolidated into another (FoldedInto names the survivor).
	Archived   bool   `json:"archived,omitempty"`
	FoldedInto string `json:"foldedInto,omitempty"`
}

// Summarize builds per-project status lines for every registered project.
// It never fails on a missing/broken project root — the summary records
// Exists/Initialized=false so the overseer can show the problem instead of
// erroring. Entries are read with the same ledger reader the CLI uses, so
// the counts match "marktrail list".
func Summarize() ([]ProjectSummary, error) {
	entries, err := List()
	if err != nil {
		return nil, err
	}
	out := make([]ProjectSummary, 0, len(entries))
	for _, e := range entries {
		s := ProjectSummary{Name: e.Name, Root: e.Root, Archived: e.Archived, FoldedInto: e.FoldedInto}
		if _, statErr := os.Stat(e.Root); statErr != nil {
			out = append(out, s)
			continue
		}
		s.Exists = true
		ledger := engine.ReadEntries(e.Root)
		s.Total = len(ledger)
		for _, le := range ledger {
			switch le.Frontmatter.Status {
			case types.StatusActive, types.StatusVerified:
				s.Pending++
				if le.Frontmatter.Status == types.StatusActive {
					s.Active++
				}
			case types.StatusSubmitted:
				s.ForReview++
			case types.StatusLanded:
				s.Approved++
			}
			if le.Frontmatter.UpdatedAt > s.LastUpdate {
				s.LastUpdate = le.Frontmatter.UpdatedAt
			}
		}
		s.Initialized = engine.EnsureInitialized(e.Root)
		out = append(out, s)
	}
	return out, nil
}