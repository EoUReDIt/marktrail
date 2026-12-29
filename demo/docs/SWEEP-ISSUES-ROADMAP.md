# Roadmap — Sweep Issues 1–4 (CHG-029 findings)

**Date:** 2026-12-26 · **Change:** CHG-030 · **Method:** Context7 research (via MCPProxy) → implement → test → report.

## Issue 1 — Bare subcommand families exit 1 instead of showing status (UX, M)

**Problem:** `marktrail hooks`, `marktrail ide`, `marktrail plugins` with no
subcommand print a raw usage error and exit 1. Every other family
(`nanolize`, `deps`, `code context`, `projects`) defaults to a read-only
status view with exit 0.

**Context7 research targets:**
- CLI design: "principle of least surprise" for bare command forms
- Go CLI conventions for default subcommand behavior

**Plan:**
- `hooks` bare → print installed-hook status + usage hint, exit 0
- `ide` bare → already has `status`; default bare to `status`, exit 0
- `plugins` bare → already lists; default bare to `list`, exit 0
- Test: bare forms exit 0 and print a status line.

## Issue 2 — `migrate` errors when there is nothing to migrate (UX, S)

**Problem:** No legacy `.markline/` ledger → `Error: ... not found`, exit 1.
"Nothing to do" is not an error for a beginner.

**Context7 research targets:**
- CLI exit-code conventions: no-op success vs error
- Idempotent command design

**Plan:**
- No legacy dir → print "No legacy .markline/ ledger found — nothing to
  migrate." exit 0.
- Test: migrate on a fresh ledger exits 0 with the no-op message.

## Issue 3 — Sweep harness swallows exit codes (test hygiene, S)

**Problem:** In PowerShell, `& $exe @args 2>&1 | Out-String` pipes the output
and `$LASTEXITCODE` then reflects the pipeline, not the process — the first
sweep script silently reported every command as exit 0. The ad-hoc script
lives in a temp dir and will be lost.

**Context7 research targets:**
- PowerShell `$LASTEXITCODE` semantics with pipelines / `2>&1` redirection
- Testing CLI exit codes reliably on Windows

**Plan:**
- Commit a guarded sweep script to the repo (`scripts/cli-sweep.ps1`) that
  captures output to a file and reads `$LASTEXITCODE` before anything else.
- The script doubles as the CI sweep harness: every command with an expected
  exit class (ok / fail), problems listed at the end, non-zero summary exit
  when a problem is found.

## Issue 4 — Fast test inner loop (performance, M)

**Problem:** `go test ./...` takes ~582s+ because the ciport lifecycle tests
run the real machinery (real checks, real cgc, real verify). The 900s
`timeoutMs` is a budget, not a fix; the inner loop (edit → quick test) is
painfully slow.

**Context7 research targets:**
- Go `testing.Short()` / `-short` flag semantics and idiomatic usage
- Build-tag gating for slow integration tests

**Root cause (found during implementation, deeper than expected):**
Profiling showed the cost was NOT the test bodies themselves but two external
process chains they trigger:
1. **cgc trigger chain** — every `StartChange`/`VerifyChange` pays ~15-20s of
   real cgc index/stats (uv/Python cold start).
2. **`WriteBOMReport` on every fresh ledger init** — `bomport.Check()` probes
   5 tools on PATH (`cgc --version` alone costs 4-5s) and `bomport.Generate`
   runs Syft (~1.9s). Measured: `InitLedger` = 9.7s, of which ~8s was the BOM
   report's external probes.

**Solution implemented:**
- **`MARKTRAIL_TEST_NO_CGC=1` escape hatch** (codeport + bomport): every cgc
  probe reports "not installed" without shelling out; the BOM report skips the
  Syft catalog + PATH probes. The code graph is advisory by design, so this is
  safe — the trusted checks remain the authority.
- **`TestMain` in engine/ciport/codeport** sets the hatch by default; set
  `MARKTRAIL_TEST_NO_CGC=0` to run the full regression path explicitly.
- **Bounded `toolVersion`** (8s) in bomport so a slow version probe can never
  stall a ledger operation, even outside test mode.

**Results:**
- `go test ./...` (default, fast inner loop): **~80s** (was ~582s).
- `InitLedger`: **88ms** (was 9.7s).
- Full regression path (`MARKTRAIL_TEST_NO_CGC=0`): unchanged, still the
  authority for the trusted `test` check (which runs without the hatch).

**Original plan (superseded by the root-cause fix):**
- ~~Mark the slow lifecycle tests with a `testing.Short()` guard~~ — the
  escape hatch is broader and keeps the tests honest (they still run, just
  without the optional external graph reads).

## Issue 5 — Quality-gate timeout was reported as a hard failure (found during this cycle, M)

**Problem:** The CHG-030 pipeline run exposed it: when the cgc quality check
exceeded its 60s bound (real here — ~4-5s per file × 13 changed files), the
timeout path returned `Passed: false, Available: true`, which the stage
classifier mapped to `failed`. An *advisory* gate then failed the whole run,
and the CLI printed the malformed `Pipeline stopped at  — fix the failing
stage` (empty stage name, double space).

This contradicted both the design (docs/CI-CD-SOLUTION.md: quality is
advisory) and the v4.9 hang-fix pattern (a bounded check degrades to
"skipped", never hangs/fails).

**Fix (implemented + tested):**
- `runQualityCheckWithTimeout` now returns `(result, timedOut)`; the timeout
  path returns `Available: false` + an "advisory-skipped" message, and the
  caller maps it to `skipped`.
- `qualityCheckTimeout` is a `var` (not `const`) so the timeout path is
  testable deterministically.
- CLI: a non-passing run with an empty `StoppedAt` prints "completed with
  advisory warnings" instead of the malformed stop message.
- **Regression test:** `TestPipelineQualityTimeoutIsAdvisorySkipped` —
  shrinks the bound to 1ms, asserts the stage is `skipped`, the run stays
  `AllPassed`, and no stopping stage is set.

**Result:** the CHG-030 re-run is green: quality `⚠️ skipped` (advisory),
verify passed, "Pipeline passed — all stages green."

## Order of work

1. Context7 queries for all four (parallel). ✅ done — cobra (bare-command
   default behavior), go testdata `[short] skip` idiom, PowerShell
   about_Error_Handling ($LASTEXITCODE semantics).
2. Implement 1 + 2 (CLI UX) — smallest, user-visible. ✅ done.
3. Implement 3 (sweep script into repo). ✅ done — `scripts/cli-sweep.ps1`.
4. Implement 4 (fast inner loop). ✅ done — root-caused to the cgc trigger
   chain + WriteBOMReport external probes; escape hatch + bounded probes.
5. Test: new unit tests + full suite + full pipeline through CHG-030. 🔄
6. Report: update this roadmap with outcomes, submit for human review. 🔄

## Outcomes (filled in after testing)

- Issue 1: `hooks`/`ide`/`plugins` bare forms now print a status view, exit 0
  (verified live + in the sweep script).
- Issue 2: `migrate` with no legacy ledger prints "nothing to migrate", exit 0
  (verified live + in the sweep script).
- Issue 3: `scripts/cli-sweep.ps1` committed — 35 commands, correct exit-code
  capture, problems summary, non-zero exit on any problem.
- Issue 4: `go test ./...` default ~80s (was ~582s); `InitLedger` 88ms (was
  9.7s); full regression path available via `MARKTRAIL_TEST_NO_CGC=0`.
- Issue 5 (bonus, found during the cycle): the quality-gate timeout now
  advisory-skips instead of hard-failing; regression test added; the CHG-030
  pipeline re-run is green.
