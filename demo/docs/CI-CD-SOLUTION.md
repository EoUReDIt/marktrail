# Marktrail Mini CI/CD — Solution Report

**Date:** 2026-12-25
**Problem:** Marktrail has no CI/CD.
**Available parts:** lucy (demon_lucy), Serena, Marktrail and its parts.
**Constraint (hard):** No WSL, no Docker. Native Windows only.
**Context source:** Context7 via MCPProxy (validated below).

---

## TL;DR

Marktrail already contains **every stage** of a CI/CD pipeline — it just doesn't run them as a pipeline. The solution is a small **orchestration layer** that chains the existing pieces:

```
file change (watch)  →  build  →  test  →  vet/lint  →  code-quality gate (cgc)  →  verify  →  submit  →  [human review]  →  land  →  deploy (BOM)
```

- **Build/test/vet** = the trusted checks already in `.changes/config.json` (`go build`, `go test`, `go vet`), run by `marktrail verify`.
- **Code-quality gate** = the v4.9 cgc code-graph check inside verify.
- **Review gate** = the existing `humanOnlyLand` + `review --actor human` (the human is the CI approval).
- **Deploy** = the BOM report (`docs/BOM.md`) regenerated on land.
- **Triggers** = the existing plugin/script hook system (`.changes/plugins/*.ps1|*.py`) + an optional fsnotify file watcher.
- **Orchestration** = a new `marktrail ci` command + a `marktrail ci watch` mode, both built on pieces that already exist.

Nothing new needs to be installed. Lucy and Serena are *optional accelerators*, not requirements.

---

## 1. What Marktrail already has (the raw CI/CD material)

| CI/CD stage | Marktrail piece | Status |
|---|---|---|
| **Source of truth** | The ledger (`.changes/entries/CHG-*.md`, append-only `events.jsonl`) | ✅ exists |
| **Build** | Trusted check `build` → `go build ./...` | ✅ exists |
| **Test** | Trusted check `test` → `go test ./...` (300s timeout) | ✅ exists |
| **Lint/vet** | Trusted check `vet` → `go vet ./...` | ✅ exists |
| **Quality gate** | v4.9 cgc code-graph check inside `verify` (advisory, empty-graph guard) | ✅ exists |
| **Verify gate** | `marktrail verify` runs all trusted checks, sets status `verified` | ✅ exists |
| **Approval gate** | `humanOnlyLand: true` + `review <ID> --actor human` | ✅ exists |
| **Lifecycle hooks** | Plugin system: `init/start/sync/verify/submit/land/reopen`, fires compiled-in + **script plugins** (`.ps1/.py/...` in `.changes/plugins/`) | ✅ exists |
| **Deploy artifact** | BOM report `docs/BOM.md` (Syft SBOM + external-tools registry) | ✅ exists |
| **External tools** | cgc (code graph), syft (SBOM), lucy (notes automation), Serena (semantic code) | ✅ installed / available |

**The gap:** these are *manual, one-shot* commands. A human (or agent) runs `verify`, then `submit`, then `review`. There is no **pipeline** that runs the stages in order, reacts to changes, and gates the land on the results.

---

## 2. The solution: a thin orchestration layer

### 2.1 The pipeline (all existing pieces, new wiring)

```
                    ┌─────────────────────────────────────────────────┐
                    │              marktrail ci <stage>               │
                    └─────────────────────────────────────────────────┘
 file edit ──watch──▶  ci build   ──▶  go build ./...            (trusted check)
                    ──▶  ci test    ──▶  go test ./...            (trusted check)
                    ──▶  ci vet     ──▶  go vet ./...             (trusted check)
                    ──▶  ci quality ──▶  cgc code-graph check     (v4.9 verify)
                    ──▶  ci verify  ──▶  marktrail verify CHG-xxx (all checks + gate)
                    ──▶  ci submit  ──▶  marktrail submit CHG-xxx
                    ──▶  ci review  ──▶  HUMAN: review CHG-xxx --actor human  (the gate)
                    ──▶  ci land    ──▶  marktrail land CHG-xxx + BOM report
```

