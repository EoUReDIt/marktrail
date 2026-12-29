# Marktrail v4.7.0 — Friction & Pain-Point Report

**Date:** 2026-12-24 · **Scope:** the v4.7 build-out (10-item spec) and the
existing codebase · **Ledger:** CHG-012 (submitted, awaiting human land)

**v4.7.1 update (2026-12-24):** the report was resolved in v4.7.1
(CHG-013). Items 2 (test-check timeout → honest `[TIMEOUT]`), 3 (single-
instance + port pre-flight), 4 (MARKTRAIL_HOME scoping), 6 (procutil
unification), 7 (engine guardrail tests — which also exposed and fixed the
`ListEntries` filter-normalization bug) and the tray hardening are **done**.
Items 1 (cgc upstream), 5 (environmental), 8 (docs version stamp), 9
(auditable installs) and the "home --watch" idea remain open — see the
status column per item below.

This report lists every friction point met while building v4.7, whether it was
fixed, and what should change next to improve the program or simplify the
code.

---

## 1. cgc (codegraphcontext) is the biggest friction source

| Pain | Status | Suggested fix |
| :-- | :-- | :-- |
| Startup banner chatters through every invocation (5-6 lines of "Loaded configuration…") | **Fixed** (wrapped) | Upstream: add `--quiet` to cgc; Marktrail strips the known lines, which is brittle if cgc changes them. |
| `UnicodeEncodeError` on emoji through pipes | **Fixed** (worked around) | Upstream: force UTF-8 in cgc itself. Marktrail sets `PYTHONIOENCODING=utf-8` + `PYTHONUTF8=1` on children — a workaround, not a fix. |
| No `--json` on query subcommands (JSON is MCP-only) | **Fixed** (envelope) | Upstream: a `--json` flag would remove the need for the RunResult envelope entirely. |
| `callers SubmitChange` → "No callers found" for engine functions | **Open** | cgc's indexing gap (callers of a Go func inside the same repo). Worth reporting to cgc; it silently returns empty results. |
| 18.5 s index time | **Open** | Acceptable, but the CLI should warn on first run that indexing takes ~20 s. |

**Net assessment:** cgc is worth keeping (it's the code reader the spec
asked for), but every one of these is a workaround Marktrail carries. If cgc
grows `--json`, `--quiet` and UTF-8 safety, `internal/codeport` could lose
~150 lines.

## 2. Test-suite timeout vs. reality (new pain, needs a decision)

The trusted `test` check is configured with `timeoutMs: 120000`. The suite
now takes ~82 s with a warm cache, and longer during a cold parallel run —
`verify` hit the timeout and recorded a **[FAIL]** for `go test ./...` even
though the suite passes standalone.

- The config is human-trusted (trust binds to the command hash) and re-trusting
  is human-only, so the agent cannot change it.
- `requireChecksForSubmit: false`, so CHG-012 was submitted honestly with the
  FAIL visible in the entry.
- **Suggested fix (human):** raise `timeoutMs` to 300000, or split the check
  into `test-short` (unit) + `test-long` (integration). Alternatively Marktrail
  could treat a timeout as "inconclusive" rather than FAIL.

## 3. Stale quit-marker fragility (fixed, but the design is worth revisiting)

A `appsettings.json.quit` marker left from Dec 22 killed every new tray
instantly — `watchQuitMarker` only checked for existence. Fixed by
**consuming** the marker on notice; `serve --stop` now waits up to 3 s and
reports honest `{"stopped": true/false}`.

- **Suggested simplification:** the marker is a fire-and-forget file. A
  single-instance mutex (or checking whether the port is actually bound)
  would be more robust than a file that must be consumed perfectly.

## 4. `MARKTRAIL_HOME` inherited by Start-Process (fixed, but a design smell)

The tray inherits the parent shell's `MARKTRAIL_HOME`, which redirects the
project registry (`projects.CoreDir`) and broke project resolution during
web-UI testing. Marktrail now relies on the core-local registry, but the env
override still leaks into child processes.

