package ciport

import (
	"strings"
	"testing"

	"marktrail/internal/engine"
	"marktrail/internal/trustport"
	"marktrail/internal/types"
)

// This file is the FULL end-to-end test of the Marktrail mini CI/CD pipeline,
// written against the current code (v4.10) using the cgc code context pulled
// via "marktrail code context". It exercises the complete lifecycle:
//
//	start a change  →  sync  →  run the pipeline (build/test/vet/quality/verify)
//	  →  the human review gate (humanOnlyLand)  →  land
//
// and asserts the pipeline gates correctly at every step. This is the
// "implement based on the passed changes" test: it verifies the CI/CD feature
// works as a whole, not just in isolation.

// fullTestLedger creates a fresh ledger with a passing trusted check and opens
// a change, returning the root, the entry id, and the configured check id.
func fullTestLedger(t *testing.T) (root, id string) {
	t.Helper()
	root = t.TempDir()
	if _, err := engine.InitLedger(root, "FullTestProject", "human", false); err != nil {
		t.Fatal(err)
	}
	// A passing trusted check (cmd with no args exits 0 on Windows).
	cfg := engine.ReadConfigForCI(root)
	cfg.Checks = []types.TrustedCheckConfig{
		{
			ID:          "build",
			Name:        "Passing check",
			Command:     "cmd",
			Trusted:     true,
			TrustedHash: strPtr(trustport.HashCommand("cmd")),
		},
	}
	if err := engine.WriteConfigForCI(root, cfg); err != nil {
		t.Fatal(err)
	}
	entry, err := engine.StartChange(root, "Full CI/CD lifecycle test", "agent", "testing the whole pipeline", nil, nil, false, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	return root, entry.Frontmatter.ID
}

// TestFullPipelineLifecycle is the full end-to-end test: it runs the complete
// CI/CD lifecycle on a healthy ledger and asserts every stage behaves.
func TestFullPipelineLifecycle(t *testing.T) {
	root, id := fullTestLedger(t)
	orch := Orchestrator{Name: "agent", Detail: "full-test"}

	// 1. The pipeline runs green on a healthy ledger with a change id.
	res := Run(root, id, "agent", orch)
	if !res.AllPassed {
		t.Fatalf("full lifecycle: pipeline should pass, got stages: %+v", res.Stages)
	}
	// The verify stage ran (change id present) and passed.
	if got := stageStatus(res, "verify"); got != "passed" {
		t.Errorf("verify stage = %q, want passed", got)
	}
	// The orchestrator is recorded.
	if res.Orchestrator.String() != "agent:full-test" {
		t.Errorf("orchestrator = %q, want agent:full-test", res.Orchestrator.String())
	}
	// Every expected stage is present, in order. v4.19 adds the Blood
	// pseudocode proof stage between quality and verify (skipped-advisory
	// when the external tool or blood/ pseudocode is absent).
	wantStages := []string{"build", "test", "vet", "quality", "pseudocode", "verify"}
	if len(res.Stages) != len(wantStages) {
		t.Fatalf("stage count = %d, want %d", len(res.Stages), len(wantStages))
	}
	for i, want := range wantStages {
		if res.Stages[i].ID != want {
			t.Errorf("stage %d = %q, want %q", i, res.Stages[i].ID, want)
		}
	}
}

// TestFullPipelineGateBlocksAgentLands verifies the human review gate: the
// pipeline prepares and gates, but an agent cannot land — only a human can.
// This is the CI/CD approval gate (docs/CI-CD-SOLUTION.md §2.3).
func TestFullPipelineGateBlocksAgentLands(t *testing.T) {
	root, id := fullTestLedger(t)

	// The pipeline passes (all stages green), but landing is still gated.
	res := Run(root, id, "agent", Orchestrator{Name: "agent"})
	if !res.AllPassed {
		t.Fatalf("pipeline should pass before the land gate, got: %+v", res.Stages)
	}

	// An agent land is refused (humanOnlyLand).
	if _, err := engine.LandChange(root, id, "agent"); err == nil {
		t.Fatal("agent land should be refused when humanOnlyLand is on")
	} else if !strings.Contains(err.Error(), "humanOnlyLand") {
		t.Errorf("refusal should name the guardrail, got: %v", err)
	}

	// A human land succeeds (the approval gate opens for the human).
	landed, err := engine.LandChange(root, id, "human")
	if err != nil {
		t.Fatalf("human land should succeed: %v", err)
	}
	if landed.Entry.Frontmatter.Status != types.StatusLanded {
		t.Errorf("status = %q, want landed", landed.Entry.Frontmatter.Status)
	}
}

// TestFullPipelineStopsAndReports verifies that when a stage fails, the
// pipeline stops, reports where, and does not run later stages. This is the
// fail-fast CI gate.
func TestFullPipelineStopsAndReports(t *testing.T) {
	root := t.TempDir()
	if _, err := engine.InitLedger(root, "FailProject", "human", false); err != nil {
		t.Fatal(err)
	}
	// A failing trusted check.
	cfg := engine.ReadConfigForCI(root)
	cfg.Checks = []types.TrustedCheckConfig{
		{
			ID:          "build",
			Name:        "Failing check",
			Command:     "cmd /c exit 1",
			Trusted:     true,
			TrustedHash: strPtr(trustport.HashCommand("cmd /c exit 1")),
		},
	}
	if err := engine.WriteConfigForCI(root, cfg); err != nil {
		t.Fatal(err)
	}

	res := Run(root, "", "agent", Orchestrator{Name: "agent"})
	if res.AllPassed {
		t.Fatal("pipeline should not pass when a check fails")
	}
	if res.StoppedAt != "build" {
		t.Errorf("stoppedAt = %q, want build", res.StoppedAt)
	}
	// The message names the failing stage.
	if !strings.Contains(res.Message, "build") {
		t.Errorf("message should name the failing stage, got: %q", res.Message)
	}
	// Later stages did not run to completion.
	if got := stageStatus(res, "verify"); got == "passed" {
		t.Errorf("verify should not pass after a failed build, got %q", got)
	}
}

// TestFullPipelineOrchestratorSwappable verifies the orchestrator can be any
// identity and the pipeline outcome is unchanged — the "changeable
// orchestrator" requirement as a full-lifecycle assertion.
func TestFullPipelineOrchestratorSwappable(t *testing.T) {
	root, id := fullTestLedger(t)

	identities := []Orchestrator{
		{Name: "agent", Detail: "claude"},
		{Name: "agent", Detail: "codex"},
		{Name: "human", Detail: "michael"},
		{Name: "tool", Detail: "watchexec"},
	}
	var firstAllPassed bool
	for i, orch := range identities {
		res := Run(root, id, "agent", orch)
		if i == 0 {
			firstAllPassed = res.AllPassed
		} else if res.AllPassed != firstAllPassed {
			t.Errorf("orchestrator %s changed the outcome (%v vs %v)", orch.String(), res.AllPassed, firstAllPassed)
		}
		if res.Orchestrator.String() != orch.String() {
			t.Errorf("orchestrator not recorded: got %q, want %q", res.Orchestrator.String(), orch.String())
		}
	}
}

// TestFullPipelineQualityGateAdvisory verifies the cgc quality gate is
// advisory: with a change id but no real code graph, the quality stage is
// skipped or reported, but never fails the run (the trusted checks remain the
// authority). This matches the v4.9 design.
func TestFullPipelineQualityGateAdvisory(t *testing.T) {
	root, id := fullTestLedger(t)

	res := Run(root, id, "agent", Orchestrator{Name: "agent"})

	// Find the quality stage.
	var quality Stage
	found := false
	for _, s := range res.Stages {
		if s.ID == "quality" {
			quality = s
			found = true
		}
	}
	if !found {
		t.Fatal("quality stage missing")
	}
	// The quality stage is advisory: it must never be the reason the pipeline
	// stops (StoppedAt must not be "quality" when the build passed).
	if res.StoppedAt == "quality" && stageStatus(res, "build") == "passed" {
		t.Errorf("quality gate should be advisory, but it stopped the pipeline after a passing build (quality status=%q)", quality.Status)
	}
}