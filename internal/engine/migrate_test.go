package engine

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMigrateNoLegacyIsNoOp verifies sweep issue 2 (v4.12): migrating when
// there is no legacy .markline/ ledger is a successful no-op, not an error. A
// beginner who never had Markline should not see a red failure.
func TestMigrateNoLegacyIsNoOp(t *testing.T) {
	root := t.TempDir()
	if _, err := InitLedger(root, "NoLegacyProject", "human", false); err != nil {
		t.Fatal(err)
	}

	report, err := Migrate(root, false)
	if err != nil {
		t.Fatalf("Migrate with no legacy ledger should be a no-op, not an error: %v", err)
	}
	if !report.NoLegacy {
		t.Errorf("report.NoLegacy = false, want true (no legacy dir exists)")
	}
	if len(report.Migrated) != 0 {
		t.Errorf("migrated = %v, want empty", report.Migrated)
	}
}

// TestMigrateEmptyLegacyIsNoOp verifies an empty legacy directory is also a
// successful no-op.
func TestMigrateEmptyLegacyIsNoOp(t *testing.T) {
	root := t.TempDir()
	if _, err := InitLedger(root, "EmptyLegacyProject", "human", false); err != nil {
		t.Fatal(err)
	}
	// Create an empty legacy directory.
	if err := os.MkdirAll(filepath.Join(root, ".markline", "changes"), 0o755); err != nil {
		t.Fatal(err)
	}

	report, err := Migrate(root, false)
	if err != nil {
		t.Fatalf("Migrate with an empty legacy dir should be a no-op, not an error: %v", err)
	}
	if !report.NoLegacy {
		t.Errorf("report.NoLegacy = false, want true (empty legacy dir)")
	}
}

// TestMigrateMovesLegacyEntry verifies the real migration still works: a
// legacy .markline/changes/CHG-002.md is moved into .changes/entries/.
// (CHG-001 is reserved: InitLedger creates the bootstrap CHG-001, so a legacy
// CHG-001 would be a conflict, not a migration.)
func TestMigrateMovesLegacyEntry(t *testing.T) {
	root := t.TempDir()
	if _, err := InitLedger(root, "MigrateProject", "human", false); err != nil {
		t.Fatal(err)
	}
	legacyDir := filepath.Join(root, ".markline", "changes")
	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	legacy := `---
id: CHG-002
title: Legacy entry
status: active
actor: human
---

# CHG-002: Legacy entry

## Intent & Scope

Legacy intent.

## Diff Summary

-

## Verification Proofs

-

## Review & Memory Notes

-
`
	if err := os.WriteFile(filepath.Join(legacyDir, "CHG-002.md"), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}

	report, err := Migrate(root, false)
	if err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}
	if report.NoLegacy {
		t.Errorf("report.NoLegacy = true, want false (a legacy entry existed)")
	}
	if len(report.Migrated) == 0 {
		t.Errorf("migrated = empty, want the legacy entry (skipped: %v, conflicts: %v)", report.Skipped, report.Conflicts)
	}
	// The legacy dir should now be gone (moved to backup).
	if _, err := os.Stat(legacyDir); err == nil {
		t.Errorf("legacy dir still exists after migration")
	}
}