- **`marktrail ci run [--all]`** — runs build → test → vet → quality → verify in order, stops on the first failure, reports a pass/fail table. This is the "CI" job.
- **`marktrail ci watch`** — an fsnotify file watcher (Go, in-binary, no runtime) that re-runs `ci run` on code changes. This is the "CD trigger".
- **`marktrail ci status`** — shows the current pipeline state per open change (which stages passed/failed/pending).

### 2.2 Why this needs almost no new code

- The **stages** already exist as trusted checks (`trustport.ExecuteTrustedCheck`) and the cgc quality check (`codeport.VerifyChange`).
- The **gate** already exists (`humanOnlyLand`, `review --actor human`).
- The **hook system** already exists (`plugin.RunScripts`) — a `ci` script plugin can react to `verify`/`submit`/`land` events.
- The **watcher** is the only genuinely new primitive, and it is ~60 lines of Go using `fsnotify` (validated via Context7: `/fsnotify/fsnotify`, cross-platform incl. Windows, watch the parent dir + filter by `Event.Name` to survive atomic-save renames).

### 2.3 The review gate stays human (by design)

Marktrail's `humanOnlyLand: true` is preserved. The CI/CD pipeline **prepares and gates**, but the human is the final approval — exactly like a CI system whose deploy job requires a manual approval. The pipeline can:
- auto-run build/test/vet/quality on every change,
- auto-`verify` + auto-`submit` when all stages pass,
- **stop and wait** for the human to `review --actor human` to land.

---

## 3. Where lucy and Serena fit (optional accelerators)

### 3.1 lucy (demon_lucy) — the drop-folder trigger + notes automation

Lucy's `dropdir` module is a natural fit for a **drop-to-CI** trigger:

- Drop a change note (or a "run-ci" request file) into a watched folder → Lucy runs the folder's action modules.
- The action can be a Marktrail command via a script plugin (`.ps1`/`.py`), e.g. `marktrail ci run`.

**Caveat (from the lucy evaluation):** Lucy's `--cmd` module is dead code (security-gated), so Lucy cannot run arbitrary shell commands itself. The drop-folder action must invoke Marktrail through a **script plugin**, not Lucy's `--cmd`. Lucy is best used for:
- `--workspace-init` (project environment creation),
- `dropdir` + `formatter/linker/archive` (notes automation around the pipeline),
- folder-level logical isolation of pipeline inputs.

### 3.2 Serena — semantic code context for the review/quality stages

Serena (`/oraios/serena`, validated via Context7) gives symbol-level semantic code retrieval/editing via LSP. It complements the pipeline at two moments:

- **Quality stage:** Serena can answer "which symbols does this change touch, who calls them" at a finer grain than cgc's graph — useful for an *advisory* review aid.
- **Review stage:** before the human lands, an agent can use Serena to walk the diff symbol-by-symbol and write review notes into the change entry.

Serena is **optional**: the pipeline's quality gate is cgc (already wired); Serena only enriches the human/agent review. It runs as an MCP server or the `serena` CLI — no Docker, no WSL.

---

## 4. Recommended implementation (smallest first step)

### Step 1 — `marktrail ci run` (the pipeline, ~1 day)
A new CLI command that chains the existing stages:

```go
// internal/ciport/ciport.go  (new package, mirrors codeport/bomport style)
func Run(root, actor string, all bool) PipelineResult {
    // 1. build  -> trustport.ExecuteTrustedCheck("build")
    // 2. test   -> trustport.ExecuteTrustedCheck("test")
    // 3. vet    -> trustport.ExecuteTrustedCheck("vet")
    // 4. quality-> codeport.VerifyChange (cgc graph check)
    // 5. verify -> engine.VerifyChange (all checks + gate)
    // stop on first failure, collect a pass/fail table
}
```

- Reuses `trustport.ExecuteTrustedCheck`, `codeport.VerifyChange`, `engine.VerifyChange` — no new check logic.
- Prints a table: `build ✅  test ✅  vet ✅  quality ✅  verify ✅`.
- `--all` runs every trusted check regardless of `requiredForSubmit`.

