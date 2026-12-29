package bloodport

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"marktrail/internal/types"
)

func TestIsAgentActor(t *testing.T) {
	if IsAgentActor(types.ActorHuman) {
		t.Errorf("human should not be an agent actor")
	}
	if !IsAgentActor(types.ActorAgent) {
		t.Errorf("agent should be an agent actor")
	}
	if !IsAgentActor("agent:opencode") {
		t.Errorf("qualified agent should be an agent actor")
	}
	if !IsAgentActor(types.ActorClaude) {
		t.Errorf("claude should be an agent actor")
	}
	if !IsAgentActor("") {
		t.Errorf("empty actor defaults to agent, should be an agent actor")
	}
}

func TestAgentGuidanceMentionsProof(t *testing.T) {
	g := AgentGuidance()
	for _, want := range []string{"blood check", "blood test", "blood/", SourceURL} {
		if !strings.Contains(g, want) {
			t.Errorf("guidance should mention %q: %s", want, g)
		}
	}
}

func TestFilesEmpty(t *testing.T) {
	root := t.TempDir()
	if got := Files(root); len(got) != 0 {
		t.Errorf("Files without blood/ folder = %v, want none", got)
	}
}

func TestFilesListsBloodFiles(t *testing.T) {
	root := t.TempDir()
	dir := FolderPath(root)
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{
		filepath.Join(dir, "design.blood"),
		filepath.Join(dir, "sub", "helpers.blood"),
		filepath.Join(dir, "notes.txt"),
	} {
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := Files(root)
	want := []string{"blood/design.blood", "blood/sub/helpers.blood"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("Files = %v, want %v", got, want)
	}
}

func TestProofSkippedWhenToolMissing(t *testing.T) {
	root := t.TempDir()
	// Clear PATH so `blood` cannot be found; restore afterwards.
	old := os.Getenv("PATH")
	t.Setenv("PATH", t.TempDir())
	defer os.Setenv("PATH", old)

	proof := Proof(root)
	if proof.Status != "skipped" {
		t.Errorf("status = %q, want skipped (blood not installed)", proof.Status)
	}
	if proof.Passed {
		t.Errorf("skipped proof must not pass")
	}
	if !strings.Contains(proof.Message, "not installed") && !strings.Contains(proof.Message, SourceURL) {
		t.Errorf("message should explain the missing tool: %s", proof.Message)
	}
}

func TestPipelineStages(t *testing.T) {
	stages := Pipeline("root", ProofResult{Status: "passed", Passed: true, Message: "ok"})
	if len(stages) != 3 {
		t.Fatalf("stages = %d, want 3", len(stages))
	}
	if stages[0].Status != "implemented" {
		t.Errorf("pseudocode stage = %q, want implemented", stages[0].Status)
	}
	// v4.19: the grammar engine (bloodgraph + blood export) is implemented.
	if stages[1].Status != "implemented" || stages[1].Pending {
		t.Errorf("grammar engine stage must be implemented: %+v", stages[1])
	}
	if !strings.Contains(stages[1].Detail, "bloodgraph") || !strings.Contains(stages[1].Detail, "blood export") {
		t.Errorf("grammar engine detail should name both features: %q", stages[1].Detail)
	}
	if !stages[2].Pending || stages[2].Status != "blocked" {
		t.Errorf("release build stage must be blocked: %+v", stages[2])
	}
	// A failed/skipped proof leaves the pseudocode stage pending, not done.
	stages = Pipeline("root", ProofResult{Status: "skipped", Message: "no tool"})
	if stages[0].Status != "pending" {
		t.Errorf("unproven pseudocode stage = %q, want pending", stages[0].Status)
	}
}

// TestProofRunsBloodCommands uses a fake `blood` CLI on PATH to exercise the
// full proof path without the real (external) compiler. It skips on platforms
// where the fake executable cannot be launched.
func TestProofRunsBloodCommands(t *testing.T) {
	if runtime.GOOS == "windows" {
		// A .bat/.cmd stub is invoked through cmd.exe; PATHEXT handling makes
		// this brittle enough that the real-world path is covered by
		// TestProofSkippedWhenToolMissing and manual smoke instead.
		t.Skip("fake blood CLI stub is POSIX-only")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nexit 0\n"
	p := filepath.Join(bin, "blood")
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	old := os.Getenv("PATH")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+old)

	root := t.TempDir()
	if err := os.MkdirAll(FolderPath(root), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(FolderPath(root), "design.blood"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	proof := Proof(root)
	if proof.Status != "passed" || !proof.Passed {
		t.Fatalf("proof = %+v, want passed", proof)
	}
	if len(proof.Steps) != 2 {
		t.Errorf("steps = %d, want 2 (check + test)", len(proof.Steps))
	}
	if !proof.CheckPassed || !proof.TestsPassed {
		t.Errorf("check/test not both passed: %+v", proof)
	}
}