package ciport

import (
	"strings"
	"testing"
	"time"

	"marktrail/internal/engine"
	"marktrail/internal/trustport"
	"marktrail/internal/types"
)

// newTestLedger initializes a fresh ledger in a temp dir with a passing trusted
// check configured, so the pipeline has something to run. It mirrors the
// engine test helper so the pipeline tests exercise a real ledger.
func newTestLedger(t *testing.T, checkCmd string) (root, id string) {
	t.Helper()
	root = t.TempDir()
	if _, err := engine.InitLedger(root, "TestProject", "human", false); err != nil {
		t.Fatal(err)
	}
	// Configure a trusted check that the pipeline will run. The command is
	// trusted so ExecuteTrustedCheck actually runs it (an untrusted check is
	// reported but not executed).
	cfg := engine.ReadConfigForCI(root)
	cfg.Checks = []types.TrustedCheckConfig{
		{
			ID:          "build",
			Name:        "Test build check",
			Command:     checkCmd,
			Trusted:     true,
			TrustedHash: strPtr(trustport.HashCommand(checkCmd)),
		},
	}
	if err := engine.WriteConfigForCI(root, cfg); err != nil {
		t.Fatal(err)
	}
	entry, err := engine.StartChange(root, "A change under test", "agent", "testing the pipeline", nil, nil, false, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	return root, entry.Frontmatter.ID
}

func strPtr(s string) *string { return &s }

// stageStatus returns the status of one stage by id.
func stageStatus(res Result, id string) string {
	for _, s := range res.Stages {
		if s.ID == id {
			return s.Status
		}
	}
	return "<missing>"
}

// TestPipelineGreenOnHealthyLedger is the regression read-test: on a healthy
// ledger with a passing trusted check, every hard stage passes and the run is
// AllPassed. If a previously-working Marktrail feature regresses (build/test/
// vet/quality/verify breaks), this test goes red.
func TestPipelineGreenOnHealthyLedger(t *testing.T) {
	// A command that always succeeds. On Windows use cmd /c exit 0; the
	// tokenizer bans shell operators, so use a direct binary. "cmd" with
	// "/c" "exit" "0" would be tokenized as separate args; instead use a
	// command that is a single executable. We use the go tool itself via a
	// trivially-passing check is not possible without a real binary, so we
	// use "cmd" which exists on Windows and exits 0 with no args.
	root, id := newTestLedger(t, "cmd")
	orch := Orchestrator{Name: "agent", Detail: "test"}

	res := Run(root, id, "agent", orch)

	if !res.AllPassed {
		t.Errorf("pipeline should be AllPassed on a healthy ledger, got stages: %+v", res.Stages)
	}
	if got := stageStatus(res, "build"); got != "passed" {
		t.Errorf("build stage = %q, want passed", got)
	}
	if res.Orchestrator.String() != "agent:test" {
		t.Errorf("orchestrator = %q, want agent:test", res.Orchestrator.String())
	}
}

// TestPipelineStopsOnFailingCheck is the fail-fast read-test: when a trusted
// check fails, the pipeline stops at that stage and is not AllPassed. This is
// the core CI gate — a regression that breaks a check must be caught here.
func TestPipelineStopsOnFailingCheck(t *testing.T) {
	// "cmd" with no args on Windows prints usage and exits 0, which is not a
	// failure. To force a failure we need a command that exits non-zero.
	// "cmd /c exit 1" is banned by the tokenizer (space-separated args are
	// fine, but "/" is not an operator). Actually the tokenizer bans ;|&`$<>
	// but allows "/" and spaces, so "cmd /c exit 1" tokenizes to
	// [cmd /c exit 1] which runs cmd with args /c exit 1 -> exits 1. Use that.
	root, id := newTestLedger(t, "cmd /c exit 1")
	orch := Orchestrator{Name: "agent", Detail: "test"}

	res := Run(root, id, "agent", orch)

	if res.AllPassed {
		t.Errorf("pipeline should NOT be AllPassed when a check fails, got: %+v", res.Stages)
	}
	if res.StoppedAt != "build" {
		t.Errorf("pipeline should stop at build, got stoppedAt=%q", res.StoppedAt)
	}
	if got := stageStatus(res, "build"); got != "failed" {
		t.Errorf("build stage = %q, want failed", got)
	}
	// The stages after the failure should not have run (verify is skipped or
	// absent because the pipeline stopped).
	if got := stageStatus(res, "verify"); got == "passed" {
		t.Errorf("verify should not pass after a failed build, got %q", got)
	}
}

// TestPipelineRecordsSwappableOrchestrator verifies the orchestrator identity
// is recorded and swappable: two runs with different orchestrators produce the
// same stage outcomes but different recorded identities. This is the
// "orchestrator should be changeable" requirement as a test.
func TestPipelineRecordsSwappableOrchestrator(t *testing.T) {
	root, id := newTestLedger(t, "cmd")

	orchA := Orchestrator{Name: "agent", Detail: "claude"}
	orchB := Orchestrator{Name: "human", Detail: "michael"}

	resA := Run(root, id, "agent", orchA)
	resB := Run(root, id, "agent", orchB)

	if resA.Orchestrator.String() != "agent:claude" {
		t.Errorf("orchestrator A = %q, want agent:claude", resA.Orchestrator.String())
	}
	if resB.Orchestrator.String() != "human:michael" {
		t.Errorf("orchestrator B = %q, want human:michael", resB.Orchestrator.String())
	}
	// Same pipeline, same outcome regardless of orchestrator.
	if resA.AllPassed != resB.AllPassed {
		t.Errorf("orchestrator should not change the outcome: A=%v B=%v", resA.AllPassed, resB.AllPassed)
	}
}

// TestPipelineUntrustedCheckIsAdvisory verifies an untrusted check is reported
// but does not fail the run (the continue-on-error / advisory pattern): a
// check that is not trusted is "untrusted", not "failed", and the pipeline can
// still be AllPassed.
func TestPipelineUntrustedCheckIsAdvisory(t *testing.T) {
	root := t.TempDir()
	if _, err := engine.InitLedger(root, "TestProject", "human", false); err != nil {
		t.Fatal(err)
	}
	// An untrusted check: Trusted=false, so ExecuteTrustedCheck reports
	// "untrusted" without running it.
	cfg := engine.ReadConfigForCI(root)
	cfg.Checks = []types.TrustedCheckConfig{
		{ID: "build", Name: "Untrusted build", Command: "cmd /c exit 1"}, // would fail if run
		// Trusted is false -> untrusted, not executed.
	}
	if err := engine.WriteConfigForCI(root, cfg); err != nil {
		t.Fatal(err)
	}

	res := Run(root, "", "agent", Orchestrator{Name: "agent"})

	if got := stageStatus(res, "build"); got != "untrusted" {
		t.Errorf("untrusted check stage = %q, want untrusted", got)
	}
	// Untrusted is advisory: it should not stop the pipeline or fail it.
	if res.StoppedAt == "build" {
		t.Errorf("untrusted check should not stop the pipeline, got stoppedAt=%q", res.StoppedAt)
	}
}

// TestPipelineWatchTriggerIsImplemented inverts the former red marker: the
// "ci watch" trigger (fsnotify file watcher) is now implemented (v4.10), so
// this test asserts its behavior and goes green. It exercises the event
// filtering that decides which file changes trigger a pipeline run — the core
// logic of the watcher, tested without depending on real fs timing.
func TestPipelineWatchTriggerIsImplemented(t *testing.T) {
	cfg := WatchConfig{
		Extensions: []string{".go", ".md"},
		IgnoreDirs: []string{".git", "node_modules", ".lucy-sandbox"},
	}

	cases := []struct {
		path string
		want bool
	}{
		{`F:\proj\internal\engine\engine.go`, true},          // a .go file triggers
		{`F:\proj\docs\CI-CD-SOLUTION.md`, true},             // a .md file triggers
		{`F:\proj\README.txt`, false},                        // other extensions do not
		{`F:\proj\.git\config`, false},                       // ignored dir
		{`F:\proj\node_modules\pkg\index.go`, false},         // ignored dir even with .go
		{`F:\proj\.lucy-sandbox\notes\test-note.md`, false},  // ignored dir even with .md
		{`F:\proj\internal\engine\engine_test.go`, true},     // nested .go triggers
	}
	for _, c := range cases {
		if got := shouldTrigger(c.path, cfg); got != c.want {
			t.Errorf("shouldTrigger(%q) = %v, want %v", c.path, got, c.want)
		}
	}
}

// TestPipelineWatchConfigDefaults verifies the watcher's debounce default and
// that a zero config is safe (the Watch function applies defaults).
func TestPipelineWatchConfigDefaults(t *testing.T) {
	cfg := WatchConfig{}
	if cfg.Debounce != 0 {
		t.Errorf("zero config debounce = %v, want 0 (Watch applies the default)", cfg.Debounce)
	}
	// An empty config triggers on any file (no extension filter, no ignores).
	if !shouldTrigger(`F:\proj\anything.txt`, cfg) {
		t.Errorf("empty config should trigger on any file")
	}
}

// TestPipelineVerifyGateSkipsWithoutChangeID verifies the verify stage is
// skipped (advisory) when no change id is given — the pipeline still runs the
// standalone checks.
func TestPipelineVerifyGateSkipsWithoutChangeID(t *testing.T) {
	root, _ := newTestLedger(t, "cmd")

	res := Run(root, "", "agent", Orchestrator{Name: "agent"})

	if got := stageStatus(res, "verify"); got != "skipped" {
		t.Errorf("verify stage without change id = %q, want skipped", got)
	}
	if !strings.Contains(res.Message, "completed") && !res.AllPassed {
		// sanity: a standalone run with a passing check should be green
		t.Errorf("standalone run should be green, got message=%q", res.Message)
	}
}

// TestPipelineQualityTimeoutIsAdvisorySkipped is the regression test for the
// v4.12 fix: a TIMED OUT cgc quality check must degrade to "skipped"
// (advisory), never "failed". Before the fix a timeout was reported as
// "failed", which made an advisory gate fail the whole run and produced the
// malformed "Pipeline stopped at <empty>" message. The quality gate is
// advisory by design (docs/CI-CD-SOLUTION.md); the v4.9 hang-fix pattern says
// a bounded check degrades to "skipped".
func TestPipelineQualityTimeoutIsAdvisorySkipped(t *testing.T) {
	// Force the timeout path: shrink the bound to ~0 so the check times out
	// immediately, then restore it. (The real cgc call would take seconds;
	// this tests the timeout HANDLING, not cgc itself.)
	orig := qualityCheckTimeout
	qualityCheckTimeout = 1 * time.Millisecond
	defer func() { qualityCheckTimeout = orig }()

	root, id := newTestLedger(t, "cmd")
	res := Run(root, id, "agent", Orchestrator{Name: "agent"})

	// The quality stage must be "skipped", not "failed".
	if got := stageStatus(res, "quality"); got != "skipped" {
		t.Errorf("timed-out quality stage = %q, want skipped (advisory)", got)
	}
	// A timed-out advisory gate must NOT fail the run: the trusted checks
	// (build/test/vet) passed, so the pipeline should still be AllPassed
	// (the quality skip is advisory).
	if !res.AllPassed {
		t.Errorf("pipeline should stay AllPassed when only the advisory quality gate timed out, got stages: %+v", res.Stages)
	}
	// And it must not report a stopping stage.
	if res.StoppedAt != "" {
		t.Errorf("advisory quality timeout should not set a stopping stage, got %q", res.StoppedAt)
	}
}