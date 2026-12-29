package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// --- v4.15: misplaced-CHG detection + cross-ledger move ----------------------

// newNamedLedger initializes a ledger with a specific project name (the
// detection compares the entry's content against the ledger's own project).
func newNamedLedger(t *testing.T, projectName string) string {
	t.Helper()
	root := t.TempDir()
	if _, err := InitLedger(root, projectName, "test-actor", false); err != nil {
		t.Fatalf("InitLedger: %v", err)
	}
	return root
}

// TestDetectMisplacedEntriesFlagsOtherProject verifies an entry whose title
// names a DIFFERENT registered project is flagged as misplaced, while an entry
// about the ledger's own project is not.
func TestDetectMisplacedEntriesFlagsOtherProject(t *testing.T) {
	src := newNamedLedger(t, "personal-auto-editor")
	// An entry about marktrail sitting in the personal-auto-editor ledger.
	if _, err := StartChange(src, "Track marktrail code fixes", "human", "fix the marktrail allPassed bug", nil, nil, false, "", nil); err != nil {
		t.Fatal(err)
	}
	// An entry about the ledger's own project (not misplaced).
	if _, err := StartChange(src, "Fix the video cutter reel", "agent", "work on personal auto editor", nil, nil, false, "", nil); err != nil {
		t.Fatal(err)
	}

	roots := map[string]string{
		"marktrail":             `F:\020 DEV Space\Marktrail`,
		"personal-auto-editor":  `F:\020 DEV Space\Personal Auto Editor`,
	}
	misplaced := DetectMisplacedEntries(src, roots)
	if len(misplaced) != 1 {
		t.Fatalf("misplaced = %d, want 1 (only the marktrail-titled entry)", len(misplaced))
	}
	if misplaced[0].TargetProject != "marktrail" {
		t.Errorf("target = %q, want marktrail", misplaced[0].TargetProject)
	}
	if !strings.Contains(misplaced[0].Entry.Frontmatter.Title, "marktrail") {
		t.Errorf("flagged entry title = %q, want it to mention marktrail", misplaced[0].Entry.Frontmatter.Title)
	}
}

// TestDetectMisplacedEntriesIgnoresOwnProject verifies an entry about the
// ledger's own project is never flagged, even when that project is in the map.
func TestDetectMisplacedEntriesIgnoresOwnProject(t *testing.T) {
	src := newNamedLedger(t, "marktrail")
	if _, err := StartChange(src, "Fix the marktrail allPassed bug", "agent", "marktrail engine work", nil, nil, false, "", nil); err != nil {
		t.Fatal(err)
	}
	roots := map[string]string{
		"marktrail":            `F:\020 DEV Space\Marktrail`,
		"personal-auto-editor": `F:\020 DEV Space\Personal Auto Editor`,
	}
	if m := DetectMisplacedEntries(src, roots); len(m) != 0 {
		t.Errorf("misplaced = %d, want 0 (entry is about the ledger's own project)", len(m))
	}
}

// TestDetectMisplacedEntriesNoMatch verifies a project-agnostic entry is left
// alone (conservative: no false moves).
func TestDetectMisplacedEntriesNoMatch(t *testing.T) {
	src := newNamedLedger(t, "sage")
	if _, err := StartChange(src, "Refactor the window watcher", "agent", "general cleanup", nil, nil, false, "", nil); err != nil {
		t.Fatal(err)
	}
	roots := map[string]string{"marktrail": `F:\020 DEV Space\Marktrail`}
	if m := DetectMisplacedEntries(src, roots); len(m) != 0 {
		t.Errorf("misplaced = %d, want 0 (entry names no registered project)", len(m))
	}
}

