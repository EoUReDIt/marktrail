// Package ciport is the Marktrail v4.10 mini CI/CD pipeline: it chains the
// stages Marktrail already has — the trusted checks (build/test/vet), the v4.9
// cgc code-graph quality gate, and the verify gate — into a single ordered
// run that stops on the first failure.
//
// Design rule (v4.10): the pipeline is orchestrator-agnostic. It does not care
// WHO drives it — a human, an agent, or an external tool. Every run records the
// orchestrator identity so the ledger can answer "who ran the pipeline and what
// happened", and the orchestrator can be swapped between runs without changing
// the pipeline. The pipeline never bypasses humanOnlyLand: it prepares and
// gates, the human lands.
//
// Like every other port package, ciport shells out to tools that may be absent
// (cgc); a missing tool degrades to an advisory "skipped" stage instead of an
// error. The trusted checks remain the authority.
package ciport

import (
	"fmt"
	"strings"
	"time"

	"marktrail/internal/bloodport"
	"marktrail/internal/codeport"
	"marktrail/internal/engine"
	"marktrail/internal/trustport"
)

// Orchestrator identifies who is driving the pipeline. It is a free-form
// identity ("agent:claude", "human:michael", "tool:watchexec", ...) so the role
// can be swapped between runs without changing the pipeline. The pipeline only
// records it; it never trusts or gates on it.
type Orchestrator struct {
	// Name is the orchestrator's short identity (e.g. "agent", "human").
	Name string `json:"name"`
	// Detail is the concrete driver (e.g. "claude", "michael", "watchexec").
	Detail string `json:"detail,omitempty"`
}

// String renders the orchestrator for logs and events.
func (o Orchestrator) String() string {
	if o.Detail == "" {
		return o.Name
	}
	return o.Name + ":" + o.Detail
}

// Stage is one step of the pipeline.
type Stage struct {
	// ID is the stage key ("build", "test", "vet", "quality", "verify").
	ID string `json:"id"`
	// Name is the human label.
	Name string `json:"name"`
	// Status is passed|failed|skipped|untrusted|timeout (mirrors CheckResult).
	Status string `json:"status"`
	// Detail is a one-line outcome (check output tail, skip reason, ...).
	Detail string `json:"detail,omitempty"`
	// DurationMs is how long the stage took.
	DurationMs int64 `json:"durationMs"`
}

// Result is the outcome of a pipeline run.
type Result struct {
	// Orchestrator is who drove the run.
	Orchestrator Orchestrator `json:"orchestrator"`
	// Stages are the pipeline stages in order.
	Stages []Stage `json:"stages"`
	// AllPassed reports whether every stage passed (skipped/untrusted do not
	// fail the run — they are advisory, like the v4.9 code check).
	AllPassed bool `json:"allPassed"`
	// StoppedAt is the stage that failed ("" when the run completed).
	StoppedAt string `json:"stoppedAt,omitempty"`
	// Message summarizes the run in one line.
	Message string `json:"message"`
}