### Step 2 — `marktrail ci watch` (the trigger, ✅ DONE in v4.10)
An fsnotify watcher (Go, in-binary):

```go
watcher, _ := fsnotify.NewWatcher()
watcher.Add(root)           // watch the parent dir, filter by Event.Name
for ev := range watcher.Events {
    if ev.Has(fsnotify.Write) || ev.Has(fsnotify.Create) {
        // debounce 300ms, then ci.Run(root, actor, false)
    }
}
```

- Debounce repeated events (Context7 shows the canonical dedup pattern).
- Windows-safe: watch the directory, not individual files (atomic-save renames).
- No new runtime — fsnotify is a Go module, ships in the single binary.
- **Implemented** in `internal/ciport/watch.go` (`Watch(ctx, cfg, onRun)`), wired as `marktrail ci watch`. The TDD red marker went green; an integration test (`TestWatchFiresOnRealFileWrite`) proves it fires on a real file write. A hang bug (unbounded cgc quality check) was found and fixed during integration testing.

### Step 3 — `ci` script plugin (the hooks, optional)
A `.changes/plugins/ci.ps1` (or `.py`) that reacts to `verify`/`submit`/`land` events — e.g. posts the pipeline result, or auto-submits when all stages pass. The plugin system already discovers and runs these.

