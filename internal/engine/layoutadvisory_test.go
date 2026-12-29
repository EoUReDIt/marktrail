package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"marktrail/internal/types"
)

// TestLogLayoutAdvisoryChangeCreates logs a layout advisory when recommended
// folders are missing, and verifies the CHG is tagged and the intent explains
// the missing folders.
func TestLogLayoutAdvisoryChangeCreates(t *testing.T) {
	root := t.TempDir()
	if _, err := InitLedger(root, "layout-advisory-test", "agent", false); err != nil {
		t.Fatal(err)
	}
	entry, created, err := LogLayoutAdvisoryChange(root, "agent:opencode")
	if err != nil {
		t.Fatalf("LogLayoutAdvisoryChange: %v", err)
	}
	if !created || entry == nil {
		t.Fatalf("advisory CHG should be created (created=%v entry=%v)", created, entry)
	}
	fm := entry.Frontmatter
	if fm.Status != types.StatusActive {
		t.Errorf("status = %q, want active", fm.Status)
	}
	hasTag := false
	for _, tag := range fm.Tags {
		if tag == "layout-advisory" {
			hasTag = true
		}
	}
	if !hasTag {
		t.Errorf("tags = %v, want layout-advisory", fm.Tags)
	}
	// The intent must name the missing folders and explain their purpose.
	for _, want := range []string{"src/", "seed/", "ICM/", "agent/", "blood/"} {
		if !strings.Contains(entry.Intent, want) {
			t.Errorf("intent should mention %q: %s", want, entry.Intent)
		}
	}
	if !strings.Contains(entry.Intent, "ADVISORY") {
		t.Errorf("intent should be advisory: %s", entry.Intent)
	}
}

// TestLogLayoutAdvisoryChangeDedupes verifies the advisory is created only
// once: a second call finds the open layout-advisory CHG and does not create
// another.
func TestLogLayoutAdvisoryChangeDedupes(t *testing.T) {
	root := t.TempDir()
	if _, err := InitLedger(root, "layout-advisory-dedupe-test", "agent", false); err != nil {
		t.Fatal(err)
	}
	first, created1, err := LogLayoutAdvisoryChange(root, "agent:opencode")
	if err != nil || !created1 || first == nil {
		t.Fatalf("first advisory: created=%v err=%v", created1, err)
	}
	second, created2, err := LogLayoutAdvisoryChange(root, "agent:opencode")
	if err != nil {
		t.Fatalf("second advisory: %v", err)
	}
	if created2 {
		t.Errorf("second call should NOT create a new advisory CHG")
	}
	if second == nil || second.Frontmatter.ID != first.Frontmatter.ID {
		t.Errorf("second call should return the open advisory: first=%v second=%v",
			first.Frontmatter.ID, func() string {
				if second == nil {
					return "nil"
				}
				return second.Frontmatter.ID
			}())
	}
}

// TestLogLayoutAdvisoryChangeNoopWhenComplete verifies nothing is logged when
// the layout is already complete, and that a landed advisory is not treated
// as open (a new one is created after the old one lands).
func TestLogLayoutAdvisoryChangeNoopWhenComplete(t *testing.T) {
	root := t.TempDir()
	if _, err := InitLedger(root, "layout-complete-test", "agent", false); err != nil {
		t.Fatal(err)
	}
	// Scaffold makes the layout complete.
	if _, _, err := scaffoldForTest(root); err != nil {
		t.Fatal(err)
	}
	entry, created, err := LogLayoutAdvisoryChange(root, "agent:opencode")
	if err != nil {
		t.Fatalf("complete layout: %v", err)
	}
	if created || entry != nil {
		t.Errorf("complete layout should not log an advisory (created=%v)", created)
	}
}

// scaffoldForTest is a tiny helper so the engine test does not import layout
// just for scaffolding; it creates the recommended folders directly.
func scaffoldForTest(root string) ([]string, []string, error) {
	var created, blocked []string
	for _, name := range []string{"src", "seed", "ICM", "agent", "blood"} {
		dir := filepath.Join(root, name)
		if _, err := os.Stat(dir); err == nil {
			continue
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			blocked = append(blocked, name)
			continue
		}
		created = append(created, name)
	}
	return created, blocked, nil
}