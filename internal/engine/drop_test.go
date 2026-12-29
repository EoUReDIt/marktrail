package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"marktrail/internal/types"
)

// TestDropChangeMarksDiscarded verifies that dropping a CHG keeps it in the
// ledger as discarded (never landed) and records both a drop note and a
// dropped event.
func TestDropChangeMarksDiscarded(t *testing.T) {
	root, id := newTestLedger(t)

	if !types.ValidStatus(types.StatusDiscarded) {
		t.Fatal("discarded must be a valid on-disk status")
	}
	if got := types.FriendlyStatus(types.StatusDiscarded); got != "Discarded" {
		t.Errorf("FriendlyStatus(discarded) = %q, want Discarded", got)
	}

	entry, err := DropChange(root, id, "human")
	if err != nil {
		t.Fatalf("DropChange: %v", err)
	}
	if entry.Frontmatter.Status != types.StatusDiscarded {
		t.Errorf("status = %q, want discarded", entry.Frontmatter.Status)
	}
	if entry.Frontmatter.LandedAt != nil {
		t.Error("landed_at must stay nil for a discarded entry")
	}
	if !strings.Contains(entry.ReviewNotes, "## Drop note") {
		t.Error("expected a drop note in review notes")
	}

	// Entry stays in the ledger and is listed under the discarded filter.
	listed := ListEntries(root, types.StatusDiscarded)
	if len(listed) != 1 || listed[0].Frontmatter.ID != id {
		t.Fatalf("ListEntries(discarded) = %v, want [%s]", listed, id)
	}

	events, err := os.ReadFile(filepath.Join(root, ".changes", "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(events), `"type":"dropped"`) {
		t.Error("expected a dropped event in events.jsonl")
	}
}

// TestDropChangeRefusesLandedAndDiscarded verifies drop never touches a landed
// entry and is not repeatable on an already discarded one.
func TestDropChangeRefusesLandedAndDiscarded(t *testing.T) {
	root, id := newTestLedger(t)

	landed, err := LandChange(root, id, "human")
	if err != nil {
		t.Fatalf("LandChange: %v", err)
	}
	if _, err := DropChange(root, landed.Entry.Frontmatter.ID, "human"); err == nil {
		t.Fatal("DropChange should refuse a landed entry")
	}

	root2, id2 := newTestLedger(t)
	if _, err := DropChange(root2, id2, "human"); err != nil {
		t.Fatalf("first DropChange: %v", err)
	}
	if _, err := DropChange(root2, id2, "human"); err == nil {
		t.Fatal("second DropChange should refuse an already discarded entry")
	}
}

// TestDiscardedChangeBlocksLifecycle verifies a discarded decision is never
// completed or implemented: sync, verify, submit, land and reopen all refuse.
func TestDiscardedChangeBlocksLifecycle(t *testing.T) {
	root, id := newTestLedger(t)
	if _, err := DropChange(root, id, "human"); err != nil {
		t.Fatalf("DropChange: %v", err)
	}

	checks := []struct {
		name string
		call func() error
	}{
		{"sync", func() error { _, err := SyncChange(root, id, "human"); return err }},
		{"verify", func() error { _, err := VerifyChange(root, id, "human", nil); return err }},
		{"submit", func() error { _, err := SubmitChange(root, id, "human"); return err }},
		{"land", func() error { _, err := LandChange(root, id, "human"); return err }},
		{"reopen", func() error { _, err := ReopenChange(root, id, "human"); return err }},
	}
	for _, c := range checks {
		err := c.call()
		if err == nil {
			t.Errorf("%s should refuse a discarded entry", c.name)
		} else if !strings.Contains(err.Error(), "discarded") {
			t.Errorf("%s refusal should explain discarded, got: %v", c.name, err)
		}
	}
}

// TestActorOrNeverDefaultsToHuman verifies empty/unknown engine actors resolve
// to "agent", so no engine call can silently claim the human identity.
func TestActorOrNeverDefaultsToHuman(t *testing.T) {
	for _, raw := range []string{"", "", "unknown"} {
		if got := actorOr(raw); got != types.ActorAgent {
			t.Errorf("actorOr(%q) = %q, want agent", raw, got)
		}
	}
	for _, raw := range []string{"human", "agent:opencode"} {
		if got := actorOr(raw); got != raw {
			t.Errorf("actorOr(%q) = %q, want %q", raw, got, raw)
		}
	}
}

// TestDropAndRecoverHardGateForAgents verifies both human-only gates refuse
// agents (including qualified agent names) with an explicit user warning.
func TestDropAndRecoverHardGateForAgents(t *testing.T) {
	root, id := newTestLedger(t)
	for _, actor := range []string{"", "agent", "agent:opencode", "claude", "codex"} {
		if _, err := DropChange(root, id, actor); err == nil ||
			!strings.Contains(err.Error(), "should only be done by the user (human)") {
			t.Errorf("DropChange with actor %q should be hard gated, got: %v", actor, err)
		}
	}
	if _, err := DropChange(root, id, "human"); err != nil {
		t.Fatalf("human DropChange: %v", err)
	}
	for _, actor := range []string{"", "agent", "agent:opencode", "claude", "codex"} {
		if _, err := RecoverChange(root, id, actor); err == nil ||
			!strings.Contains(err.Error(), "should only be done by the user (human)") {
			t.Errorf("RecoverChange with actor %q should be hard gated, got: %v", actor, err)
		}
	}
	if _, err := RecoverChange(root, id, "human"); err != nil {
		t.Fatalf("human RecoverChange: %v", err)
	}
}
