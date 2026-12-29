# Marktrail v4.14 + v4.15 — Orchestrator Connection & Wrong-Ledger Repair

**Date:** 2026-12-26 · **Change:** CHG-034 · **Theme:** an orchestrator that
connects to a project should review it the same way every time (and never trust
its own identity), and a change recorded in the wrong ledger should be findable
and movable — without ever losing history.

This report covers two releases that landed together:

- **v4.14** — the orchestrator connection flow (`internal/engine/connect.go`).
- **v4.15** — the wrong-ledger guard + misplaced-CHG detection/move
  (`internal/engine/relocate.go`, `internal/cli/cli.go`).

Plus two bug fixes found while testing: the `allPassed` semantics in
`VerifyChange` and an inverted conflict-detector prompt branch.

---

## Part 1 — v4.14: the orchestrator connection flow

### 1.1 The problem

Marktrail is driven by many possible orchestrators: an AI agent, an IDE plugin,
a human-driven tool. Each "connects" to a project and reviews it. Without a
fixed contract, every orchestrator reviewed differently, and an orchestrator
could claim an identity Marktrail had no way to verify.

The v4.10 design rule applies here: **the pipeline records who drove it, never
trusts it.** The connection flow is a *contract* — the same ordered steps for
every orchestrator — while the orchestrator's identity stays swappable.

### 1.2 The three ordered steps

| # | Step | What happens |
|---|---|---|
| 1 | **quality** | Run cgc (the code graph) over the change's files. The graph result is a *signal*, never a verdict. |
| 2 | **inbox** | Read the project's OWN agent-message mailbox (the per-project message folder, v4.14) and compare the messages against the cgc result and the user's prompt / feedback. |
| 3 | **decide** | When a conflict is found, decide where it goes: an IDE orchestrator hands the conflict to the user's inbox via a plugin (concept only — not built yet), otherwise Marktrail asks the user directly. |

The conflict detector is deliberately **conservative**: it flags a message (or
prompt) only when its own words *contradict* the cgc signal. A mismatch is a
question for the human, never a blocker — the human gate (`humanOnlyLand`) is
the only authority.

### 1.3 What was built

#### `internal/engine/connect.go` (new) — the flow
- `ConnectProject(root, changeID, actor, orchestrator, prompt)` is the full
  flow; `connectFlow` is the testable core.
- `Orchestrator{Name, Detail}` mirrors the ciport orchestrator record. The
  engine defines its own struct because **the flow lives in the engine, not
  ciport** (ciport imports engine — the reverse would be a cycle).
- `EnsureOrRecordMessageFolder(root, actor)` creates the per-project message
  folder under the project root and records its location in `config.json`
  (`MessageFolder`). The mailbox is managed only while an agent is looking at
  that project.
- `ProjectMessageFolder(root)` returns the recorded folder so `feedback pull`
  reads the project's OWN inbox (v4.14 wiring through
  `feedbackport.SetMessageDirOverride`).
- `ReadICMContext(root)` reads the project's ICM context — **information, not
  absolute** — and attaches the prompt + CHG id for user review.
- `attachPromptNote(root, actor, changeID, prompt)` writes/appends
  `ICM/PROMPT.md` (append-only, idempotent — user edits win).
- `detectConflicts(quality, messages, prompt)` + `saysProblem` implement the
  conservative contradiction check.
- `isIDEOrchestrator(o)` matches detail strings (vscode, cursor, fresh, ide,
  jetbrains, windsurf, zed) → decision `ide-inbox`; otherwise `user`.

#### `internal/layout` — the message folder
- `MessageFolderName = "messages"`; `EnsureMessageFolder` / `MessageFolderPath`
  create and locate the per-project mailbox.

#### `internal/feedbackport` — per-project mailbox
- `SetMessageDirOverride(dir)` points the SAMP wrapper at
  `AGENT_MESSAGE_DIR=<project folder>` during connection/pull, so each project
  reads its own inbox.

#### `internal/cli` + `internal/server` — plumbing
- The connect command scaffolds the layout when ICM is missing, records the
  message folder, attaches the prompt, and reports conflicts / the IDE
  decision.

