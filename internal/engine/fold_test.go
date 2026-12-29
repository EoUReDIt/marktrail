package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"marktrail/internal/types"
)

// initTwoLedgers creates two initialized ledger roots for fold/archive tests.
func initTwoLedgers(t *testing.T) (oldRoot, newRoot string) {
	t.Helper()
	base := t.TempDir()
	oldRoot = filepath.Join(base, "old")
	newRoot = filepath.Join(base, "new")
	for _, r := range []string{oldRoot, newRoot} {
		if err := os.MkdirAll(r, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := InitLedger(r, filepath.Base(r), types.ActorHuman, false); err != nil {
			t.Fatal(err)
		}
	}
	return oldRoot, newRoot
}

// TestFoldProjectHappyPath verifies the full fold: final CHG on the old
// project, absorb CHG on the survivor, files copied into folded/, the fold
// marker set, and recover refusing afterwards.
func TestFoldProjectHappyPath(t *testing.T) {
	oldRoot, newRoot := initTwoLedgers(t)

	// Put a file in the old project so the copy has something to do.
	if err := os.WriteFile(filepath.Join(oldRoot, "notes.txt"), []byte("old project notes"), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := FoldProject(oldRoot, newRoot, "old", "new", types.ActorHuman)
	if err != nil {
		t.Fatalf("FoldProject: %v", err)
	}
	if res.FinalCHG == "" {
		t.Error("final CHG on the old project was not created")
	}
	if res.AbsorbCHG == "" {
		t.Error("absorb CHG on the survivor was not created")
	}
	if res.CopiedFiles < 1 {
		t.Errorf("copiedFiles = %d, want >= 1", res.CopiedFiles)
	}

	// The old project's files landed under <new>/folded/old/.
	folded := filepath.Join(newRoot, "folded", "old", "notes.txt")
	if _, err := os.Stat(folded); err != nil {
		t.Errorf("folded file missing at %s: %v", folded, err)
	}
	if b, err := os.ReadFile(folded); err == nil && string(b) != "old project notes" {
		t.Errorf("folded file content = %q", b)
	}

	// The old root is deleted (every byte copied into folded/).
	if _, err := os.Stat(oldRoot); !os.IsNotExist(err) {
		t.Errorf("old root should be deleted after a fold, stat err = %v", err)
	}

	// The fold marker lives in the COPIED ledger under folded/old/.changes/.
	copiedLedger := filepath.Join(newRoot, "folded", "old")
	into, isFolded := IsProjectFolded(copiedLedger)
	if !isFolded || into != "new" {
		t.Errorf("IsProjectFolded(copied old ledger) = (%q, %v), want (\"new\", true)", into, isFolded)
	}
	// The survivor is NOT marked folded.
	if _, survivorFolded := IsProjectFolded(newRoot); survivorFolded {
		t.Error("survivor must not be marked folded")
	}

	// Recover refuses on the folded old project (via the copied ledger).
	entries := ReadEntries(copiedLedger)
	var discarded *types.Entry
	for i := range entries {
		if entries[i].Frontmatter.Status == types.StatusDiscarded {
			discarded = &entries[i]
			break
		}
	}
	if discarded == nil {
		// Drop one entry first so there is something to recover.
		if len(entries) > 0 {
			id := entries[0].Frontmatter.ID
			if _, err := DropChange(copiedLedger, id, types.ActorHuman); err != nil {
				t.Fatalf("DropChange: %v", err)
			}
			entries = ReadEntries(copiedLedger)
			for i := range entries {
				if entries[i].Frontmatter.Status == types.StatusDiscarded {
					discarded = &entries[i]
					break
				}
			}
		}
	}
	if discarded != nil {
		_, err := RecoverChange(copiedLedger, discarded.Frontmatter.ID, types.ActorHuman)
		if err == nil || !strings.Contains(err.Error(), "permanently folded") {
			t.Errorf("RecoverChange on a folded project = %v, want a 'permanently folded' refusal", err)
		}
	}
}

// TestFoldProjectGuards verifies the fold guards: agent refused, same project,
// missing ledger, and a non-existent root.
func TestFoldProjectGuards(t *testing.T) {
	oldRoot, newRoot := initTwoLedgers(t)

	// Agent refused (human-gated).
	if _, err := FoldProject(oldRoot, newRoot, "old", "new", types.ActorAgent); err == nil {
		t.Error("fold by an agent should be refused")
	} else if !strings.Contains(err.Error(), "guardrail blocked fold") {
		t.Errorf("agent fold error = %v, want a guardrail message", err)
	}

	// Same project refused.
	if _, err := FoldProject(oldRoot, oldRoot, "old", "old", types.ActorHuman); err == nil {
		t.Error("folding a project into itself should be refused")
	}

	// Missing ledger on the survivor refused.
	noLedger := t.TempDir()
	if _, err := FoldProject(oldRoot, noLedger, "old", "bare", types.ActorHuman); err == nil {
		t.Error("folding into a project with no ledger should be refused")
	}

	// Non-existent old root refused.
	if _, err := FoldProject(filepath.Join(t.TempDir(), "missing"), newRoot, "ghost", "new", types.ActorHuman); err == nil {
		t.Error("folding a non-existent project should be refused")
	}
}

// TestArchiveUnarchive verifies archive is recoverable and unarchive restores.
func TestArchiveUnarchive(t *testing.T) {
	oldRoot, _ := initTwoLedgers(t)

	// Agent refused (human-gated).
	if _, err := ArchiveProject(oldRoot, "old", types.ActorAgent); err == nil {
		t.Error("archive by an agent should be refused")
	}

	res, err := ArchiveProject(oldRoot, "old", types.ActorHuman)
	if err != nil {
		t.Fatalf("ArchiveProject: %v", err)
	}
	if !res.Archived || res.Project != "old" {
		t.Errorf("archive result = %+v", res)
	}
	// An 'archived' event was recorded.
	events := ReadEvents(oldRoot, 20)
	found := false
	for _, ev := range events {
		if ev.Type == "archived" {
			found = true
			break
		}
	}
	if !found {
		t.Error("no 'archived' event recorded")
	}

	// Unarchive restores.
	res2, err := UnarchiveProject(oldRoot, "old", types.ActorHuman)
	if err != nil {
		t.Fatalf("UnarchiveProject: %v", err)
	}
	if res2.Archived {
		t.Error("unarchive should report Archived=false")
	}
	found = false
	for _, ev := range ReadEvents(oldRoot, 20) {
		if ev.Type == "unarchived" {
			found = true
			break
		}
	}
	if !found {
		t.Error("no 'unarchived' event recorded")
	}
}

// TestFoldedFolderName verifies the user's folder name requirement.
func TestFoldedFolderName(t *testing.T) {
	if FoldedFolderName != "folded" {
		t.Errorf("FoldedFolderName = %q, want \"folded\"", FoldedFolderName)
	}
}