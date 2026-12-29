// Package bloodport is the Marktrail v4.19 integration with Blood
// (https://github.com/anomalyco/blood): an external language paired with
// Marktrail and used as executable pseudocode for agent-driven projects.
//
// Design rules:
//   - Blood is an EXTERNAL component. Marktrail detects the `blood` executable
//     on PATH, delegates checking/testing to it, and never vendors the compiler
//     or its standard library.
//   - Agents write the design in <project>/blood/ as .blood files and prove it
//     true with `blood check` and `blood test`. That proof is part of Marktrail's
//     run check (engine.VerifyChange / `marktrail verify`).
//   - The staged flow is Blood pseudocode (written and tested) -> language
//     grammar engine (v4.19: internal/grammarport — bloodgraph converts a
//     codebase written in another language entirely into Blood; blood export
//     transcribes Blood files or apps into the targeted language) -> release
//     build (PENDING, depends on the toolchain). The grammar engine is
//     implemented and reported as an implemented stage; the release build
//     stays blocked until the toolchain is verified (CHG-070).
package bloodport

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"marktrail/internal/diaglog"
	"marktrail/internal/grammarport"
	"marktrail/internal/procutil"
	"marktrail/internal/types"
)

// SourceURL is the external Blood project homepage/repository.
const SourceURL = "https://github.com/anomalyco/blood"

// FolderName is the project folder holding Blood pseudocode.
const FolderName = "blood"

// CommandTimeout bounds each `blood` invocation so a slow compiler can never
// stall the run check.
const CommandTimeout = 60 * time.Second

// InstallHint is the permission-gated install guidance shown when Blood is
// absent. Marktrail never installs it silently.
const InstallHint = "blood is not installed — external component from " + SourceURL +
	" (macOS/Linux: curl -fsSL https://blood-lang.org/install.sh | sh; " +
	"Windows: pwsh -File install.ps1 -Version latest from https://raw.githubusercontent.com/anomalyco/blood/HEAD/tools/install/install.ps1 — " +
	"or the idempotent release-zip script Source/setup-blood.ps1 in the AI ECO project; " +
	"or: marktrail deps --install blood)"

// StatusInfo reports whether the external Blood CLI is available.
type StatusInfo struct {
	Installed bool   `json:"installed"`
	Version   string `json:"version,omitempty"`
	Path      string `json:"path,omitempty"`
}