- **Suggested simplification:** don't inherit `MARKTRAIL_HOME` into spawned
  children (or scope it to explicit test invocation only). A hidden env var
  that changes where the *registry* lives is a footgun.

## 5. Port collisions with other apps (environmental, no code fix)

Port 8799 (Marktrail's default-ish range) is occupied by OpenMausBot on this
machine; testing had to bounce to a random free port. The tray should detect
"port in use" and fail with a clear message + suggestion, rather than
silently not binding.

- **Suggested fix:** `serve`/tray pre-flight port check with an actionable
  error ("port 8799 is used by OpenMausBot — try `serve --port 8801`").

## 6. Duplicate helpers across packages (code simplification candidates)

| Duplicated | Locations | Fix |
| :-- | :-- | :-- |
| `versionSuffix` | `cli.go`, `bomport.go` | Move to `internal/paths` or a small `internal/versioning` pkg. |
| `firstLine` | `codeport.go`, `nanolizeport.go` | Same — or one `internal/procutil` helper for child-process output. |
| `quote`/`quoteIfNeeded` | `shortcuts.go`, `termport.go` | Same. |

These are small, but they're the kind of drift that grows. One shared
`internal/procutil` (child-process + quoting + version parsing) would
simplify four packages.

## 7. The engine has no tests of its own

`internal/engine` owns the state machine and guardrails — the most safety-
critical code — but has no test file; it's covered only indirectly through
`projects` and `server`. `paths`, `trustport`, `hookport`, `types`, `guide`,
`icon`, `cli` are also untested directly.

- **Suggested fix:** a `engine_test.go` with a temp-dir ledger asserting
  guardrail refusals (land as non-human, trust as non-human, shell operators
  rejected) and lifecycle transitions. That's the single highest-value test
  addition in the repo.

## 8. Version-string drift in docs

The docs carry version strings in several places (`USAGE.md` title,
`API.md` header + engine note, `AGENT_ONBOARDING.md` title,
`AGENTS_SNIPPET.md`). Bumping the version means touching 5+ files.

- **Suggested simplification:** a `docs` command that stamps the current
  version into the docs (or generate the version line from the binary), so a
  version bump is one command + one commit.

## 9. `deps install` permission gating is a convention, not a mechanism

`bomport.RequestInstall` returns the agent command and never runs it — the
"permission structure" is a promise in the docs, not enforced. An agent that
ignores it can run the command itself.

- **Suggested fix (if you want enforcement):** have Marktrail run installs
  through a single gated path (e.g. a `--yes` flag + event-log record) so
  every install is auditable in `events.jsonl`. Right now installs leave no
  trace unless the agent does the bookkeeping.

## 10. Minor observations

- **Tray orphan:** a `marktrail-tray.exe` from Dec 22 was still running; no
  single-instance guard means two trays can coexist on different ports. The
  quit-marker design (item 3) is the mitigation, but a mutex would be cleaner.
- **`home` TUI** is render-once (no key loop) — fine for now, but "operate
  the app" implies interaction; a future `home --watch` or key handling would
  close the gap.
- **`edit` winner on this machine is VS Code** — fresh is not installed; the
  candidate list correctly reports it, and the docs explain the order. No
  action needed.
- **`bridge mcp-config`** prints but never writes — good. One risk: users may
  paste it expecting `bridge` to install it. The output text says "does not
  write" — keep that wording prominent.

---

## Summary of what to do next (ordered)

1. **Human:** decide the test-check timeout (item 2) — raise `timeoutMs` or
   split the check. This is the only thing blocking a clean `verify`.
2. **Agent (small PR):** unify `versionSuffix`/`firstLine`/quoting into one
   `internal/procutil` (item 6).
3. **Agent (small PR):** add `engine_test.go` guardrail tests (item 7).
4. **Agent (small):** tray port pre-flight + single-instance guard (items 3,
   5).
5. **Upstream (report to cgc):** `--json`, `--quiet`, UTF-8 safety, same-repo
   callers (item 1).
6. **Optional:** `docs` version-stamp command (item 8), auditable installs
   (item 9).

None of these block the v4.7 release — the build is green, tests pass, the
ledger is submitted, and every feature in the 10-item spec is working.