### 1.4 The two bug fixes found while testing

1. **`allPassed` semantics in `VerifyChange`** (`internal/engine/engine.go`).
   Previously `allPassed` could be true with zero results. Fixed:
   `allPassed := len(results) > 0`, flipped false on any non-passed check, and
   a `failedSuffix` appends `failedIDs` (id=status) to the verified event so a
   failing run reports **what** failed individually.

2. **Inverted conflict-detector prompt branch** (`connect.go`). The prompt
   branch condition was backwards; it is now
   `saysProblem(prompt) == quality.Passed` → conflict (mirrors the message
   loop). Regression test `TestDetectConflictsPromptDisagreement` added.

### 1.5 v4.14 tests

`internal/engine/connect_test.go` — 10 tests: message-folder creation +
recording, ICM context read, prompt-note idempotence, conflict detection
(message contradicts cgc, prompt contradicts cgc, no-signal never conflicts),
IDE routing (`ide-inbox` vs `user`), and the full `ConnectProject` outcome.

---

## Part 2 — v4.15: wrong-ledger guard + misplaced-CHG repair

### 2.1 The problem

Two failure modes, both observed in real use:

1. **Updating the wrong ledger.** A write command run from a directory with no
   ledger silently resolved to the registry's *default* project and wrote there.
   A beginner running `init` in an empty folder ended up mutating a different
   project's book.

2. **A CHG recorded in the wrong ledger.** Because of (1), changes about
   project X landed in project Y's ledger (e.g. "Track marktrail code fixes"
   entries created in the Personal Auto Editor ledger). The content was fine —
   only the *home* was wrong.

### 2.2 The wrong-ledger guard (v4.15 warn → v4.16 hard error)

**v4.15 (superseded):** warn but allow — the CLI printed a stderr warning when a
write command resolved to a registry default that was not the cwd, then proceeded.
`defaultProjectFallback(pa)` + `warnWrongLedger(cmd, root)` implemented this.

**v4.16 (current, user-confirmed):** Marktrail is multi-project via a core
configuration folder and **must not need a default project**, so the warn-based
guard was replaced with a hard rejection — the fallback itself was the root cause
of ledgers landing in the wrong book, so warning about it was not enough:

- `resolveRoot` no longer falls back to the registry default. Priority is now
  `--root` > `--project <name>` (`all` excluded — it is the v4.9 cgc-scope flag)
  > `MARKLINE_ROOT` > cwd. The `*` default is a display preference + web UI
  opening view only; it never resolves a root.
- `explicitTarget(pa)` reports whether the command named its target explicitly.
- `requireLedgerTarget(cmd, pa, root)` refuses **write** commands when the target
  was not explicit **and** the resolved root holds no ledger: exit 1, **nothing
  written anywhere**, and the error lists the active projects with how to target
  one. `init` is exempt (creating a ledger in the cwd is intentional).
- Read-only commands (`list`, `show`, `recent`, `map`, …) keep the convenient
  cwd fallback silently.
- `start` with no `--title` prints the active-projects report (`*` marker +
  "it never selects a write target") instead of a dry usage error.

```
Error: 'start' has no ledger to write to: F:\...\_v416-empty is not a Marktrail
project (no .changes/ ledger) and no project was selected.

Marktrail is multi-project — it has no default project, so nothing was written.
Pick a target:
  --project <name>   work in a registered project (see the list below)
  --root <dir>       work in a specific directory
  marktrail init     create a new ledger in the current directory

Active projects:
  ...
  (* = display default + web UI opening view; it never selects a write target)
```

### 2.3 Misplaced-CHG detection + move

User-confirmed mechanics: **move + close original with pointer** (copy to the
target ledger, close the original in place).

#### `internal/engine/relocate.go` (new)
- `DetectMisplacedEntries(root, projectRoots)` flags entries whose title/intent
  names a *different* registered project. **Conservative:** word-boundary token
  match on project-name tokens > 3 chars; the ledger's own project is never a
  target; one target per entry; **landed entries are skipped** (see 2.5).
