// ignore_test.go covers the v4.4 .gitignore awareness: the built-in matcher
// (no git repo needed) and AddGitignore.
package gitport

import (
	"os"
	"path/filepath"
	"testing"
)

// newTmpRoot creates a temp workspace root.
func newTmpRoot(t *testing.T) string {
	t.Helper()
	return t.TempDir()
}

// writeInto writes rel under root (creating parent dirs).
func writeInto(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestIsIgnoredPlainNames(t *testing.T) {
	root := newTmpRoot(t)
	writeInto(t, root, ".gitignore", "dist/\n*.log\n.env\n")

	cases := []struct {
		rel  string
		want bool
	}{
		{"dist/bundle.js", true},      // dir pattern, file inside
		{"dist/", true},               // dir pattern, dir itself
		{"src/dist/x.js", true},       // segment match at any depth
		{"debug.log", true},           // glob "*.log" -> basename match
		{"src/debug.log", true},       // glob at depth
		{"app.log", true},             // glob "*.log" -> basename match
		{".env", true},                // exact name
		{"config/.env", true},         // exact name at depth
		{"main.go", false},            // untouched
		{"src/main.go", false},        // untouched
		{"docs/readme.md", false},     // untouched
		{"node_modules/x.js", true},   // hardcoded ignoredDirs (segment)
	}
	for _, c := range cases {
		got := IsIgnored(root, c.rel)
		if got != c.want {
			t.Errorf("IsIgnored(%q) = %v, want %v", c.rel, got, c.want)
		}
	}
}

// TestIsIgnoredGlobs: glob patterns ("*.log") match any basename at any
// depth, and slash patterns match the full rel path.
func TestIsIgnoredGlobs(t *testing.T) {
	root := newTmpRoot(t)
	writeInto(t, root, ".gitignore", "*.log\nsrc/*.tmp\n")

	cases := []struct {
		rel  string
		want bool
	}{
		{"debug.log", true},        // basename glob at root
		{"src/debug.log", true},    // basename glob at depth
		{"src/temp.tmp", true},     // slash pattern at depth
		{"temp.tmp", false},        // slash pattern must not match at root
		{"src/notes.txt", false},   // unrelated file
	}
	for _, c := range cases {
		got := IsIgnored(root, c.rel)
		if got != c.want {
			t.Errorf("IsIgnored(%q) = %v, want %v", c.rel, got, c.want)
		}
	}
}

// TestIsIgnoredCommentAndEmpty: comment lines and blank lines are skipped.
func TestIsIgnoredCommentAndEmpty(t *testing.T) {
	root := newTmpRoot(t)
	writeInto(t, root, ".gitignore", "# comment\n\n  \ndist/\n")

	if IsIgnored(root, "#comment") {
		t.Error("comment line must not match")
	}
	if !IsIgnored(root, "dist/x") {
		t.Error("pattern after comments must still match")
	}
}

func TestIsIgnoredSubdirGitignore(t *testing.T) {
	root := newTmpRoot(t)
	writeInto(t, root, ".gitignore", "root-only/\n")
	writeInto(t, root, "src/.gitignore", "generated/\n")

	if !IsIgnored(root, "root-only/x") {
		t.Error("root .gitignore pattern not honored")
	}
	if !IsIgnored(root, "src/generated/a.ts") {
		t.Error("subdirectory .gitignore pattern not honored")
	}
	if IsIgnored(root, "generated/x") {
		t.Error("subdir pattern must not leak outside its directory")
	}
}

func TestIsIgnoredGitInfoExclude(t *testing.T) {
	root := newTmpRoot(t)
	writeInto(t, root, ".git/info/exclude", "secret.txt\n")

	if !IsIgnored(root, "secret.txt") {
		t.Error(".git/info/exclude pattern not honored")
	}
	if !IsIgnored(root, "notes/secret.txt") {
		t.Error(".git/info/exclude segment match failed")
	}
}

func TestAddGitignore(t *testing.T) {
	root := newTmpRoot(t)

	added, err := AddGitignore(root, []string{"dist/", "*.log"})
	if err != nil {
		t.Fatal(err)
	}
	if len(added) != 2 || added[0] != "dist/" || added[1] != "*.log" {
		t.Fatalf("unexpected added: %v", added)
	}
	data, _ := os.ReadFile(filepath.Join(root, ".gitignore"))
	if string(data) != "dist/\n*.log\n" {
		t.Fatalf("unexpected .gitignore content: %q", string(data))
	}

	// Idempotent: same patterns again -> nothing added, content unchanged.
	added2, err := AddGitignore(root, []string{"dist/", "*.log"})
	if err != nil {
		t.Fatal(err)
	}
	if len(added2) != 0 {
		t.Fatalf("expected idempotent add, got %v", added2)
	}
	data2, _ := os.ReadFile(filepath.Join(root, ".gitignore"))
	if string(data2) != "dist/\n*.log\n" {
		t.Fatalf("content changed on idempotent add: %q", string(data2))
	}

	// Mixed: new pattern appended after existing ones.
	added3, err := AddGitignore(root, []string{".env", "*.tmp"})
	if err != nil {
		t.Fatal(err)
	}
	if len(added3) != 2 {
		t.Fatalf("unexpected added3: %v", added3)
	}
	data3, _ := os.ReadFile(filepath.Join(root, ".gitignore"))
	if string(data3) != "dist/\n*.log\n.env\n*.tmp\n" {
		t.Fatalf("unexpected content after append: %q", string(data3))
	}
}

func TestIgnoredFileSources(t *testing.T) {
	root := newTmpRoot(t)
	writeInto(t, root, ".gitignore", "x\n")
	writeInto(t, root, "src/.gitignore", "y\n")

	sources := IgnoredFileSources(root)
	want := []string{".gitignore", "src/.gitignore"}
	if len(sources) != len(want) {
		t.Fatalf("sources = %v, want %v", sources, want)
	}
	for i, w := range want {
		if sources[i] != w {
			t.Fatalf("sources[%d] = %q, want %q", i, sources[i], w)
		}
	}
}
