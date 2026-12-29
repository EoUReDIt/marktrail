// Package cli is the Marktrail v4.9 Go CLI mirror of cli/markline.ts.
//
// Runs against the Marktrail codebase; it exercises the CLI argument parsing,
// root resolution, project registry, and ledger operations defined in
// internal/cli/cli.go and internal/projects/.
//
// To run: go test ./internal/cli/...
package cli

import (
	"os"
	"strings"
	"testing"

	"marktrail/internal/engine"
	"marktrail/internal/projects"
)

// parseCLIArgs is shared with the binary; it does not import the binary's
// parseCLIArgs to avoid circular deps.

// TestResolveRootNoDefaultFallback verifies resolveRoot no longer falls back
// to the registry default: with a default set but no explicit target and no
// MARKLINE_ROOT, it resolves to an error listing active projects instead of
// silently falling back to the cwd.
func TestResolveRootNoDefaultFallback(t *testing.T) {
	projRoot := t.TempDir()
	if _, err := engine.InitLedger(projRoot, "thedefault", "human", false); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("MARKTRAIL_HOME", home)
	t.Setenv("MARKLINE_ROOT", "")
	// Set a project pointing at projRoot (no Default field since there's no default).
	reg := &projects.Registry{Version: 1, Projects: []projects.Entry{
		{Name: "thedefault", Root: projRoot},
	}}
	if err := projects.Save(reg); err != nil {
		t.Fatal(err)
	}

	// Run from a DIFFERENT cwd (not projRoot).
	cwd := t.TempDir()
	oldWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(cwd); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(oldWd)

	pa := parseCLIArgs(nil)
	_, err = resolveRoot(pa)
	// With no default and no explicit target, resolveRoot should error
	// listing active projects, not silently fall back to the cwd.
	if err == nil {
		t.Fatal("resolveRoot should error when no project is selected and no default exists")
	}
	t.Logf("Error message: %s", err.Error())
	// The error message should list active projects and how to target one
	if !strings.Contains(strings.ToLower(err.Error()), "active projects") {
		t.Fatalf("error should list active projects, got: %s", err.Error())
	}
}

// TestActiveProjectsReport verifies the report lists projects and clarifies
// that no default project selects a target.
func TestActiveProjectsReport(t *testing.T) {
	projRoot := t.TempDir()
	if _, err := engine.InitLedger(projRoot, "listed", "human", false); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("MARKTRAIL_HOME", home)
	reg := &projects.Registry{Version: 1, Projects: []projects.Entry{
		{Name: "listed", Root: projRoot},
		{Name: "noledeg", Root: t.TempDir()},
	}}
	if err := projects.Save(reg); err != nil {
		t.Fatal(err)
	}
	report := activeProjectsReport()
	if !strings.Contains(report, "listed") || !strings.Contains(report, "noledeg") {
		t.Errorf("report should list both projects, got:\n%s", report)
	}
	// Report should clarify the default never selects a write target
	if strings.Contains(report, "never selects a write target") {
		t.Error("report should not say 'never selects a write target' — there is no default")
	}
}

// --- v4.16: the --actor human identity warning -------------------------------

// --actor human is the human developer's identity; an AI agent must not claim
// it without the user's explicit permission. Without explicit permission the
// agent should use --actor agent with its own name (claude / codex / ...).
//
// --actor human is the human developer's identity; an AI agent must not use it
// without explicit permission. Without that permission, use --actor agent with
// your own name (or claude / codex). The command continues; only a human may
// land changes (humanOnlyLand). Skipped in --json mode so machine-readable
// output stays clean.
// --- v4.19: cli-kit visual patterns (CHG-076) --------------------------------

// TestSuggestCommands verifies the "did you mean?" suggestions for unknown
// commands (cli-kit help.js pattern: Levenshtein <= 2, sorted by distance
// then name, max 3).
func TestSuggestCommands(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("MARKTRAIL_NO_COLOR", "")

	// Exact-ish typos resolve to the intended command.
	if got := suggestCommands("syn"); len(got) == 0 || got[0] != "sync" {
		t.Errorf("suggestCommands(\"syn\") = %v, want [sync ...]", got)
	}
	if got := suggestCommands("lst"); len(got) == 0 || got[0] != "list" {
		t.Errorf("suggestCommands(\"lst\") = %v, want [list ...]", got)
	}
	if got := suggestCommands("verfy"); len(got) == 0 || got[0] != "verify" {
		t.Errorf("suggestCommands(\"verfy\") = %v, want [verify ...]", got)
	}
	// A command far from everything returns no suggestions.
	if got := suggestCommands("zzzzzzzzzz"); len(got) != 0 {
		t.Errorf("suggestCommands(\"zzzzzzzzzz\") = %v, want none", got)
	}
	// At most 3 suggestions.
	if got := suggestCommands("s"); len(got) > 3 {
		t.Errorf("suggestCommands(\"s\") = %v, want at most 3", got)
	}
}

// TestLevenshtein verifies the hand-rolled edit distance (cli-kit's
// fastest-levenshtein.distance).
func TestLevenshtein(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"", "", 0},
		{"abc", "abc", 0},
		{"syn", "sync", 1},
		{"kitten", "sitting", 3},
		{"abc", "", 3},
		{"", "abc", 3},
	}
	for _, c := range cases {
		if got := levenshtein(c.a, c.b); got != c.want {
			t.Errorf("levenshtein(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

// TestCommandNamesCoversHelpCommands verifies the suggestion candidate set
// stays in sync with the commands the help screen lists (a command added to
// the help but not to commandNames would never get a suggestion).
func TestCommandNamesCoversHelpCommands(t *testing.T) {
	inHelp := map[string]bool{}
	for _, line := range helpUsageLines {
		// Lines look like "marktrail <cmd> ..."; extract the first word.
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[0] == "marktrail" {
			inHelp[fields[1]] = true
		}
	}
	known := map[string]bool{}
	for _, c := range commandNames {
		known[c] = true
	}
	for cmd := range inHelp {
		if !known[cmd] {
			t.Errorf("command %q is in the help but not in commandNames (no suggestions)", cmd)
		}
	}
}
