# Marktrail 4.6.0: usage report from an agent test run

**Date:** 2026-12-23 · **Tester:** Claude (Claude Code) · **Binary:** `marktrail.exe` 4.6.0

## Verdict

The command flow is easy to pick up, but **the ledger does not yet keep a trustworthy record**. In non-git projects it records no files, it corrupts verification results, and the "human only" guardrails can be passed by leaving out a flag. Fix items 1 to 3 before relying on it.

## What worked

- `--agent` / onboarding, `help`, `list`, `show`, `projects sync` were enough to learn the tool without reading source first.
- Error messages include the right usage line.
- `land` and `trust` refuse when `--actor claude` is given.
- `repair` ran on all 7 registered projects and reported healthy.
- `go build ./...`, `go vet ./...`, `go test ./...` pass.

## Problems, worst first

### 1. Non-git projects record 0 files (reproduced)

`start`, then edit one file and add another, then `sync`: `Synced CHG-002: 0 file(s)`.

- **Cause:** `internal/gitport/gitport.go`, `CollectWorkspaceDiff`. `start` passes no previous files, so no baseline is stored. In the fallback, new files are only added when `len(previousFiles) > 0`, so the list stays empty forever.
- **Effect:** CHG-009 in this project landed with no file list, and `MAP.md` says no files recorded. `submit` and `land` accept empty entries without a warning.
- **Fix:** store a baseline snapshot at `start` (path and hash, separate from `files_touched`) and diff against it. Also check the 200-file cap in the same function, which drops files silently. Warn on submit with 0 files.

### 2. Multi-line check output is corrupted on the next read (reproduced)

After `verify`, the entry holds the full output and `ranAt`. After one more `sync`, `output` is cut to its first line with a stray quote and `ranAt` is `""`.

- **Cause:** `internal/markdown/markdown.go`. `yamlQuote` writes real newlines inside the quoted value, but `itemField` reads one line at a time.
- **Effect:** verification proof is lost. CHG-009 already shows it (`Go test suite`: `ranAt: ""`).
- **Fix:** escape `\n` when writing and unescape in `unquote`, or use a YAML library. Add a write/read/write round-trip test. `markdown` and `engine` have no tests.

### 3. Guardrails default to "human" (confirmed in code; trust also reproduced)

- **Cause:** `parseActor` in `internal/cli/cli.go` returns `human` for an empty or unrecognised value (`Claude`, `gpt`).
- **Effect:** an agent that omits `--actor` can `land` and `trust`. In a scratch ledger, `trust multi` with no `--actor` succeeded when run by me.
- **Fix:** reject unknown actors, and require an explicit `--actor` for `land`, `trust` and `ide`. A flag is still self-declared, so for a real barrier ask for a confirmation at an interactive terminal or the web UI password.
- **Related:** web UI login is currently **disabled**. Its API acts as human, so any local process can use it.

### 4. Old entries can be rewritten with newer work (reproduced for `sync`)

Entry A was submitted with `a.txt`. After starting entry B and creating `b.txt`, `sync` on A listed both.

- **Cause:** `SyncChange` has no status check and diffs the current working tree. `LandChange` also recalculates the diff at land time (code reading, not reproduced), and has no check on the current status.
- **Fix:** freeze `files_touched` at submit; refuse `sync` on submitted or landed entries unless reopened; allow `land` only from submitted.

## Smaller friction

- `recent` is mostly `hook_dispatched` lines. Hide them unless `--all`.
- `projects sync` prints a layout warning under all 7 projects. Make it opt-in.
- Version text drifts: `AGENT_ONBOARDING.md` says v3.1.1 and `marktrail.cmd` says v3.
- The initial "Initialize ledger" entry stays pending in grammar, mcpproxy-notch, mcpproxy-protocol, sage and serena-vscode. Create it already landed.

## Queue at test time (before this report's entry)

| Project | Pending | For review |
| :-- | :-- | :-- |
| marktrail | none | CHG-001 |
| grammar | CHG-001 | none |
| mcpproxy-notch | CHG-001 | CHG-002 |
| mcpproxy-protocol | CHG-001 | none |
| sage | CHG-001, 003, 004, 005 | none |
| serena-vscode | CHG-001 | none |
| siren | CHG-008 (looks unfinished) | none |

Those in other projects were **not** synced or submitted: syncing an older entry can overwrite its file list (item 4).

## Not tested

Web UI and tray in a browser, worktrees, git hooks, plugins, `migrate`, `repair --fix`, TS Markline compatibility.