// TestDetectMisplacedEntriesSkipsLanded verifies that landed entries are never
// flagged — including the closed originals and move-tracking CHGs that
// relocation itself creates (their titles and pointer notes name the target
// project). Without this, a second repair run would re-flag already-moved
// history and loop forever.
func TestDetectMisplacedEntriesSkipsLanded(t *testing.T) {
	src := newNamedLedger(t, "v415-src")
	dst := newNamedLedger(t, "v415-dst")

	// Create a misplaced active entry and move it (this lands the original and
	// creates a landed move-tracking CHG, both of which name "marktrail").
	entry, err := StartChange(src, "Track marktrail code fixes", "human", "fix the marktrail allPassed bug", nil, nil, false, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := MoveEntryToLedger(src, dst, entry.Frontmatter.ID, "human"); err != nil {
		t.Fatal(err)
	}

	// After the move, the source ledger holds the closed original (landed, with
	// a pointer note naming the target) and the closed move CHG (landed, titled
	// "Move ... to the ... ledger"). Neither may be re-flagged.
	roots := map[string]string{"marktrail": `F:\020 DEV Space\Marktrail`}
	if m := DetectMisplacedEntries(src, roots); len(m) != 0 {
		t.Errorf("misplaced = %d, want 0 (landed entries must be skipped)", len(m))
	}
}

// TestNamesProjectWordBoundary verifies the word-boundary matcher does not
// match substrings inside longer words.
func TestNamesProjectWordBoundary(t *testing.T) {
	if !namesProject("fix the marktrail bug", "marktrail") {
		t.Error("should match whole word 'marktrail'")
	}
	if namesProject("fix the marktrailsy thing", "marktrail") {
		t.Error("should NOT match 'marktrail' inside 'marktrailsy'")
	}
	if !namesProject("work on Personal Auto Editor", "personal auto editor") {
		t.Error("should match multi-token project name")
	}
}

// TestMoveEntryToLedger verifies the full move: the entry is copied to the
// target ledger under a fresh id, the original is closed with a pointer, and a
// move-tracking CHG is created and closed.
func TestMoveEntryToLedger(t *testing.T) {
	src := newNamedLedger(t, "personal-auto-editor")
	dst := newNamedLedger(t, "marktrail")

	entry, err := StartChange(src, "Track marktrail code fixes", "human", "fix the marktrail allPassed bug", nil, nil, false, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	srcID := entry.Frontmatter.ID

	res, err := MoveEntryToLedger(src, dst, srcID, "human")
	if err != nil {
		t.Fatalf("MoveEntryToLedger: %v", err)
	}
	if res.TargetID == "" {
		t.Fatal("no target id returned")
	}
	if res.TargetID == srcID && res.TargetRoot == dst {
		// ids may coincide across ledgers; that is fine as long as the copy exists
		t.Logf("target id %s (source id %s)", res.TargetID, srcID)
	}
	if res.MoveCHGID == "" {
		t.Error("no move-tracking CHG created")
	}

	// The entry now exists in the target ledger.
	dstEntries := ReadEntries(dst)
	found := false
	for _, e := range dstEntries {
		if e.Frontmatter.ID == res.TargetID {
			found = true
			if !strings.Contains(e.Frontmatter.Title, "marktrail") {
				t.Errorf("copied entry title = %q, want it preserved", e.Frontmatter.Title)
			}
		}
	}
	if !found {
		t.Errorf("copied entry %s not found in target ledger", res.TargetID)
	}

	// The original is closed (landed) in the source ledger with a pointer.
	srcEntry, err := findEntryFile(src, srcID)
	if err != nil {
		t.Fatalf("source entry gone after move: %v", err)
	}
	if srcEntry.Entry.Frontmatter.Status != "landed" {
		t.Errorf("original status = %q, want landed (closed with pointer)", srcEntry.Entry.Frontmatter.Status)
	}
	if !strings.Contains(srcEntry.Entry.ReviewNotes, res.TargetID) {
		t.Errorf("original review notes lack the pointer to %s: %q", res.TargetID, srcEntry.Entry.ReviewNotes)
	}

	// The move-tracking CHG is closed.
	moveEntry, err := findEntryFile(src, res.MoveCHGID)
	if err != nil {
		t.Fatalf("move CHG gone: %v", err)
	}
	if moveEntry.Entry.Frontmatter.Status != "landed" {
		t.Errorf("move CHG status = %q, want landed (closed after move)", moveEntry.Entry.Frontmatter.Status)
	}
}

// TestMoveEntryToLedgerReNumbersOnCollision verifies that when the target
// ledger already has the same id, the copy gets a fresh id (no overwrite).
func TestMoveEntryToLedgerReNumbersOnCollision(t *testing.T) {
	src := newNamedLedger(t, "alpha")
	dst := newNamedLedger(t, "beta")

	// Create an entry in src and note its id.
	srcEntry, err := StartChange(src, "Shared id entry", "human", "test collision", nil, nil, false, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	srcID := srcEntry.Frontmatter.ID

	// Create an entry in dst that will take the SAME id (fresh ledgers both
	// start at CHG-001, so the first dst entry collides with src's CHG-001...
	// but src already used CHG-001, so dst's nextChangeID also returns CHG-001).
	dstEntry, err := StartChange(dst, "Blocker entry", "human", "occupy the id", nil, nil, false, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = dstEntry

	// Move srcID into dst. dst already has CHG-001, so the copy must be renumbered.
	res, err := MoveEntryToLedger(src, dst, srcID, "human")
	if err != nil {
		t.Fatalf("MoveEntryToLedger: %v", err)
	}
	// The target must NOT have clobbered the existing CHG-001: there should be
	// two distinct entries in dst now (the blocker + the relocated copy).
	dstEntries := ReadEntries(dst)
	if len(dstEntries) < 2 {
		t.Errorf("dst has %d entries, want >= 2 (blocker + relocated copy, not an overwrite)", len(dstEntries))
	}
	// The relocated copy carries the relocated tag.
	hasRelocated := false
	for _, e := range dstEntries {
		if e.Frontmatter.ID == res.TargetID {
			for _, tag := range e.Frontmatter.Tags {
				if tag == "relocated" {
					hasRelocated = true
				}
			}
		}
	}
	if !hasRelocated {
		t.Errorf("relocated copy %s lacks the 'relocated' tag", res.TargetID)
	}
}

// TestMoveEntryToLedgerUninitializedTarget verifies moving into a ledger that
// was never initialized fails cleanly (no partial move).
func TestMoveEntryToLedgerUninitializedTarget(t *testing.T) {
	src := newNamedLedger(t, "alpha")
	dst := t.TempDir() // not initialized

	entry, err := StartChange(src, "Some entry", "human", "test", nil, nil, false, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := MoveEntryToLedger(src, dst, entry.Frontmatter.ID, "human"); err == nil {
		t.Fatal("move into an uninitialized ledger should fail")
	}
	// The source entry is untouched (still active).
	srcEntry, err := findEntryFile(src, entry.Frontmatter.ID)
	if err != nil {
		t.Fatalf("source entry gone after failed move: %v", err)
	}
	if srcEntry.Entry.Frontmatter.Status != "active" {
		t.Errorf("source status = %q after failed move, want active (untouched)", srcEntry.Entry.Frontmatter.Status)
	}
}

// TestCloseEntryStatusLands verifies the close helper flips status, stamps
// landed_at, and appends the note.
func TestCloseEntryStatusLands(t *testing.T) {
	root := newNamedLedger(t, "alpha")
	entry, err := StartChange(root, "To close", "human", "test", nil, nil, false, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	closeEntryStatus(root, entry.Frontmatter.ID, "landed", "human", "closed by test")
	ef, err := findEntryFile(root, entry.Frontmatter.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ef.Entry.Frontmatter.Status != "landed" {
		t.Errorf("status = %q, want landed", ef.Entry.Frontmatter.Status)
	}
	if ef.Entry.Frontmatter.LandedAt == nil {
		t.Error("landed_at not stamped")
	}
	if !strings.Contains(ef.Entry.ReviewNotes, "closed by test") {
		t.Errorf("review notes lack the note: %q", ef.Entry.ReviewNotes)
	}
}

// TestAppendUniqueTag verifies tag idempotence.
func TestAppendUniqueTag(t *testing.T) {
	tags := appendUniqueTag([]string{"a"}, "b")
	tags = appendUniqueTag(tags, "b")
	if len(tags) != 2 {
		t.Errorf("tags = %v, want [a b] (no duplicate)", tags)
	}
}

// ensure os/filepath are used (guards against import drift if tests change).
var _ = os.Stat
var _ = filepath.Join