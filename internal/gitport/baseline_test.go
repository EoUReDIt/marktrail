package gitport

import (
	"os"
	"path/filepath"
	"testing"
)

func TestChangeDiffWithoutGit(t *testing.T) {
	root := t.TempDir()
	if IsGitRepository(root) {
		t.Skip("temp dir is inside a git repository")
	}
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("keep.txt", "same")
	write("edit.txt", "one\ntwo")
	write("gone.txt", "bye")
	if err := WriteBaseline(root, "CHG-001"); err != nil {
		t.Fatal(err)
	}
	if d := CollectChangeDiff(root, "CHG-001", "", nil); len(d.Files) != 0 {
		t.Fatalf("untouched workspace recorded %+v", d.Files)
	}

	write("edit.txt", "one\ntwo\nthree")
	write("new.txt", "hi")
	if err := os.Remove(filepath.Join(root, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	d := CollectChangeDiff(root, "CHG-001", "", nil)
	// A second sync, fed its own result, must report the same files.
	d = CollectChangeDiff(root, "CHG-001", "", d.Files)

	got := map[string]string{}
	for _, f := range d.Files {
		got[f.Path] = f.Status
	}
	want := map[string]string{"edit.txt": "modified", "gone.txt": "deleted", "new.txt": "added"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for path, status := range want {
		if got[path] != status {
			t.Fatalf("%s: got %q, want %q", path, got[path], status)
		}
	}
}
