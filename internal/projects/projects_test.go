package projects

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// withTestHome isolates the registry: MARKTRAIL_HOME points both the core
// folder and the user-wide fallback at a temp dir, and the test binary's own
// directory is used as the "core folder" (CoreDir returns the exe dir when
// MARKTRAIL_HOME is unset — here it is set, so CoreDir == the temp dir too).
// To exercise the core-vs-user distinction we instead point MARKTRAIL_HOME at
// a temp dir and rely on the fact that CoreDir() also honors it: the core
// registry is <home>\config\projects.json and the user-wide one is
// <home>\marktrail\projects.json.
func setup(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("MARKTRAIL_HOME", home)
	return home
}

func writeUserRegistry(t *testing.T, home string, reg *Registry) {
	t.Helper()
	dir := filepath.Join(home, "marktrail")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b, _ := json.MarshalIndent(reg, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "projects.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCoreRegistryPathUnderHome(t *testing.T) {
	home := setup(t)
	p, err := CoreRegistryPath()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(home, "config", "projects.json")
	if p != want {
		t.Errorf("CoreRegistryPath = %q, want %q", p, want)
	}
}

func TestActiveRegistryPrefersCore(t *testing.T) {
	home := setup(t)
	// User-wide registry exists; core does not yet.
	writeUserRegistry(t, home, &Registry{Version: 1, Projects: []Entry{{Name: "a", Root: home}}})
	p, err := ActiveRegistryPath()
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(p) != "projects.json" || filepath.Dir(p) != filepath.Join(home, "marktrail") {
		t.Errorf("before adoption: active = %q, want user-wide", p)
	}
	// Create the core registry; it must now win.
	core, _ := CoreRegistryPath()
	if err := os.MkdirAll(filepath.Dir(core), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(core, []byte(`{"version":1,"projects":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	p2, err := ActiveRegistryPath()
	if err != nil {
		t.Fatal(err)
	}
	if p2 != core {
		t.Errorf("after core exists: active = %q, want core %q", p2, core)
	}
}

func TestAdoptCoreRegistryCopiesUserRegistry(t *testing.T) {
	home := setup(t)
	writeUserRegistry(t, home, &Registry{Version: 1, Projects: []Entry{
		{Name: "a", Root: home},
		{Name: "b", Root: home},
	}})
	path, adopted, err := AdoptCoreRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if !adopted {
		t.Fatal("expected adoption")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var reg Registry
	if err := json.Unmarshal(data, &reg); err != nil {
		t.Fatal(err)
	}
	if len(reg.Projects) != 2 {
		t.Errorf("adopted registry wrong: %+v", reg)
	}
	// Second call is a no-op.
	_, adopted2, err := AdoptCoreRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if adopted2 {
		t.Error("second adoption should be a no-op")
	}
}

func TestAdoptCoreRegistryNoUserRegistry(t *testing.T) {
	setup(t)
	_, adopted, err := AdoptCoreRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if adopted {
		t.Error("nothing to adopt when no user registry exists")
	}
}

func TestSaveCreatesCoreRegistryOnFreshInstall(t *testing.T) {
	home := setup(t)
	// No registry anywhere: Save must create the core-local one.
	reg := &Registry{Projects: []Entry{{Name: "x", Root: home}}}
	if err := Save(reg); err != nil {
		t.Fatal(err)
	}
	core, _ := CoreRegistryPath()
	if _, err := os.Stat(core); err != nil {
		t.Errorf("core registry not created: %v", err)
	}
	// Load reads it back.
	loaded, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Projects) != 1 || loaded.Projects[0].Name != "x" {
		t.Errorf("loaded wrong: %+v", loaded)
	}
}

func TestSummarizeReportsMissingRoot(t *testing.T) {
	home := setup(t)
	// Register a project whose root does not exist.
	missing := filepath.Join(home, "does-not-exist")
	if _, err := Add("ghost", missing); err == nil {
		t.Fatal("Add should reject a nonexistent root")
	}
	// Register a real one.
	real := filepath.Join(home, "realproj")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Add("real", real); err != nil {
		t.Fatal(err)
	}
	summaries, err := Summarize()
	if err != nil {
		t.Fatal(err)
	}
	if len(summaries) != 1 {
		t.Fatalf("got %d summaries, want 1", len(summaries))
	}
	s := summaries[0]
	// realproj exists but has no .changes/ ledger yet.
	if !s.Exists {
		t.Error("expected exists=true for a real root")
	}
	if s.Initialized {
		t.Error("expected initialized=false for a root without a ledger")
	}
}

func TestSummarizeCountsActiveEntries(t *testing.T) {
	home := setup(t)
	real := filepath.Join(home, "proj")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Add("proj", real); err != nil {
		t.Fatal(err)
	}
	// Initialize a ledger with one active entry via the engine-free path:
	// write config.json + .changes/entries so EnsureInitialized is true.
	changes := filepath.Join(real, ".changes")
	if err := os.MkdirAll(filepath.Join(changes, "entries"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := `{"version":1,"projectName":"proj","humanOnlyLand":true,"checks":[]}`
	if err := os.WriteFile(filepath.Join(changes, "config.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	entry := "---\nid: CHG-001\ntitle: test\nstatus: active\nactor: human\ncreated_at: 2026-01-01T00:00:00.000Z\nupdated_at: 2026-01-02T00:00:00.000Z\nfiles_touched: []\n---\n\ntest\n"
	if err := os.WriteFile(filepath.Join(changes, "entries", "CHG-001.md"), []byte(entry), 0o644); err != nil {
		t.Fatal(err)
	}
	summaries, err := Summarize()
	if err != nil {
		t.Fatal(err)
	}
	if len(summaries) != 1 {
		t.Fatalf("got %d summaries", len(summaries))
	}
	s := summaries[0]
	if !s.Initialized {
		t.Error("expected initialized ledger")
	}
	if s.Total != 1 || s.Active != 1 {
		t.Errorf("counts wrong: total=%d active=%d", s.Total, s.Active)
	}
	// v4.6: an active entry counts as pending (in progress).
	if s.Pending != 1 || s.ForReview != 0 || s.Approved != 0 {
		t.Errorf("friendly counts wrong: pending=%d forReview=%d approved=%d", s.Pending, s.ForReview, s.Approved)
	}
	if s.LastUpdate != "2026-01-02T00:00:00.000Z" {
		t.Errorf("lastUpdate = %q", s.LastUpdate)
	}
}

func TestSummarizeFriendlyCounts(t *testing.T) {
	home := setup(t)
	real := filepath.Join(home, "proj")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Add("proj", real); err != nil {
		t.Fatal(err)
	}
	changes := filepath.Join(real, ".changes")
	if err := os.MkdirAll(filepath.Join(changes, "entries"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := `{"version":1,"projectName":"proj","humanOnlyLand":true,"checks":[]}`
	if err := os.WriteFile(filepath.Join(changes, "config.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	entry := func(id, status string) string {
		return "---\nid: " + id + "\ntitle: t\nstatus: " + status +
			"\nactor: human\ncreated_at: 2026-01-01T00:00:00.000Z\n" +
			"updated_at: 2026-01-02T00:00:00.000Z\nfiles_touched: []\n---\n\nx\n"
	}
	ids := []struct{ id, status string }{
		{"CHG-001", "active"}, {"CHG-002", "verified"}, {"CHG-003", "submitted"},
		{"CHG-004", "landed"},
	}
	for _, e := range ids {
		name := e.id
		if !strings.HasSuffix(name, ".md") {
			name += ".md"
		}
		if err := os.WriteFile(filepath.Join(changes, "entries", name), []byte(entry(e.id, e.status)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	summaries, err := Summarize()
	if err != nil {
		t.Fatal(err)
	}
	s := summaries[0]
	if s.Total != 4 || s.Active != 1 || s.Pending != 2 || s.ForReview != 1 || s.Approved != 1 {
		t.Errorf("counts wrong: %+v", s)
	}
}
// --- v4.19 (CHG-077): fold / archive registry state -------------------------

// TestSetArchivedAndListActive verifies archive hides a project from the
// active list while Resolve still finds it (history stays reachable).
func TestSetArchivedAndListActive(t *testing.T) {
	setup(t)
	if _, err := Add("alpha", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if _, err := Add("beta", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	active, err := ListActive()
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 2 {
		t.Fatalf("ListActive = %d, want 2", len(active))
	}
	if _, err := SetArchived("alpha", true); err != nil {
		t.Fatal(err)
	}
	active, _ = ListActive()
	if len(active) != 1 || active[0].Name != "beta" {
		t.Errorf("ListActive after archiving alpha = %v, want [beta]", active)
	}
	// Resolve still finds the archived project.
	if _, err := Resolve("alpha"); err != nil {
		t.Errorf("Resolve should still find an archived project: %v", err)
	}
	// Unarchive restores it to the active list.
	if _, err := Unarchive("alpha"); err != nil {
		t.Fatal(err)
	}
	active, _ = ListActive()
	if len(active) != 2 {
		t.Errorf("ListActive after unarchive = %d, want 2", len(active))
	}
}

// TestMarkFoldedIsPermanent verifies a folded project is recorded with the
// survivor + timestamp, is archived, and can NEVER be unarchived.
func TestMarkFoldedIsPermanent(t *testing.T) {
	setup(t)
	if _, err := Add("old", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if _, err := Add("new", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if _, err := MarkFolded("old", "new"); err != nil {
		t.Fatal(err)
	}
	reg, _ := Load()
	var old Entry
	for _, e := range reg.Projects {
		if e.Name == "old" {
			old = e
		}
	}
	if old.FoldedInto != "new" {
		t.Errorf("FoldedInto = %q, want \"new\"", old.FoldedInto)
	}
	if !old.Archived {
		t.Error("a folded project must be archived")
	}
	if old.FoldedAt == "" {
		t.Error("FoldedAt must be set")
	}
	// IsFolded reports it.
	into, folded := IsFolded("old")
	if !folded || into != "new" {
		t.Errorf("IsFolded(old) = (%q, %v), want (\"new\", true)", into, folded)
	}
	// Unarchive refuses a folded project (permanent).
	if _, err := Unarchive("old"); err == nil {
		t.Error("Unarchive must refuse a permanently folded project")
	}
	// MarkFolded refuses a second fold.
	if _, err := MarkFolded("old", "new"); err == nil {
		t.Error("MarkFolded must refuse an already-folded project")
	}
	// Folding into itself is refused.
	if _, err := MarkFolded("new", "new"); err == nil {
		t.Error("MarkFolded must refuse folding into itself")
	}
}

// TestSummarizeReportsFoldedState verifies the summary carries the archive /
// fold state for the UI.
func TestSummarizeReportsFoldedState(t *testing.T) {
	setup(t)
	if _, err := Add("old", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if _, err := Add("new", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if _, err := MarkFolded("old", "new"); err != nil {
		t.Fatal(err)
	}
	sums, err := Summarize()
	if err != nil {
		t.Fatal(err)
	}
	var oldSum *ProjectSummary
	for i := range sums {
		if sums[i].Name == "old" {
			oldSum = &sums[i]
		}
	}
	if oldSum == nil {
		t.Fatal("summary for 'old' missing")
	}
	if oldSum.FoldedInto != "new" || !oldSum.Archived {
		t.Errorf("old summary = %+v, want FoldedInto=new + Archived", oldSum)
	}
}