- `MoveEntryToLedger(srcRoot, dstRoot, changeID, actor)` does the move:
  1. Create a move-tracking CHG in the **source** ledger ("Move CHG-x to …").
  2. Copy the entry to the **target** ledger under a fresh id (renumbered on
     collision), tagged `relocated`, with a `chg_received` event.
  3. Close the **original** in place: status `landed`, a pointer review note,
     and a `chg_moved` event.
  4. Close the move-tracking CHG.

  History is never discarded — both ledgers keep an audit trail.

#### Import-cycle constraint
The engine **cannot** import the `projects` registry (`projects` imports
`engine`). So detection takes a plain `map[string]string` (name → root) built by
the CLI's `registryNameToRoot()`, and the move takes explicit source/target
roots.

#### `internal/cli/cli.go` — wiring
- `repair` now appends `misplaced_change` issues and, with `--fix`, moves each
  entry. Health is recomputed after the misplaced issues are appended (the
  engine's `Healthy` flag predates them).
- New `marktrail chg move <CHG-ID> --to <project-or-root>` — the manual
  counterpart to repair's auto-detection. Accepts a registered project name or
  a directory root; clean errors for bad/missing targets.

### 2.4 v4.15 tests

`internal/engine/relocate_test.go` — 10 tests: detection (own-project ignore,
no-match conservative, word-boundary, **landed-skip**), move (copy + close +
pointer + move-CHG), collision renumbering, uninitialized-target failure, the
close helper, and tag idempotence.

`internal/cli/cli_test.go` — 8 tests (v4.16): `explicitTarget` (root/project/
MARKLINE_ROOT explicit; `all` and nothing are not), `requireLedgerTarget` (write
with no target errors + lists projects; `init` exempt; explicit target respected
even when empty; ledger-in-cwd allowed), `isWriteCommand`,
`resolveRoot` no-default-fallback, and `activeProjectsReport`.

### 2.5 Two bugs found and fixed during live testing

1. **Infinite re-flagging.** After a move, the closed original and the
   move-tracking CHG (whose titles and pointer notes name the target project)
   were re-detected as misplaced on the next `repair` run — a loop. **Fix:**
   `DetectMisplacedEntries` skips `landed` entries; only open entries can be
   misplaced and moved. Regression test `TestDetectMisplacedEntriesSkipsLanded`.

2. **Misleading repair report.** A failed move was still labelled `[repaired]`
   just because `--fix` was passed, and ledger health was computed before the
   misplaced issues existed. **Fix:** per-entry accurate status (moved → `info`,
   failed → `error`, undetected → `warning` + repairable), and health recomputed
   so a successful move exits 0 while an unfixed/failed move exits 1.

---

## 3. Live verification (v4.15)

```
> marktrail --root <src> start --title "Track marktrail code fixes" --intent "fix the marktrail allPassed bug"
Created CHG-002 ...

> marktrail --root <src> repair                 (detect only)
  [WARNING] ...CHG-002...: CHG-002 belongs in project "marktrail" (...), not this ledger. ... [repairable: rerun with --fix]
exit 1

> marktrail --root <src> repair --fix
  [INFO] ...CHG-002...: CHG-002 moved to project "marktrail" (...). ...
  moved CHG-002 -> Marktrail:CHG-034 (move CHG CHG-003)
exit 0

> marktrail --root <src> repair                 (re-run: clean)
  All checks healthy.
exit 0

> marktrail --root <src> chg move CHG-002 --to v415-dst
Moved CHG-002 -> _v415-dst:CHG-002
  move-tracking change: CHG-003 (closed)
  the original CHG-002 is closed in place with a pointer to its new home.
```

The v4.15 warn-based guard was replaced by the v4.16 hard error (section 2.2):
a write with no explicit target and no ledger in the cwd now errors with the
active projects listed and writes nothing. Verified live: empty dir → exit 1,
nothing written (neither the empty dir nor the old default project); `init` →
exit 0; read-only `list` → exit 0; explicit `--project`/`--root` → respected.

---

## 4. Full suite

All packages green (`go test ./...`); `go build ./...` and `go vet ./...` clean.
Relocation: 10 tests. Connection: 10 tests.