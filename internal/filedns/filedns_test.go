package filedns

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setup(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("MARKTRAIL_HOME", home)
	return home
}

func TestAddResolveRemove(t *testing.T) {
	setup(t)
	if _, err := Add("blood", `C:\tools\blood\blood.exe`, "tool", "the Blood CLI"); err != nil {
		t.Fatal(err)
	}
	p, kind, err := Resolve("blood")
	if err != nil {
		t.Fatal(err)
	}
	if kind != "tool" {
		t.Errorf("kind = %q, want tool", kind)
	}
	if !strings.HasSuffix(p, "blood.exe") {
		t.Errorf("path = %q, want it to end with blood.exe", p)
	}
	// @ prefix resolves the same.
	p2, _, err := Resolve("@blood")
	if err != nil || p2 != p {
		t.Errorf("Resolve(@blood) = (%q, %v), want same as Resolve(blood)", p2, err)
	}
	// Remove.
	if _, err := Remove("blood"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Resolve("blood"); err == nil {
		t.Error("Resolve after Remove should fail")
	}
}

func TestResolvePath(t *testing.T) {
	setup(t)
	dir := t.TempDir()
	if _, err := Add("proj", dir, "dir", ""); err != nil {
		t.Fatal(err)
	}
	// @proj/relative resolves under the name's path.
	got, err := ResolvePath("@proj/sub/file.txt")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "sub", "file.txt")
	if got != want {
		t.Errorf("ResolvePath(@proj/sub/file.txt) = %q, want %q", got, want)
	}
	// A plain path passes through (absolute-ified).
	plain, err := ResolvePath("relative/path.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(plain) {
		t.Errorf("plain path should be absolute: %q", plain)
	}
	// Unknown name errors with a hint.
	if _, err := ResolvePath("@nope/x"); err == nil {
		t.Error("ResolvePath(@nope/x) should fail")
	}
}

func TestResolveDidYouMean(t *testing.T) {
	setup(t)
	if _, err := Add("marktrail", t.TempDir(), "dir", ""); err != nil {
		t.Fatal(err)
	}
	// A near-miss (distance 1) should suggest the real name. (Names are
	// lowercased on resolve, so a case typo would vanish — use a character
	// typo instead.)
	_, _, err := Resolve("marktral") // missing 'i' — distance 1
	if err == nil {
		t.Fatal("Resolve(near-miss) should fail")
	}
	if !strings.Contains(err.Error(), "marktrail") {
		t.Errorf("error should suggest 'marktrail': %v", err)
	}
	// An exact name resolves.
	if _, _, err := Resolve("marktrail"); err != nil {
		t.Errorf("Resolve(exact) should succeed: %v", err)
	}
}

func TestInvalidName(t *testing.T) {
	setup(t)
	for _, bad := range []string{"", "Bad Name", "a/b", strings.Repeat("x", 65)} {
		if _, err := Add(bad, t.TempDir(), "file", ""); err == nil {
			t.Errorf("Add(%q) should be rejected", bad)
		}
	}
}

func TestSyncReportsStale(t *testing.T) {
	setup(t)
	dir := t.TempDir()
	if _, err := Add("gone", filepath.Join(dir, "missing"), "file", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := Add("here", dir, "dir", ""); err != nil {
		t.Fatal(err)
	}
	_, stale, err := Sync(map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	if len(stale) != 1 || stale[0] != "gone" {
		t.Errorf("stale = %v, want [gone]", stale)
	}
}

func TestSyncRefreshesProjectEntries(t *testing.T) {
	setup(t)
	old := t.TempDir()
	newRoot := t.TempDir()
	if _, err := Add("proj", old, "project", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Sync(map[string]string{"proj": newRoot}); err != nil {
		t.Fatal(err)
	}
	p, kind, err := Resolve("proj")
	if err != nil {
		t.Fatal(err)
	}
	if kind != "project" {
		t.Errorf("kind = %q, want project", kind)
	}
	if p != newRoot {
		t.Errorf("path = %q, want the refreshed root %q", p, newRoot)
	}
}

func TestAdoptCoreTable(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MARKTRAIL_HOME", home)
	// No user table yet → adopt is a no-op.
	if _, copied, err := AdoptCoreTable(); err != nil || copied {
		t.Errorf("AdoptCoreTable with no user table = (copied=%v, err=%v), want (false, nil)", copied, err)
	}
	// Create a user table, then adopt copies it to the core.
	userDir := filepath.Join(home, "marktrail")
	if err := os.MkdirAll(userDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Add("x", home, "dir", ""); err != nil {
		t.Fatal(err)
	}
	// The table was written to the core (since core didn't exist, Save picked
	// core). Verify the core path now exists and adopt is a no-op.
	core, _ := CoreTablePath()
	if _, err := os.Stat(core); err != nil {
		t.Fatalf("core table missing: %v", err)
	}
	if _, copied, err := AdoptCoreTable(); err != nil || copied {
		t.Errorf("AdoptCoreTable with core present = (copied=%v, err=%v), want (false, nil)", copied, err)
	}
}

func TestGuideMentionsResolve(t *testing.T) {
	g := Guide()
	for _, want := range []string{"marktrail dns resolve", "@name", "advisory"} {
		if !strings.Contains(g, want) {
			t.Errorf("guide should mention %q: %s", want, g)
		}
	}
}