// Status probes `blood --version` (best-effort, bounded, diag-logged).
func Status() StatusInfo {
	path, err := exec.LookPath("blood")
	if err != nil {
		return StatusInfo{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	rr := diaglog.RunCommand(ctx, ".", diaglog.Event{
		Kind: "process_start", Flow: "system", Source: "bloodport.Status",
		Action: "blood --version", Trigger: "bloodport",
		Command: []string{path, "--version"},
	}, path, "--version")
	if rr.Err != nil {
		return StatusInfo{Installed: true, Path: path}
	}
	return StatusInfo{Installed: true, Version: procutil.FirstLine(string(rr.Output)), Path: path}
}

// FolderPath returns <root>/blood (does not create it).
func FolderPath(root string) string {
	return filepath.Join(root, FolderName)
}

// Files lists the .blood pseudocode files under <root>/blood (recursive,
// capped, sorted). Hidden directories are skipped, and so is the graph/
// subfolder — that is the grammar engine's bloodgraph output (a draft
// conversion of another language, not proven design pseudocode) and must
// never enter the blood check/test proof.
func Files(root string) []string {
	base := FolderPath(root)
	st, err := os.Stat(base)
	if err != nil || !st.IsDir() {
		return nil
	}
	var out []string
	_ = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil || len(out) >= 200 {
			return nil
		}
		if d.IsDir() {
			if p != base && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			// blood/graph/ is the grammar engine's output, not design
			// pseudocode — exclude it from the proof.
			if p == filepath.Join(base, "graph") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(d.Name()), ".blood") {
			rel, rerr := filepath.Rel(root, p)
			if rerr == nil {
				out = append(out, filepath.ToSlash(rel))
			}
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// Step is one `blood` command run as part of the proof.
type Step struct {
	ID         string `json:"id"`
	Command    string `json:"command"`
	Status     string `json:"status"` // passed|failed|timeout|skipped
	Output     string `json:"output,omitempty"`
	ExitCode   int    `json:"exitCode"`
	DurationMs int64  `json:"durationMs"`
}

// ProofResult is the outcome of proving Blood pseudocode during a run check.
type ProofResult struct {
	Available bool   `json:"available"` // blood CLI found on PATH
	HasFolder bool   `json:"hasFolder"` // <root>/blood exists
	Files     []string `json:"files"`
	Status    string `json:"status"`  // passed|failed|skipped
	Passed    bool   `json:"passed"`
	CheckPassed bool `json:"checkPassed"`
	TestsPassed bool `json:"testsPassed"`
	Steps     []Step `json:"steps,omitempty"`
	Message   string `json:"message"`
}

// HasPackageManifest reports whether <root>/blood contains a Blood package
// manifest (package.blood or workspace.blood) at its top level. Blood refuses
// check/test/build outside such a tree with exit 2 ("no_project"); Marktrail
// pre-flights this so the proof can explain the missing manifest instead of
// surfacing a bare compiler refusal (v4.19 F2).
func HasPackageManifest(root string) bool {
	base := FolderPath(root)
	for _, name := range []string{"package.blood", "workspace.blood"} {
		if _, err := os.Stat(filepath.Join(base, name)); err == nil {
			return true
		}
	}
	return false
}

// PackageManifestTemplate is the minimal Blood package manifest written into
// blood/ when scaffolding (v4.19 F2). The name matches the folder; entry is
// optional (the design is proven via check/test, not run). Pin the compiler
// with `toolchain: "X.Y.Z"` once a version is chosen (Windows: install that
// version yourself — toolchain downloads do not work on Windows yet).
const PackageManifestTemplate = "Package {\n" +
	"\tname: \"marktrail-design\"\n" +
	"}\n"

// AgentGuidance returns the rule agents follow when acting on a project.
func AgentGuidance() string {
	return "Agent pseudocode rule (v4.19): write the design in blood/ using Blood (" + SourceURL +
		") and prove it true with 'blood check' and 'blood test' as part of the run check. " +
		"blood/ must contain a package manifest (package.blood or workspace.blood — run 'blood new' " +
		"inside blood/ or write a minimal Package { name: \"...\" }): without one, check/test refuse " +
		"with 'no_project' (exit 2). Run 'blood load .' once inside blood/ to bind the store (warm " +
		"store = faster checks; check/test auto-sync disk edits otherwise). " +
		"Short paths: use the file DNS ('marktrail dns resolve @blood') instead of long absolute paths. " +
		"Blood is an external component paired with Marktrail (never vendored). " +
		"After the proof passes, the next stages are the grammar engine (bloodgraph: codebase -> Blood; blood export: Blood -> target language) and then the release build."
}

// IsAgentActor reports whether actor is an agent identity (anything except an
// explicit human). Missing/unrecognized actors default to agent in Marktrail.
// v4.19 (CHG-069 D3): this delegates to types.IsAgent — the single owner of
// the "is this an agent?" decision — so the Blood guidance and the CLI actor
// warnings can never disagree about who is an agent.
func IsAgentActor(actor string) bool {
	return types.IsAgent(actor)
}

// Proof runs `blood check` and `blood test` in <root>/blood and reports the
// result. Missing tool or missing pseudocode degrades to a skipped advisory
// (never a crash); a failing check/test is reported as failed so the caller can
// decide whether to fail the run check.
//
// v4.19 (CHG-069 F1/F2/F5): the proof pre-flights the package manifest —
// Blood refuses check/test outside a package.blood/workspace.blood tree with
// exit 2 ("no_project"), so a blood/ folder without a manifest is reported as
// a skipped proof with the exact remedy ("blood new" or write package.blood)
// instead of a bare compiler refusal. The `blood load` step is documented in
// the guidance; check/test auto-sync disk edits, so the proof itself does not
// require a prior load (a warm store only makes it faster).
func Proof(root string) ProofResult {
	res := ProofResult{}
	base := FolderPath(root)
	st, err := os.Stat(base)
	res.HasFolder = err == nil && st.IsDir()
	res.Files = Files(root)
	status := Status()
	res.Available = status.Installed
	if !res.Available {
		res.Status = "skipped"
		res.Message = InstallHint
		return res
	}
	if !res.HasFolder || len(res.Files) == 0 {
		res.Status = "skipped"
		res.Message = "No Blood pseudocode found in " + FolderName + "/ — " + AgentGuidance()
		return res
	}
	// F2: without a package manifest Blood exits 2 ("no_project") on every
	// store-opening verb. Report it as a skipped proof with the remedy rather
	// than a failed proof — the design is not yet a Blood package.
	if !HasPackageManifest(root) {
		res.Status = "skipped"
		res.Message = "blood/ has .blood files but no package manifest (package.blood or workspace.blood) — " +
			"run 'blood new' inside blood/ or write a minimal Package { name: \"...\" } manifest; " +
			"until then 'blood check'/'blood test' refuse with 'no_project' (exit 2). " + AgentGuidance()
		return res
	}
	res.Steps = make([]Step, 0, 2)
	for _, spec := range []struct{ id, sub string }{{"blood-check", "check"}, {"blood-test", "test"}} {
		step := runBlood(base, spec.id, spec.sub)
		res.Steps = append(res.Steps, step)
		switch spec.id {
		case "blood-check":
			res.CheckPassed = step.Status == "passed"
		case "blood-test":
			res.TestsPassed = step.Status == "passed"
		}
		if step.Status != "passed" {
			// F5: `blood test` exits 2 with "no matching tests" when the design
			// has no tests yet — that is not a failing proof, it is an untested
			// design. Report it as a skip with the remedy, not a failure.
			if spec.id == "blood-test" && step.ExitCode == 2 &&
				(strings.Contains(step.Output, "no matching tests") || strings.Contains(step.Output, "refused")) {
				res.Status = "skipped"
				res.Message = "blood/ has a package manifest and 'blood check' passes, but " +
					"'blood test' found no tests to run — add a test block (test \"name\" { assert ... }) " +
					"so the design is actually proven. " + AgentGuidance()
				return res
			}
			res.Status = "failed"
			res.Message = fmt.Sprintf("Blood proof failed at %s: %s", spec.sub, step.Output)
			return res
		}
	}
	res.Status = "passed"
	res.Passed = true
	res.Message = fmt.Sprintf("Blood proof passed (%d .blood file(s); blood check + blood test)", len(res.Files))
	return res
}

func runBlood(dir, id, sub string) Step {
	step := Step{ID: id, Command: "blood " + sub}
	ctx, cancel := context.WithTimeout(context.Background(), CommandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "blood", sub)
	cmd.Dir = dir
	rr := diaglog.RunCmd(ctx, dir, diaglog.Event{
		Kind:    "process_start",
		Flow:    "system",
		Source:  "bloodport.Proof",
		Action:  "blood " + sub,
		Trigger: "run-check",
		Root:    dir,
		Command: []string{"blood", sub},
		Cwd:     dir,
		Detail:  map[string]any{"purpose": "blood-pseudocode-proof"},
	}, cmd)
	out := strings.TrimSpace(string(rr.Output))
	step.Output = trimTail(out, 2000)
	step.ExitCode = rr.ExitCode
	step.DurationMs = rr.Duration.Milliseconds()
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		step.Status = "timeout"
		if step.Output == "" {
			step.Output = fmt.Sprintf("blood %s timed out after %s", sub, CommandTimeout)
		}
	case rr.Err != nil:
		step.Status = "failed"
		if step.Output == "" {
			step.Output = rr.Err.Error()
		}
		// F5: Blood's machine-oriented failure lines (one dense `fail cases=1: ...`
		// line + rerun hint) are kept verbatim for the ledger, but a human-facing
		// hint is appended so `marktrail blood prove` is readable.
		if strings.Contains(out, "fail cases=") || strings.Contains(out, "blood failure:") {
			step.Output += "\n    hint: rerun 'blood test' inside blood/ for the full report; " +
				"the line above is Blood's compact failure summary"
		}
	default:
		step.Status = "passed"
	}
	return step
}

// trimTail keeps the last n bytes of s (Blood compiler errors are often at the
// end of the output).
func trimTail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}

// Stage is one stage of the Blood-pseudocode -> release pipeline.
type Stage struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Status  string `json:"status"` // implemented|pending|blocked
	Detail  string `json:"detail"`
	Pending bool   `json:"pending"`
}

// Pipeline reports the staged flow for a project. The pseudocode proof is
// implemented when proven; the grammar engine (bloodgraph + blood export) is
// implemented (v4.19, internal/grammarport); the release build stays blocked
// until the toolchain is verified (CHG-070) — never reported as done.
func Pipeline(root string, proof ProofResult) []Stage {
	pseudo := Stage{ID: "pseudocode", Name: "Blood pseudocode written and tested (blood check + blood test)", Status: "pending", Detail: proof.Message}
	if proof.Passed {
		pseudo.Status = "implemented"
	}
	gs := grammarport.Status_()
	grammar := Stage{
		ID:     "grammar-engine",
		Name:   "Grammar engine — bloodgraph (codebase -> Blood) + blood export (Blood -> target language)",
		Status: "implemented",
		Detail: gs.Message + " targets: " + strings.Join(gs.Targets, ", "),
	}
	return []Stage{
		pseudo,
		grammar,
		{ID: "release-build", Name: "Release build (after conversion)", Status: "blocked", Pending: true, Detail: "BLOCKED: waiting for the native toolchain (CHG-070: Clang 16+ / lld-link on Windows)"},
	}
}