### Step 4 — lucy drop-to-CI (optional)
A Lucy `dropdir` rule whose action invokes `marktrail ci run` through a script plugin (not Lucy's dead `--cmd`). Gives a "drop a note → run CI" physical trigger.

---

## 5. What NOT to do

- **Do not** use Lucy's `--cmd` to run build/test — it is dead code (security-gated, never wired into the module manager).
- **Do not** add a Docker/WSL-based runner — violates the hard constraint and adds a runtime beginners don't have.
- **Do not** bypass `humanOnlyLand` — the human review is the CI approval gate; the pipeline prepares, the human lands.
- **Do not** make the cgc quality check block `AllPassed` — it stays advisory (v4.9 design), with the empty-graph guard preventing a false "complete".

---

## 6. Validation via Context7 (MCPProxy)

| Building block | Context7 ID | Verdict |
|---|---|---|
| **fsnotify** (file watcher) | `/fsnotify/fsnotify` | ✅ Cross-platform incl. Windows; watch dir + filter `Event.Name`; debounce pattern documented |
| **Serena** (semantic code) | `/oraios/serena` | ✅ Symbol-level retrieval/editing via LSP; MCP server + CLI; no Docker |
| **demon_lucy** | — | ❌ Not indexed; repo README/CHEATSHEET is the source of truth (see LUCY-EVALUATION.md) |
| **watchexec** (alt watcher) | `/watchexec/watchexec` | ✅ Native Windows via Scoop; verified installed (2.9.1) — fallback if an external tool is preferred over in-binary fsnotify |

### 6.1 Pipeline design cross-referenced (pre-implementation)

The pipeline design was validated against three independent references before writing code:

**GitHub Actions** (`/websites/github_en_actions`) — the stage/dependency model:
- `jobs.<id>.needs` = a stage dependency chain; a failure/skip **propagates down the chain** from the failure point. → Marktrail's "stop on first hard failure" maps to needs-chain propagation.
- `continue-on-error` (job **and** step level) = a stage that can fail **without failing the run**. → Marktrail's advisory quality gate (cgc) and untrusted checks map to `continue-on-error: true`; a failed trusted check (build/test/vet) is `continue-on-error: false` (hard stop).
- **Environments with required reviewers** = a job that **waits for human approval** before running (status "Waiting"). → Marktrail's `humanOnlyLand` + `review --actor human` **is** the manual approval gate. The pipeline auto-runs build/test, then waits for the human to land. This is the strongest validation: Marktrail's existing human gate is exactly GitHub's required-reviewer pattern.

**Dagger** (`/dagger/dagger`) — the swappable-orchestrator / pipeline-as-code model:
- A pipeline is **defined in code** (a function chain); a **client invokes it**; the **engine runs it**. The definition is stable, the driver is interchangeable. → Marktrail's `ciport.Run(root, changeID, actor, orchestrator)` is the pipeline *definition*; the orchestrator (human/agent/tool) is the *client* that invokes it; the orchestrator identity is **recorded but never trusted or gated on**. This is the "orchestrator should be changeable" requirement, validated.

**fsnotify** (`/fsnotify/fsnotify`) — the watch trigger:
- Watch the parent directory + filter by `Event.Name` (atomic-save safe); debounce ~100–300 ms.

**Design decisions confirmed by cross-reference:**
- Hard stages (build/test/vet): **fail-fast**, stop the pipeline.
- Advisory stages (quality/cgc, untrusted checks): **report but never fail** the run.
- Human approval gate: the pipeline **prepares and gates**, the human **lands**.
- Orchestrator: free-form identity, **recorded**, **swappable per run**, **never trusted/gated on**.

---

## 7. Bottom line

Marktrail doesn't need a new CI/CD *system* — it needs a **pipeline that chains the stages it already has**. The smallest useful step is `marktrail ci run` (build → test → vet → quality → verify, stop on first failure), then `marktrail ci watch` (fsnotify trigger). Lucy and Serena are optional accelerators: Lucy for drop-folder triggers and environment creation, Serena for richer review context. The human review gate stays exactly where it is — that *is* the CI approval.

---

## 8. TDD with Marktrail (the read-test loop)

The pipeline doubles as a **test-driven-development harness**. The "read test" is the regression suite that proves previously-implemented Marktrail features still work, and catches regressions when code is pushed through the pipeline.

### The loop

1. **Red** — write a test that *should* fail for a feature that isn't implemented or is broken. Run it; confirm it's red.
2. **Green** — implement the feature. Run the test; confirm it's green.
3. **Refactor** — clean up; the suite stays green.
4. **Regression** — `marktrail ci run` (or `go test ./...`) confirms no previously-working feature broke.

### The read-test suite (`internal/ciport/ciport_test.go`)

| Test | What it proves | State |
|---|---|---|
| `TestPipelineGreenOnHealthyLedger` | A healthy ledger runs all stages green (regression baseline) | ✅ green |
| `TestPipelineStopsOnFailingCheck` | A failing trusted check stops the pipeline (the CI gate) | ✅ green |
| `TestPipelineRecordsSwappableOrchestrator` | The orchestrator is recorded and swappable, outcomes identical | ✅ green |
| `TestPipelineUntrustedCheckIsAdvisory` | An untrusted check is advisory, not a failure | ✅ green |
| `TestPipelineTDDRedForMissingWatch` | The honest **red marker**: `ci watch` is not implemented yet | ✅ now green (inverted to `TestPipelineWatchTriggerIsImplemented`) |
| `TestPipelineVerifyGateSkipsWithoutChangeID` | Verify is advisory-skipped without a change id | ✅ green |
| `TestPipelineWatchTriggerIsImplemented` | The `ci watch` event filtering (inverted red marker) | ✅ green |
| `TestWatchFiresOnRealFileWrite` | The watcher fires on a real file write (integration) | ✅ green |

### How to use it

- **Before pushing a change:** run `marktrail ci run --change <ID>` (or `go test ./...`). Red = fix it; green = safe to submit.
- **For a new feature:** write the failing test first (red), implement, watch it go green, then run the full suite to confirm no regressions.
- **The red marker** (`TestPipelineTDDRedForMissingWatch`) is a deliberate placeholder: when `ci watch` is built, invert it to assert the watcher works and it goes green.

### Note on test speed

The ciport tests run the **real** pipeline machinery (real `cmd`/cgc/verify), so they are slow (~200s for the suite). That is the honest cost of a true regression harness — it exercises the actual code paths, not mocks. For fast inner-loop TDD, run a single test (`go test ./internal/ciport/ -run TestPipelineGreenOnHealthyLedger`); for the full regression check, run the suite.
