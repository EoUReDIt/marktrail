package layout

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheckFreshFolderMissing(t *testing.T) {
	root := t.TempDir()
	st := Check(root)
	if st.OK {
		t.Errorf("empty folder should not be OK")
	}
	if len(st.Missing) != 5 {
		t.Errorf("missing = %v, want [src seed ICM agent blood]", st.Missing)
	}
	if st.HasSrc || st.HasSeed || st.HasICM || st.HasAgent || st.HasBlood {
		t.Errorf("has flags wrong: %+v", st)
	}
}

func TestCheckComplete(t *testing.T) {
	root := t.TempDir()
	for _, d := range RecommendedFolders {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	st := Check(root)
	if !st.OK {
		t.Errorf("complete layout should be OK, missing=%v", st.Missing)
	}
	if len(st.Missing) != 0 {
		t.Errorf("missing = %v, want none", st.Missing)
	}
	if !st.HasAgent || !st.HasBlood {
		t.Errorf("agent/blood flags should be true: %+v", st)
	}
}

func TestCheckRecommendedNotCountedAsOther(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"src", "seed", "icm", "agent", "blood"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	st := Check(root)
	if len(st.OtherTopDirs) != 0 {
		t.Errorf("otherTopDirs = %v, want none (recommended folders are not other)", st.OtherTopDirs)
	}
	if !st.OK || !st.HasICM || !st.HasAgent || !st.HasBlood {
		t.Errorf("lowercase icm + agent + blood should be recognized: %+v", st)
	}
}

func TestCheckHelpersDetected(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "seed"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".venv"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	st := Check(root)
	if len(st.Helpers) != 2 {
		t.Errorf("helpers = %v, want [.venv node_modules]", st.Helpers)
	}
	if len(st.OtherTopDirs) != 0 {
		t.Errorf("otherTopDirs = %v, want none", st.OtherTopDirs)
	}
}

func TestScaffoldCreatesMissing(t *testing.T) {
	root := t.TempDir()
	created, blocked, err := Scaffold(root)
	if err != nil {
		t.Fatalf("scaffold: %v", err)
	}
	if len(created) != len(RecommendedFolders) {
		t.Errorf("created = %v, want %v", created, RecommendedFolders)
	}
	if len(blocked) != 0 {
		t.Errorf("blocked = %v, want none", blocked)
	}
	st := Check(root)
	if !st.OK {
		t.Errorf("after scaffold, layout should be OK")
	}
	// README files should exist
	for _, name := range RecommendedFolders {
		readme := filepath.Join(root, name, "README.md")
		if _, err := os.Stat(readme); err != nil {
			t.Errorf("README.md in %s/ missing: %v", name, err)
		}
	}
}

func TestScaffoldIdempotent(t *testing.T) {
	root := t.TempDir()
	// First scaffold
	created1, _, err := Scaffold(root)
	if err != nil {
		t.Fatalf("first scaffold: %v", err)
	}
	if len(created1) != len(RecommendedFolders) {
		t.Fatalf("first scaffold created = %v, want %d", created1, len(RecommendedFolders))
	}
	// Second scaffold should create nothing
	created2, blocked, err := Scaffold(root)
	if err != nil {
		t.Fatalf("second scaffold: %v", err)
	}
	if len(created2) != 0 {
		t.Errorf("second scaffold created = %v, want none", created2)
	}
	if len(blocked) != 0 {
		t.Errorf("blocked = %v, want none", blocked)
	}
}

// TestEnsureMessageFolderCreates verifies the per-project message folder
// (v4.14) is created under the project root when missing.
func TestEnsureMessageFolderCreates(t *testing.T) {
	root := t.TempDir()
	dir, created, err := EnsureMessageFolder(root)
	if err != nil {
		t.Fatalf("EnsureMessageFolder: %v", err)
	}
	if !created {
		t.Errorf("created = false, want true")
	}
	if dir != filepath.Join(root, "messages") {
		t.Errorf("dir = %q, want <root>/messages", dir)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Errorf("folder not created: %v", err)
	}
	// Idempotent: a second call reuses the folder.
	dir2, created2, err := EnsureMessageFolder(root)
	if err != nil {
		t.Fatalf("second call: %v", err)
	}
	if created2 {
		t.Errorf("created = true on second call, want false")
	}
	if dir2 != dir {
		t.Errorf("second dir = %q, want %q", dir2, dir)
	}
}

// TestMessageFolderPathReports verifies the path helper does not create the
// folder (read-only).
func TestMessageFolderPathReports(t *testing.T) {
	root := t.TempDir()
	p := MessageFolderPath(root)
	if p != filepath.Join(root, "messages") {
		t.Errorf("MessageFolderPath = %q, want <root>/messages", p)
	}
	if _, err := os.Stat(p); err == nil {
		t.Errorf("MessageFolderPath created the folder (want read-only)")
	}
}

func TestSuggestionText(t *testing.T) {
	st := FolderStatus{Missing: []string{"src", "seed", "ICM", "agent", "blood"}}
	s := st.Suggestion()
	if s == "" {
		t.Errorf("suggestion should not be empty")
	}
	for _, name := range []string{"src/", "seed/", "ICM/", "agent/", "blood/"} {
		if !contains(s, name) {
			t.Errorf("suggestion should mention %s: %s", name, s)
		}
	}
	if !contains(s, "blood check") || !contains(s, "blood test") {
		t.Errorf("suggestion should instruct Blood proof: %s", s)
	}
	st.OK = true
	s = st.Suggestion()
	if !contains(s, "Layout OK") || !contains(s, "blood/") {
		t.Errorf("OK suggestion wrong: %s", s)
	}
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > 0 && containsHelper(s, substr))
}

func containsHelper(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}