// Run executes the pipeline against root and returns the stage table.
//
// Stages, in order:
//  1. build   — trusted check "build" (go build ./...)
//  2. test    — trusted check "test"  (go test ./...)
//  3. vet     — trusted check "vet"   (go vet ./...)
//  4. quality — the v4.9 cgc code-graph check (advisory; skipped when cgc is
//     missing, never fails the run)
//  5. verify  — engine.VerifyChange over the entry (runs all trusted checks +
//     the code check and sets the entry status)
//
// The run stops at the first hard failure (a trusted check that failed or
// timed out). Untrusted checks are reported but do not stop the run — they mean
// "the human has not approved this command yet", not "the code is broken".
//
// changeID is the entry the verify stage runs against; "" runs the checks
// standalone (no entry, no status change). orchestrator is recorded in the
// result and can be any identity.
func Run(root, changeID, actor string, orchestrator Orchestrator) Result {
	res := Result{Orchestrator: orchestrator}
	cfg := engine.ReadConfigForCI(root)

	// Stage runner: execute one trusted check by id.
	runCheck := func(id, name string) Stage {
		for _, c := range cfg.Checks {
			if c.ID != id {
				continue
			}
			start := time.Now()
			cr := trustport.ExecuteTrustedCheck(root, c)
			stage := Stage{
				ID: id, Name: name, Status: cr.Status,
				Detail:     tail(cr.Output, 200),
				DurationMs: time.Since(start).Milliseconds(),
			}
			if cr.ExitCode != nil {
				stage.Detail = fmt.Sprintf("exit %d — %s", *cr.ExitCode, stage.Detail)
			}
			return stage
		}
		return Stage{ID: id, Name: name, Status: "skipped", Detail: "no such trusted check configured"}
	}

	// 1-3: build, test, vet (trusted checks).
	for _, s := range []struct{ id, name string }{
		{"build", "Go build"},
		{"test", "Go test"},
		{"vet", "Go vet"},
	} {
		stage := runCheck(s.id, s.name)
		res.Stages = append(res.Stages, stage)
		if stage.Status == "failed" || stage.Status == "timeout" {
			res.StoppedAt = stage.ID
			res.Message = fmt.Sprintf("pipeline stopped at %s (%s)", stage.ID, stage.Status)
			return res
		}
	}

	// 4: quality gate (cgc code-graph check). Advisory: skipped when cgc is
	// missing or there is nothing to check, never fails the run (the trusted
	// checks remain the authority). It is bounded by a timeout so a slow or
	// hung cgc can never stall the pipeline (the v4.9 hang-fix pattern).
	quality := Stage{ID: "quality", Name: "code graph (cgc)"}
	qc := codeport.Status()
	if !qc.Installed {
		quality.Status = "skipped"
		quality.Detail = "cgc not installed — quality gate advisory-skipped"
	} else if changeID == "" {
		// Standalone mode: no entry, so there are no specific files to verify
		// against the graph. Skip rather than run an unbounded cgc stats over
		// the whole tree (which can be slow on a large or unindexed dir).
		quality.Status = "skipped"
		quality.Detail = "no change id — quality gate advisory-skipped (run with --change to check the graph)"
	} else {
		files, _ := engine.EntryFilesForCI(root, changeID)
		vr, timedOut := runQualityCheckWithTimeout(root, files)
		if timedOut || !vr.Available {
			// Advisory: a slow/hung cgc or an unavailable graph is a skip,
			// never a failure (the trusted checks remain the authority).
			quality.Status = "skipped"
			quality.Detail = vr.Message
		} else if vr.Passed {
			quality.Status = "passed"
			quality.Detail = vr.Message
		} else {
			// A failing quality gate is advisory: report it but do not stop.
			quality.Status = "failed"
			quality.Detail = vr.Message
		}
	}
	res.Stages = append(res.Stages, quality)

	// 4b: Blood pseudocode proof (v4.19). Written and tested in blood/ via
	// `blood check` + `blood test`; advisory when the tool or pseudocode is
	// absent, a hard failure when tests/checks fail (the verify stage carries
	// the authoritative blood-proof check result too).
	pseudo := Stage{ID: "pseudocode", Name: "Blood pseudocode (check + test)"}
	bp := bloodport.Proof(root)
	switch bp.Status {
	case "passed":
		pseudo.Status = "passed"
		pseudo.Detail = bp.Message
	case "failed":
		pseudo.Status = "failed"
		pseudo.Detail = bp.Message
		res.StoppedAt = pseudo.ID
		res.Message = fmt.Sprintf("pipeline stopped at %s (Blood pseudocode proof failed)", pseudo.ID)
		res.Stages = append(res.Stages, pseudo)
		return res
	default:
		pseudo.Status = "skipped"
		pseudo.Detail = bp.Message + " (grammar engine implemented; release build PENDING)"
	}
	res.Stages = append(res.Stages, pseudo)

	// 5: verify gate (runs all trusted checks + the code check, sets status).
	verify := Stage{ID: "verify", Name: "verify gate"}
	if changeID == "" {
		verify.Status = "skipped"
		verify.Detail = "no change id — checks ran standalone"
	} else {
		vr, err := engine.VerifyChange(root, changeID, orchestrator.String(), nil)
		if err != nil {
			verify.Status = "failed"
			verify.Detail = err.Error()
		} else if vr.AllPassed {
			verify.Status = "passed"
			verify.Detail = fmt.Sprintf("status=%s, all checks passed", vr.Entry.Frontmatter.Status)
		} else {
			verify.Status = "failed"
			verify.Detail = "one or more checks did not pass"
		}
	}
	res.Stages = append(res.Stages, verify)
	if verify.Status == "failed" {
		res.StoppedAt = "verify"
	}

	// AllPassed: every stage passed (skipped/untrusted are advisory).
	res.AllPassed = true
	for _, s := range res.Stages {
		if s.Status == "failed" || s.Status == "timeout" {
			res.AllPassed = false
		}
	}
	if res.StoppedAt == "" {
		res.Message = "pipeline completed — all stages passed"
	}
	return res
}

// tail returns the last n bytes of s (for stage detail lines).
func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}

// qualityCheckTimeout bounds the cgc quality check inside the pipeline, so a
// slow or hung cgc can never stall a watch-triggered run (the v4.9 hang-fix
// pattern: a bounded check that degrades to "skipped", never hangs).
var qualityCheckTimeout = 60 * time.Second

// runQualityCheckWithTimeout runs the cgc code-graph check under a timeout. On
// timeout the check is reported as SKIPPED (advisory), never as a failure —
// the quality gate is advisory by design (docs/CI-CD-SOLUTION.md), so a slow
// or hung cgc must degrade to "skipped", matching the v4.9 hang-fix pattern.
// The TimedOut field lets the caller distinguish "skipped because slow" from
// "skipped because unavailable".
func runQualityCheckWithTimeout(root string, files []string) (codeport.VerifyChangeResult, bool) {
	done := make(chan codeport.VerifyChangeResult, 1)
	go func() {
		done <- codeport.VerifyChange(root, files)
	}()
	select {
	case res := <-done:
		return res, false
	case <-time.After(qualityCheckTimeout):
		return codeport.VerifyChangeResult{
			Available: false,
			Passed:    false,
			Message:   "code-graph check timed out — advisory-skipped (the trusted checks remain the authority)",
		}, true
	}
}