# Marktrail API Reference

**Module:** `marktrail` (Go module root) · **Version:** 4.7.1 · **Language:** Go 1.25+
**Format:** JavaDoc-style reference — every package, exported type (class) and
exported function/method, in the order an auditor would read them: data model
first, then the engine, then the supporting libraries, then the executables.

> **Reading convention.** Like JavaDoc, each entry states *what it is* and
> *what it is for*. Unexported (lower-case) identifiers are internal to their
> package and are listed only where an auditor needs them to trace behaviour
> (marked *internal*). Error paths are described in plain language; every
> function that returns `error` fails without partial side effects unless its
> entry says otherwise. All filesystem writes are UTF-8; ledger files use LF
> line endings (see [Byte-compatibility notes](USAGE.md#byte-compatibility-notes)).

**Package dependency map** (who depends on whom):

```
cmd/marktrail ──▶ cli ──▶ engine ──▶ types
                 │        │      ──▶ markdown, paths, plugin, trustport,
                 │        │          gitport, hookport, guide
                 ├──▶ projects ──▶ engine, types
                 ├──▶ layout ──▶ (none)
                 ├──▶ ideport ──▶ paths
                 └──▶ appsettings (standalone)
                 └─▶ codeport ─▶ (cgc external)
                 └─▶ bomport ─▶ (syft external)
                 └─▶ bridge ─▶ (mcpproxy external)
                 └─▶ nanolizeport ─▶ (nanolize external)
                 └─▶ bloodport ─▶ (blood external)
                 └─▶ termport ─▶ (none)
                 └─▶ homeport ─▶ (none)
                 └─▶ editorport ─▶ (fresh/code/notepad external)
                 └─▶ procutil ─▶ (none)
cmd/marktrail-tray ──▶ tray ──▶ server ──▶ engine, appsettings, icon
                                          └──▶ shortcuts (tray only)
```

Packages live under `internal/`, so no outside module can import them; the
only public entry points are the two executables in `cmd/`.

---

# Package `marktrail/internal/types`

**Location:** `internal/types/types.go`

The ledger data model, mirroring the production TypeScript implementation
(`src/shared/ledgerTypes.ts`). The JSON/YAML tags match the Markline v1
frontmatter, config and event formats **exactly**, so an existing `.changes/`
ledger round-trips unchanged: a ledger written by Marktrail can be read by the
TS CLI and vice versa. This package imports nothing from Marktrail; everything
else imports it. It contains the on-disk shapes (the "tables") plus the
status/actor vocabulary and the v4.6 friendly-word mapping.

## Constants

| Constant | Value | Meaning |
| :-- | :-- | :-- |
| `StatusDraft` | `"draft"` | Reserved status; entries created by `start` begin as `active`. |
| `StatusActive` | `"active"` | Work in progress (freshly started, not yet recorded/checked). |
| `StatusVerified` | `"verified"` | Diff recorded and trusted checks ran (passed or intentionally accepted). |
| `StatusSubmitted` | `"submitted"` | Handed over for human review (v4.5 label: *For Review*). |
| `StatusLanded` | `"landed"` | Accepted and merged by the human (v4.5 label: *Approved*). |
| `StatusDiscarded` | `"discarded"` | Decision discarded (v4.19): the CHG stays in the ledger, was never completed, and will not be implemented. |
| `ActorHuman` | `"human"` | The human developer. The only actor allowed to `land`, `trust`, `drop` and `recover`. |
| `ActorAgent` | `"agent"` | Default actor when `--actor` is omitted or unrecognized (v4.19); never silently claims `human`. Agents should pass `agent:<app>` (e.g. `agent:opencode`) so their app name is recorded. |
| `ActorClaude` | `"claude"` | A Claude agent working on the project. |
| `ActorCodex` | `"codex"` | A Codex agent working on the project. |
| `ActorAgent` | `"agent"` | Generic agent identity when the specific one is unknown. |

Statuses and actors are open strings on disk; the constants are the canonical
vocabulary the CLI validates against.

## Type `FileTouch`

One row of the entry frontmatter's `files_touched` list — one file the change
touched, with git-style diff stats.

| Field | Type | On disk | Purpose |
| :-- | :-- | :-- | :-- |
| `Path` | string | `path` | Workspace-relative file path (forward slashes). |
| `Status` | string | `status` | `added`, `modified`, `deleted` or `renamed`. |
| `Insertions` | int | `insertions` | Lines added (from the sync diff). |
| `Deletions` | int | `deletions` | Lines removed. |
| `SHA256` | string | `sha256` | Content hash of the file at sync time (optional; written when the non-git fallback hashes the file). |

## Type `CheckResult`

One verification run recorded on an entry by `verify` — the proof that a
trusted command was executed and what it reported.

| Field | Type | On disk | Purpose |
| :-- | :-- | :-- | :-- |
| `ID` | string | `id` | The check's id from `config.json` `checks`. |
| `Name` | string | `name` | Display name of the check. |
| `Command` | string | `command` | The command that ran (as configured). |
| `CommandHash` | string | `commandHash` | SHA-256 of the command string; must equal the trusted hash or the run is `untrusted`. |
| `Status` | string | `status` | `passed`, `failed`, `untrusted` or `skipped`. |
| `ExitCode` | *int | `exitCode` | Process exit code (nil when the command never ran). |
| `DurationMs` | int64 | `durationMs` | Wall-clock duration of the run. |
| `Output` | string | `output` | Truncated combined stdout/stderr. |
| `RanAt` | string | `ranAt` | UTC ISO timestamp of the run. |

## Type `Frontmatter`

The YAML block between the `---` delimiters of an entry file. This is the
"record" of one change entry.

| Field | Type | On disk | Purpose |
| :-- | :-- | :-- | :-- |
| `ID` | string | `id` | `CHG-###`, unique within the ledger, auto-incremented. |
| `Slug` | string | `slug` | URL-safe title; part of the file name `CHG-###-slug.md`. |
| `Title` | string | `title` | Short imperative summary of the change. |
| `Status` | string | `status` | One of the `Status*` constants. |
| `Actor` | string | `actor` | Who owns the entry (one of the `Actor*` values). |
| `Branch` | string | `branch` | Git branch the change works on (or `workspace` when not a git repo). |
| `Worktree` | *string | `worktree` | Relative worktree path when `--worktree` was used; nil otherwise. |
| `BaseSHA` | string | `base_sha` | Commit the change started from (`""` when not a repo). |
| `HeadSHA` | string | `head_sha` | Latest commit/diff snapshot recorded by `sync`. |
| `CreatedAt` / `UpdatedAt` | string | `created_at` / `updated_at` | UTC ISO timestamps (`YYYY-MM-DDTHH:MM:SS.000Z`). |
| `LandedAt` | *string | `landed_at` | Set only when the entry is landed. |
| `FilesTouched` | []FileTouch | `files_touched` | Per-file diff stats captured by `sync`. |
| `Checks` | []CheckResult | `checks` | Verification proofs captured by `verify`. |
| `MemoryRefs` | []string | `memory_refs` | `[[Note]]` links to long-term knowledge. |
| `Tags` | []string | `tags` | Free-form categorisation. |

## Type `Entry`

A parsed change entry file: the frontmatter plus the four markdown body
sections and provenance.

| Field | Purpose |
| :-- | :-- |
| `Frontmatter` | The YAML block (see above). |
| `Intent` | The `## Intent & Scope` section text. |
| `DiffSummary` | The `## Diff Summary` section (regenerated from `FilesTouched` on write). |
| `VerificationNotes` | The `## Verification Proofs` section (regenerated from `Checks`). |
| `ReviewNotes` | The `## Review & Memory Notes` section (free text; `land` appends the Folder Breakdown here). |
| `RawMarkdown` | The full file content as read (so `show` can print it byte-identical). |
| `FileName` / `RelativePath` | Where the entry lives, for error messages and repair. |

## Type `Event`

One line of the append-only audit trail `.changes/events.jsonl`. Every action
(start, sync, verify, submit, land, reopen, drop, hook dispatch, plugin run, init,
migrate, doctor repair, ide enable/disable) appends one.

| Field | On disk | Purpose |
| :-- | :-- | :-- |
| `ID` | `id` | Unique event id (`evt_…`). |
| `Timestamp` | `timestamp` | UTC ISO timestamp. |
| `Type` | `type` | What happened: `initialized`, `created`, `synced`, `verified`, `submitted`, `landed`, `reopened`, `dropped`, `recovered`, `hook_dispatched`, `plugin`, `migrated`, `doctor_repaired`, `ide_enabled`, `ide_disabled`. |
| `ChangeID` | `changeId` | The entry the event concerns (nil when none). |
| `Actor` | `actor` | Who did it (the v4.6 `recent` command shows this per event). |
| `Summary` | `summary` | One-line human description. |
| `Meta` | `meta` | Optional structured extras (e.g. snapshot hash, hook details). |

## Type `TrustedCheckConfig`

One entry of `config.json`'s `checks` array — a command the human may trust
and that `verify` then runs.

| Field | On disk | Purpose |
| :-- | :-- | :-- |
| `ID` / `Name` | `id` / `name` | Identity and label. |
| `Command` | `command` | The shell command. SHA-256 hashed for trust binding. |
| `Trusted` | `trusted` | Whether the human has granted trust. |
| `TrustedHash` | `trustedHash` | The command hash at the moment trust was granted; a command edit makes the hash diverge and the check is treated as untrusted (detected by `repair`). |
| `TrustedAt` | `trustedAt` | When trust was granted. |
| `RequiredForSubmit` | `requiredForSubmit` | If true, `submit` is refused until this check has a `passed` proof on the entry. |
| `TimeoutMs` | `timeoutMs` | Per-check execution timeout override (v4.4; 0/absent = default 30 s). |

## Type `HookTargetConfig`

The `hooks` block of `config.json` — the three notification targets fired at
`submit`/`land`.

| Field | Purpose |
| :-- | :-- |
| `ObsidianExportEnabled` / `ObsidianExportDir` | Write a markdown note per entry into an Obsidian vault folder. |
| `AletheiaJsonlEnabled` / `AletheiaJsonlPath` | Append a redacted JSONL summary to the Aletheia memory file. |
| `CustomHookEnabled` / `CustomHookCommand` / `CustomHookTrusted`(+`Hash`) | Run an arbitrary external command; obeys the same trust+hash rules as checks. |
| `TriggerOnSubmit` / `TriggerOnLand` | Which lifecycle moments fire the hooks. |

## Type `Config`

`.changes/config.json` — the ledger's configuration.

| Field | On disk | Purpose |
| :-- | :-- | :-- |
| `Version` | `version` | Format version (1). `repair` checks it. |
| `ProjectName` | `projectName` | Display name set by `init --name`. |
| `RequireChecksForSubmit` | `requireChecksForSubmit` | Global switch: submit requires a passing required check. |
| `HumanOnlyLand` | `humanOnlyLand` | **Guardrail (default on):** only `--actor human` may land. |
| `AutoUpdateMap` | `autoUpdateMap` | Regenerate MAP.md after each mutating command. |
| `Checks` | `checks` | []TrustedCheckConfig. |
| `Hooks` | `hooks` | HookTargetConfig. |

## Type `CodebaseMapEntry`

One row of the codebase map (`.changes/MAP.md`) — "which entry last touched
this file".

| Field | Purpose |
| :-- | :-- |
| `Path` | Workspace-relative file path. |
| `LastChangeID` | The newest entry that touched it. |
| `LastSHA` | That entry's head SHA (10 chars in the rendered table). |
| `ChangeCount` | How many entries ever touched it. |
| `LastUpdated` | Timestamp of that entry's update. |
| `LastStatus` | Status of that entry (rendered in the table). |

## Type `WorktreeInfo` / `GitStatusInfo`

Git snapshot used by the engine and the web UI. `GitStatusInfo` carries
`IsGitRepo`, `Branch`, `HeadSHA`, `DirtyFilesCount`, `Worktrees`
([]WorktreeInfo: `Path`, `Branch`, `Head`) and `HooksInstalled`
(`PostCommit`, `PrepareCommitMsg` booleans).

## Type `DoctorIssue` / `DoctorReport`

`repair` (a.k.a. doctor) output. `DoctorIssue` = one problem: `Code`
(stable machine code such as `config_integrity`, `trust_drift`,
`duplicate_id`, `stale_worktree`, `map_drift`, `dangling_file_ref`,
`orphaned_event`), `Severity` (`error`|`warning`), `File`, `Message`,
`Repairable`. `DoctorReport` = `Healthy`, `CheckedEntries`, `CheckedEvents`,
`Issues`, `RepairedCount`.

## Type `HookDispatchRecord`

One line of `.changes/hooks.jsonl` — the outcome of one hook target at one
dispatch: `Timestamp`, `Event` (`on_submit`|`on_land`|`manual_test`),
`ChangeID`, `Target` (`obsidian_export`|`aletheia_jsonl`|`custom_cli`),
`Status` (`ok`|`skipped`|`error`), `Detail`.

## Type `IgnoreStatus`

Result of checking one path against the workspace's ignore rules (v4.4):
`Path`, `Ignored`, `Source` (the matching rule as git reports it, e.g.
`.gitignore:2:build/`, `"builtin"` for the built-in matcher, or `""` when not
ignored).

## Type `LedgerSnapshot`

The full state read behind the `map` command and the web UI's `/api/state`:
`Initialized`, `WorkspaceRoot`, `ChangesDir`, `Config`, `Git`, `Entries`,
`Events`, `CodebaseMap`, `RepoFiles`, `RawMapMarkdown`, `HookLogs`,
`AgentsSnippet`. It is a pure read — building one never writes.

## Functions

| Function | For |
| :-- | :-- |
| `ValidActor(s string) bool` | True when `s` is one of the four actor values or a qualified agent identity `agent:<app>` (v4.19, e.g. `agent:opencode`, `agent:claude`, `agent:codex`). |
| `ValidStatus(s string) bool` | True when `s` is one of the six on-disk statuses. |
| `FriendlyStatus(s string) string` | (v4.5) The plain-words label for an on-disk status: Draft / In Progress / Checked / For Review / Approved / Discarded. Unknown values pass through. |
| `NormalizeStatusFilter(raw string) string` | (v4.6) Maps a `--status` value to on-disk statuses: a raw status returns itself; a friendly word expands to its comma list (`pending` → `active,verified`; `review`/`for-review` → `submitted`; `approved`/`landed` → `landed`; `dropped` → `discarded`; `in-progress`, `checked` also work); unknown → `""`. Case-insensitive. |
| `StatusFilterMatches(status, filter string) bool` | (v4.6) True when an on-disk status passes a `NormalizeStatusFilter` result (comma list = OR; empty filter matches everything). |

---

# Package `marktrail/internal/paths`

**Location:** `internal/paths/paths.go`

Path conventions and the ledger lock. Every other package builds its file
locations from here, so the on-disk layout is defined in exactly one place.

**The ledger layout** (all functions take the workspace `root`):

```
<root>/
  .changes/
    config.json      ConfigPath
    events.jsonl     EventsPath      (append-only audit trail)
    MAP.md           MapPath         (codebase map)
    hooks.jsonl      HookLogsPath    (hook dispatch log)
    AGENTS_SNIPPET.md                 (agent onboarding context, written by init)
    .lock            LockPath        (writer lock)
    entries/         EntriesDir      (CHG-###-slug.md files)
    exports/         ExportsDir      (Obsidian/Aletheia hook output)
    plugins/          (script plugins, see package plugin)
    ide.json          (IDE integration state, see package ideport)
```

| Function | For |
| :-- | :-- |
| `WorkspaceRoot(customRoot string) (string, error)` | Resolve the ledger root: `--root` > `MARKLINE_ROOT` env > current directory, cleaned and made absolute. |
| `ChangesDir(root) string` | `<root>/.changes`. |
| `EntriesDir(root) string` | `.changes/entries` (one file per change entry). |
| `ExportsDir(root) string` | `.changes/exports` (hook output). |
| `ConfigPath(root) string` | `.changes/config.json`. |
| `EventsPath(root) string` | `.changes/events.jsonl`. |
| `MapPath(root) string` | `.changes/MAP.md`. |
| `HookLogsPath(root) string` | `.changes/hooks.jsonl`. |
| `LockPath(root) string` | `.changes/.lock`. |
| `ResolveInsideDir(baseDir, target string) (string, error)` | *Security:* resolve `target` and refuse the result if it escapes `baseDir` (path-traversal guard used before reading plugin/script paths). |
| `Slugify(input string) string` | Turn a title into a file-name-safe slug (lowercase, non-alphanumerics → `-`). |
| `SanitizeChangeId(id string) (string, error)` | Validate a `CHG-###…` id against `^CHG-\d{3,5}$` and return it, or an error (guards against file paths built from ids). |
| `NewEventID() string` | A unique event id (`evt_` + random hex + timestamp fragment). |
| `WithLedgerLock(root string, fn func() error) error` | *The concurrency guard.* Acquire `.changes/.lock` (create-or-steal), run `fn`, always release. A lock older than 10 s is considered stale and stolen, so a crashed run never deadlocks the ledger. Every mutating engine call runs inside it. |

---

# Package `marktrail/internal/procutil`

**Location:** `internal/procutil/procutil.go`

The v4.7.1 shared child-process helpers. Before v4.7.1 three packages each
carried their own copy of the same tiny helpers; this package is the single
home for them so the copies cannot drift.

## Functions

| Function | For |
| :-- | :-- |
| `FirstLine(s string) string` | The first non-empty line of `s` (trimmed), or `""` — used to pull a version out of `tool --version` output. |
| `VersionSuffix(v string) string` | `" v1.2.3"` for a non-empty version, `""` for an empty one, so messages read "cgc 0.6.15 is installed". |
| `Quote(s string) string` | Wrap `s` in double quotes when it contains whitespace, so a command line survives the `cmd.exe /c` parse. |
| `QuoteArgs(parts ...string) string` | Join parts into a command line, quoting each part that needs it (the `.lnk` arguments string). |
| `ChildEnv() []string` | The environment for a child process Marktrail spawns for the user (terminal, shortcut, tray), with `MARKTRAIL_HOME` removed — the test-isolation override must never leak into spawned children (v4.7.1). |

---

# Package `marktrail/internal/engine`

**Location:** `internal/engine/`

The heart of Marktrail: the command lifecycle, the guardrails, the audit
trail, migration and repair. It mirrors the TypeScript engine function for
function so ledgers stay compatible. The exported constant
`MarktrailVersion` (`"4.7.1"`) is the single source of the version string;
the CLI re-exports it as `cli.Version`.

## Result types

| Type | Fields | For |
| :-- | :-- | :-- |
| `InitResult` | `Initialized`, `CreatedFiles`, `DryRun` | What `init` created (or would create with `--dry-run`). |
| `VerifyResult` | `Entry`, `Results`, `AllPassed` | The updated entry, each check's `CheckResult`, and whether everything passed. |
| `SubmitResult` | `Entry`, `Hooks` | The updated entry and the hook dispatch records fired by submit. |
| `LandResult` | `Entry`, `Hooks` | The updated entry (Folder Breakdown appended) and the hook records fired by land. |
| `MigrationReport` | Migrated/skipped/conflict lists + counts | What `migrate` moved, skipped and why. |

## Lifecycle functions (the git mirror)

All mutating calls run under the ledger lock, append an `Event`, dispatch
plugins, and (when `AutoUpdateMap`) regenerate MAP.md.

| Function | Git mirror | For / guardrails |
| :-- | :-- | :-- |
| `InitLedger(root, projectName, actor string, dryRun bool) (InitResult, error)` | `git init` + first commit | Create `.changes/` (config with empty checks, events, MAP, AGENTS_SNIPPET, seed `CHG-001`). Re-initialising an existing ledger is safe and reports `Initialized: true` without recreating files. `dryRun` only lists what would be created. |
| `StartChange(root, title, actor, intent string, memoryRefs, tags []string, createWorktree bool) (types.Entry, error)` | `git checkout -b` | Open `CHG-###` with status `active`, the next free id, slug from the title, base SHA, optional git worktree. Returns the created entry. |
| `SyncChange(root, id, actor string) (types.Entry, error)` | `git add -A && git status` | Re-read the working tree (or non-git fallback) and record per-file status, +/- lines and hashes into `files_touched`; bump `updated_at`, set `branch`/`head_sha`. **Does not change the entry's status** — the `active` → `verified` step belongs to `verify`. Scans the worktree path when the entry has one. Cheap to re-run. |
| `VerifyChange(root, id, actor string, checkIDs []string) (VerifyResult, error)` | run tests/CI locally | Execute the selected (or all configured) **trusted** checks via `trustport`, record each `CheckResult`, and advance the status to `verified` when every recorded result is `passed` (a landed entry is left alone). Untrusted or edited commands are recorded as `untrusted`, never executed. |
| `SubmitChange(root, id, actor string) (SubmitResult, error)` | `git push` / open PR | Refuse when a required check hasn't passed (per `RequireChecksForSubmit` / `RequiredForSubmit`); set status `submitted`; fire hooks when `TriggerOnSubmit`. |
| `LandChange(root, id, actor string) (LandResult, error)` | merge the PR | **Guardrail:** when `HumanOnlyLand` is set, refuses any actor other than `human`. **v4.20 (CHG-081):** this is the **hard gate** — it sits between For Review (submitted) and Approved (landed); the refusal message names the gate. Sets status `landed` + `landed_at`, appends the `## Folder Breakdown` tree to the entry, fires hooks when `TriggerOnLand`. |
| `ReopenChange(root, id, actor string) (types.Entry, error)` | reopen a PR | Move a submitted/landed entry back to `active`. Refuses discarded entries. |
| `DropChange(root, id, actor string) (types.Entry, error)` | discard a PR | **v4.19:** Hard-gated human only — non-human actors are refused with a warning that only the user should discard a decision. Marks one CHG `discarded` with a `## Drop note` and a `dropped` event; keeps the entry in the ledger with `landed_at` cleared, meaning never completed and will not be implemented. Refuses landed or already-discarded entries; all other lifecycle functions refuse discarded entries. |
| `RecoverChange(root, id, actor string) (types.Entry, error)` | restore a discarded PR | **v4.19:** Hard-gated human only — non-human actors are refused with a warning aimed at autonomous agents. Restores one discarded CHG to `active`, clears `landed_at`, strips the `## Drop note`, and writes a `recovered` event. Refuses non-discarded entries. |
| `TrustCheck(root, checkID string, trusted bool, actor string) (types.Config, error)` | — | **Guardrail:** human-only. Grant/revoke trust for one configured check, recording `TrustedHash`/`TrustedAt`. |
| `TestHookDispatch(root, changeID string) ([]types.HookDispatchRecord, error)` | — | Manually fire the hooks for one entry (the `hooks test` command) to check target configuration. |
| `SyncActive(root, actor string, quiet bool) (*types.Entry, error)` | — | `sync` for the most recent `active` entry (one less argument to type). |
| `ActiveID(root string) string` | — | The id of the most recent `active` entry (`""` when none). |

## Gate model (v4.20, CHG-081)

The gate model lives in `internal/engine` (single owner, same pattern as
`types.IsAgent`) and is specified in `blood/design.blood` (proved with
`blood check` + `blood test`):

| Function / constant | For |
| :-- | :-- |
| `HardGateFrom` / `HardGateTo` | The hard-gate edge: `submitted` → `landed`. |
| `HardGatePassed(actor, status string) bool` | Human only, and only from `submitted`. |
| `SoftGateActive(actor, status string) bool` | True for agents from In Progress (active/verified) until approved/landed. Humans are never soft-gated. |
| `SoftGateDirective(actor, status string) string` | The self-check directive the CLI prints at each agent step (`start`/`sync`/`verify`/`submit`): intent at start, diff + proofs at verify, review notes at submit. `""` for humans and terminal statuses. |
| `SoftGateDirectives(status string) map[string]string` | The per-status directive text (without the "Soft gate:" prefix). |

## Package `marktrail/internal/guardport` (v4.20, CHG-083)

The agent redirect engine: the prompt-injection security gate that stops
agents from bypassing the directed route (`marktrail.exe`) by editing
Marktrail's own source code directly. Specified in `blood/design.blood`
(proved with `blood check` + `blood test`).

| Function / constant | For |
| :-- | :-- |
| `DirectedAccess` | `"marktrail.exe"` — the directed access method (the CLI is the only route). |
| `SourceAccessAuthorized(actor, directed, askedByHuman bool) bool` | The two legitimate possibilities: directed to the correct access method, or asked by the human. A human is always authorized. |
| `SecurityGateFires(actor, directed, askedByHuman bool) bool` | True for agents working on the source code unless one possibility holds. |
| `GuardSourceAccess(actor, directed, askedByHuman bool) Guard` | The gate decision: `Authorized`, `Directed`, `AskedByHuman`, `RedirectMessage`, `RedirectCommand`. |
| `RedirectCommand() string` | The human-readable command printed when the gate fires. |
| `RedirectMessage() string` | The redirect message: stop, ask the user, only the user can solve the gate. |
| `InjectionPatterns` | The prompt-injection-style writing patterns the scanner looks for (bypass-ledger, bypass-gate, ignore-previous-instructions, "it's the editor", …). |
| `ScanContent(file, content string) []ScanResult` | Scan file content for injection patterns (line-accurate hits). |
| `ScanRoot(root string) ([]ScanResult, int)` | Walk the project root and scan every source file (skips `.changes/`, `blood/`, `bloodgraph/`, `.git/`, binaries). |
| `Guidance() string` | The agent-facing rule printed by `marktrail guard guidance`. |
| `BuildStatus(actor string) Status` | The status report for `marktrail guard status`. |

## Read functions

| Function | For |
| :-- | :-- |
| `ReadEvents(root string, limit int) []types.Event` | The `events.jsonl` audit trail, **newest first**; `limit` > 0 caps the count. Basis of `recent`. |
| `ReadEntries(root string) []types.Entry` | All parsed entries, sorted by `updated_at` descending. |
| `ListEntries(root, statusFilter string) []types.Entry` | `ReadEntries` filtered through `types.StatusFilterMatches` (so comma lists / friendly words work). |
| `GetLedgerSnapshot(root string) types.LedgerSnapshot` | One consistent read of the whole ledger (config, git, entries, events, map, hook logs, agents snippet) for `map` and the web UI. |
| `BuildCodebaseMap(entries []types.Entry) []types.CodebaseMapEntry` | Compute the "file → last change" table from entries (pure function, also used by repair). |

## Maintenance functions

| Function | For |
| :-- | :-- |
| `Migrate(root string, dryRun bool) (MigrationReport, error)` | Move legacy `.markline/changes/CHG-###.md` stubs into the `.changes/entries/` layout, preserving intent, refs, tags, timestamps. Backs up originals under `.changes/migration-backup/<timestamp>/`; never overwrites (conflicts are reported). `dryRun` previews only. |
| `Repair(root string, repairFix bool) (types.DoctorReport, error)` | The health check: config integrity, trust drift, duplicate ids, invalid frontmatter, stale worktrees, MAP drift, dangling file refs, orphaned events, config version. With `repairFix` it applies the safe repairs; exit/report state distinguishes repaired vs. remaining. |
| `AppendLedgerEvent(root, eventType string, changeID *string, actor, summary string, meta map[string]interface{})` | Append one audit event outside the normal lifecycle (used by non-engine features such as `ideport`). |
| `EnsureInitialized(root string) bool` | True when a ledger already exists (`.changes/config.json` present). |

## Internal (auditor notes)

- `appendEvent` — the only writer of `events.jsonl` (append mode, one JSON
  line per event, TS-compatible schema).
- `dispatchPlugins` — fans a lifecycle `plugin.Event` out to compiled-in and
  script plugins; plugin logs become `plugin`-type events; a plugin failure
  never aborts the caller and never touches the guardrails.
- `defaultConfig` — the v3 config shape (empty `checks`, `humanOnlyLand:
  true`, `autoUpdateMap: true`).
- `findEntryFile` — resolves a `CHG-###` id to its file across the entries
  dir (id is validated by `paths.SanitizeChangeId` first).
- `rebuildEntry` / `markFileDeleted` / `ensureDelimiters` — the low-level
  entry rewrites the repair and lifecycle use (parse → mutate frontmatter →
  re-render, keeping the body sections intact).

---

# Package `marktrail/internal/trustport`

**Location:** `internal/trustport/`

Command trust: what may run as a "verification", and the proof that it was
the exact command the human approved.

## Type `ParsedCommand`

The tokenised view of a command: the program, its arguments, and the
detected shell-operator positions. *(Fields are internal to tokenising; the
public surface is the pair of functions below.)*

## Functions

| Function | For |
| :-- | :-- |
| `HashCommand(command string) string` | SHA-256 of the command string — the trust token. Trust is bound to this hash, so editing a command after trust invalidates it. |
| `IsCheckTrusted(check types.TrustedCheckConfig) bool` | True when the check is marked trusted **and** the current command still hashes to `TrustedHash`. |
| `TokenizeCommand(command string) (ParsedCommand, error)` | Parse the command; **refuses shell operators** (`; | & \` $ < > ( )`) at execution time — the injection guardrail for trusted/custom-hook commands. |
| `ExecuteTrustedCheck(root string, check types.TrustedCheckConfig) types.CheckResult` | Run the check under the guardrails (tokenise → trust check → execute with timeout, default 30 s or `TimeoutMs`) and return the `CheckResult` proof. Never runs an untrusted command. **v4.7.1:** a check that runs out of time returns status ``"timeout"`` (inconclusive, exit code -1) with a message naming ``timeoutMs``, instead of a bare ``"failed"`` - a slow-but-passing suite is not recorded as broken. |

---

# Package `marktrail/internal/markdown`

**Location:** `internal/markdown/`

Byte-exact rendering and parsing of the markdown artefacts: entry files,
MAP.md, the agents snippet, and the folder-breakdown tree. This is where the
TS byte-compatibility contract is enforced (LF endings, exact table
separators, trailing newlines).

## Functions

| Function | For |
| :-- | :-- |
| `RenderChangeMarkdown(fm types.Frontmatter, intent, reviewNotes string) string` | Serialize an entry to its file content: `---` frontmatter `---` + the four body sections (Diff Summary and Verification Proofs regenerated from the frontmatter data). |
| `ParseChangeMarkdown(raw, fileName string) (types.Entry, error)` | The inverse: file content → `types.Entry` (frontmatter + sections). Tolerant of CRLF on read, canonical LF on write. |
| `RenderCodebaseMapMarkdown(entries []types.CodebaseMapEntry, updatedAt string) string` | Render MAP.md from map entries (the exact table format the TS CLI produces). |
| `RenderAgentsSnippetMarkdown(projectName string) string` | *Deprecated, unused:* the original TS v1 agents-snippet renderer, preserved verbatim and verified byte-identical to the TS output. New ledgers use `guide.AgentSnippetMarkdown` instead. |
| `RenderFolderTree(paths []string) string` | The ASCII directory tree for the `## Folder Breakdown` section appended by `land` (directories before files, both alphabetical; directories carry a trailing slash). |
| `StripFolderBreakdown(notes string) string` | Remove a previously appended Folder Breakdown from review notes (used so re-landing doesn't duplicate the tree). |
| `SortEntriesByUpdatedDesc(entries []types.Entry)` | In-place sort by `updated_at` descending (the listing order everywhere). |
| `NowISO() string` | The canonical UTC timestamp format `2006-01-02T15:04:05.000Z`. |

*Internal:* `renderYAML` / `parseYAML` and friends implement the minimal
YAML subset the frontmatter uses (scalars, quoted strings, lists of scalars
and of flat maps) — deliberately small so the format stays human-editable
and TS-compatible.

---

# Package `marktrail/internal/gitport`

**Location:** `internal/gitport/`

Everything Marktrail needs from git — plus the pure-Go fallback for when the
workspace is **not** a git repo (diff via file hashing, ignore rules via a
built-in matcher).

## Types

| Type | For |
| :-- | :-- |
| `DiffResult` | The outcome of one sync diff: changed files (as []FileTouch-ready data), head SHA, dirty count, worktree info. |
| `AttachResult` | What `start --worktree` did: the branch/worktree it created and the path to record on the entry. |
| `IgnorePattern` | One parsed ignore rule (pattern, source file, line) from the v4.4 ignore machinery. |
| `IgnoreRuleSet` | The combined rule set for a workspace (root + per-directory `.gitignore`, `.git/info/exclude`, plus the built-in directory list), built once by `NewIgnoreRuleSet`. |

## Repository functions

| Function | For |
| :-- | :-- |
| `IsGitRepository(root string) bool` | Probes for a git repo (drives all fallback decisions). |
| `InitGitRepository(root string) (bool, string)` | `init --git`: create the repo (and first commit) when absent. Returns success + a detail line. |
| `GetGitStatusInfo(root string) types.GitStatusInfo` | Branch, head SHA, dirty count, worktrees, which marktrail hooks are installed. |
| `ListWorkspaceFiles(root string, maxFiles int) []string` | The repo file listing (or all files under root, ignore-aware) — feeds the codebase map. |
| `CollectWorkspaceDiff(root, baseSHA string, previousFiles []types.FileTouch) DiffResult` | The sync diff: real `git diff --numstat` when a repo + base exist, else the non-git fallback (hash + line-count comparison against the previous sync), both ignore-aware. |
| `AttachBranchOrWorktree(root, changeID, slug string, createWorktree bool) AttachResult` | Create/attach the per-change branch (and worktree when asked) so each CHG works in isolation. |
| `CleanupWorktree(root string, worktreeRel *string)` | Remove a change's worktree when it no longer exists / at repair. |
| `InstallGitHooks(root string) (bool, string)` | Write `post-commit` (sync the ledger on every real commit) and `prepare-commit-msg` (annotate commit messages with the CHG id) hooks. |
| `UninstallGitHooks(root string) (bool, string)` | Restore the original hooks. |

## Ignore rules (v4.4)

| Function | For |
| :-- | :-- |
| `IsIgnored(root, rel string) bool` | One path against the workspace ignore rules (git `check-ignore` when a repo exists, built-in matcher otherwise). |
| `IsIgnoredByGit(root, rel string) bool` | Strictly the git view (used to attribute a rule source). |
| `AddGitignore(root string, patterns []string) ([]string, error)` | Append patterns to `.gitignore`, idempotent (existing lines skipped); returns what was added. |
| `CheckIgnoreStatus(root string, pathsList []string) []types.IgnoreStatus` | Per-path ignored + rule source (the `ignore test` command). |
| `IgnoredFileSources(root string) []string` | Which ignore files exist and apply (the `ignore status` command and web UI). |
| `NewIgnoreRuleSet(root string) *IgnoreRuleSet` | Build/refresh the combined rule set. |
| `CountIgnored(root string, maxFiles int) (int, bool)` | How many files the rules exclude (bool = capped/truncated). |
| `hashFile` / `countLines` *(internal)* | The non-git diff fallback's measurement primitives. |

---

# Package `marktrail/internal/hookport`

**Location:** `internal/hookport/`

The notification targets fired at `submit`/`land` (and `hooks test`):
Obsidian export, Aletheia JSONL memory, custom CLI — plus the secret redaction
applied to everything that leaves the ledger.

| Function | For |
| :-- | :-- |
| `DispatchLifecycleHooks(root string, hooks types.HookTargetConfig, entry types.Entry, event string) []types.HookDispatchRecord` | Run each enabled, triggered target for the entry and return one `HookDispatchRecord` per target. A failing target is recorded (`error`) and never aborts the lifecycle step. |
| `ReadHookLogs(root string, limit int) []types.HookDispatchRecord` | The `hooks.jsonl` log (newest first), for `map`/web UI. |
| `RedactSecrets(input string) string` | Scrub tokens/passwords/keys from hook output before it is exported or logged — the export redaction guardrail. |

*Internal:* `renderObsidianNote` (markdown note per entry), `appendHookLog`
(the hooks.jsonl writer).

---

# Package `marktrail/internal/plugin`

**Location:** `internal/plugin/`

The v3.2 plugin system, mirroring how git ships built-ins plus user hooks:
compiled-in Go plugins (an interface, no dynamic loading — Windows-safe) and
script plugins (external files run as child processes).

## Type `Event`

The lifecycle moments, in order: `EventInit`, `EventStart`, `EventSync`,
`EventVerify`, `EventSubmit`, `EventLand`, `EventReopen`. `AllEvents()`
returns them for docs/validation.

## Type `Context`

What a plugin sees when it fires.

| Field | For |
| :-- | :-- |
| `Event` | Which lifecycle moment fired. |
| `Root` | The ledger workspace root. |
| `ChangeID` | The entry involved (empty when none, e.g. at `init`). |
| `Actor` | Who performed the action. |
| `Extra` | Event-specific data (e.g. verify check results). |

## Type `Plugin` (interface)

The compiled-in contract, modelled on Serena's `LanguageBackend`:

- `Name() string` — unique identifier.
- `OnEvent(ctx Context) error` — called for every lifecycle event; must be
  fast; an error is logged, never propagated (plugins can't break the
  ledger, and the guardrails are enforced above them, not by them).

The built-in `audit` plugin is the reference implementation.

## Type `ScriptPlugin`

A discovered script: `Name` (file name without extension), `Path`, `Events`
(from the sibling `<name>.events` file — one per line, absent = all events),
`Language` (from the extension: `.ps1 .cmd .bat .py .js .mjs .sh`).

## Functions

| Function | For |
| :-- | :-- |
| `Register(p Plugin)` | Register a compiled-in plugin (called from its `init()`); duplicate names are no-ops so double-importing is safe. |
| `Registered() []Plugin` | The compiled-in plugins, in registration order. |
| `Dispatch(ctx Context) []string` | Run all registered plugins for one event; returns their log lines (recorded as `plugin` events by the engine). |
| `PluginsDir(root string) string` | `.changes/plugins`. |
| `DiscoverScripts(root string) []ScriptPlugin` | Scan the plugins dir for script plugins (paths resolved through the `paths.ResolveInsideDir` traversal guard). |
| `RunScripts(root string, ctx Context) []string` | Execute the scripts that handle the current event with the env contract `MARKTRAIL_EVENT`, `MARKTRAIL_ROOT`, `MARKTRAIL_CHANGE`, `MARKTRAIL_ACTOR`; returns one log line per run. |

---

# Package `marktrail/internal/projects`

**Location:** `internal/projects/`

The v3.2 multi-project registry (v4.2 core-folder): short names → ledger
roots, so commands run without repeating `--root`. The registry lives
**outside** any ledger (never touches the TS-compatible layout).

## Types

| Type | For |
| :-- | :-- |
| `Entry` | One registry row: `Name`, `Root`. |
| `Registry` | `Version` + `Entries` + `Default` — the `projects.json` document. |
| `ProjectSummary` | One project's status line for `projects sync` and the web UI: `Name`, `Root`, `Exists`, `Initialized`, `Active` (kept for the web UI), `Pending` (active+verified), `ForReview` (submitted), `Approved` (landed) — the v4.6 friendly counts — `Total`, `LastUpdate`, `IsDefault`. |

## Functions

| Function | For |
| :-- | :-- |
| `CoreDir() / CoreRegistryPath()` | The install-local `<core folder>\config\projects.json` (the folder holding the running binary) — v4.2's primary location. |
| `registryPath()` *(internal)* | The user-wide fallback (`%APPDATA%\marktrail\projects.json` / `~/.config/marktrail/projects.json`). `MARKTRAIL_HOME` overrides both. |
| `ActiveRegistryPath() (string, error)` | Which registry wins: core when present, else user-wide. |
| `AdoptCoreRegistry() (string, bool, error)` | One-time migration: copy the user-wide registry into the core folder (the user-wide file stays as fallback). |
| `Load() (*Registry, error)` / `Save(reg *Registry) error` | Read/write the active registry. |
| `Add(name, root string) (*Registry, error)` | Register (or re-register) a project; optional `--scaffold` is handled by the CLI, which then calls `layout.Scaffold`. |
| `Remove(name string) (*Registry, error)` | Unregister. |
| `SetDefault(name string) (*Registry, error)` | Mark it as the display default (`*`) + web UI opening view. v4.16: never resolves a root — no default-project fallback. |
| `Resolve(name string) (string, error)` | Name → root. Root resolution (v4.16): `--root` > `--project` > env > cwd — there is no default-project step. |
| `List() ([]Entry, error)` | The registered projects. |
| `Summarize() ([]ProjectSummary, error)` | Build the per-project summaries (reads each ledger via `engine.ReadEntries`; missing roots/ledgers are reported, not errors). |

---

# Package `marktrail/internal/layout`

**Location:** `internal/layout/`

The recommended project shape (v4.5, ICM in v4.6, agent/ + blood/ in v4.19):
`src/` (all project files), `seed/` (inspiration material), `ICM/`
(agent-context workspace — the Interpretable Context Methodology), `agent/`
(agent working notes, prompts, orchestration metadata) and `blood/` (Blood
pseudocode — the executable specification agents prove during the run check).
The top level stays for version managers and helpers.

## Constants / variables

- `RecommendedFolders = ["src", "seed", "ICM", "agent", "blood"]` — the shape
  to check/scaffold. The lowercase `icm` spelling is accepted as an alias for
  `ICM` (v4.19).
- `HelperDirs` — top-level directories allowed to sit outside `src/` (`.git`,
  `.vscode`, `.idea`, `.serena`, `.cursor`, …).

## Type `FolderStatus`

The result of a layout check: `OK`, `HasSrc`, `HasSeed`, `HasICM`, `HasAgent`,
`HasBlood`, `Missing` (the recommended folders absent), `OtherTopDirs`
(top-level dirs that are neither recommended nor helper). `Suggestion()` /
`AdvisoryMessage()` render the agent-facing recommendation (v4.19: the
advisory also tells agents to write and test Blood pseudocode in `blood/`).

## Functions

| Function | For |
| :-- | :-- |
| `Check(root string) FolderStatus` | Read-only layout assessment. |
| `Purpose(name string) string` | What a recommended folder is for (agents place files correctly with this). |
| `Scaffold(root string) ([]string, []string, error)` | Create the missing recommended folders, each with a README (the ICM README explains the methodology and credits icm-architect, MIT — RinDig/icm-architect; the blood README explains `blood check`/`blood test` and the pending converter/release-build stages). Returns (created, blocked, error); idempotent. |

---

# Package `marktrail/internal/ideport`

**Location:** `internal/ideport/`

The state of the **IDE integration** (v4.6). The v3.1 feature was split: the
MCP half (registering serena with coding clients) is removed — agents use the
CLI and the plain `.changes/` files. The IDE half remains as a feature that
is **disabled by default and not yet designed**; this package carries only
its state (human-only enable/disable, recorded in `events.jsonl`) so a future
version can implement the integration without migrating state.

State lives in `.changes/ide.json` (outside `config.json`, TS-compatible).

## Types

| Type | For |
| :-- | :-- |
| `StateFile` | The on-disk document: `Enabled`, `EnabledAt`, `EnabledBy`. |
| `StatusInfo` | What `ide status` reports: `Enabled`, `EnabledAt`, `EnabledBy`, plus `Planned` (always true in v4.6 — the integration itself is a stub). |

## Functions

| Function | For |
| :-- | :-- |
| `Status(root string) StatusInfo` | Read the state. Missing/malformed file ⇒ disabled (the default). |
| `Enable(root, actor string) error` | Turn it on (the CLI enforces the human-only guardrail and writes the `ide_enabled` event). |
| `Disable(root string) error` | Turn it off (keeps the file, so the enable history stays readable). |
| `(s StatusInfo) Note() string` | The one-line human description used by the CLI. |

---

# Package `marktrail/internal/appsettings`

**Location:** `internal/appsettings/`

Per-user settings for the web UI / tray (password, port) — **never inside a
ledger**, so ledgers stay human-owned and TS-compatible. Stored at
`%APPDATA%\marktrail\appsettings.json` (or `MARKTRAIL_HOME`).

## Type `Settings`

| Field | On disk | For |
| :-- | :-- | :-- |
| `Version` | `version` | Document version (1). |
| `PasswordHash` / `PasswordSalt` | `passwordHash` / `passwordSalt` | The web-UI login credential as salted SHA-256 (the plaintext is never stored). No password is preset on a fresh install. |
| `TrayEnabled` | `trayEnabled` | Whether the tray app runs. |
| `LoginDisabled` | `loginDisabled` | `serve --login off` state. |
| `Port` | `port` | The web UI port (default `DefaultPort` = 8730). |
| `LastProject` | `lastProject` | UI convenience: the last opened project. |
| `ShortcutVersion` | `shortcutVersion` | v4.7: the shortcut format the tray last registered. When it differs from the binary's version (`"4.7"`), the tray re-registers its shortcuts on start. |

## Functions

| Function | For |
| :-- | :-- |
| `Path() (string, error)` | Where `appsettings.json` lives. |
| `Load() (*Settings, error)` | Read it (defaults when absent). |
| `Save(s *Settings) error` | Persist it. |
| `HashPassword(password string) (hash, salt string, err error)` | Salt + SHA-256 the password. |
| `VerifyPassword(s *Settings, password string) bool` | Constant-time-ish check of a candidate against the stored hash. |

---

# Package `marktrail/internal/server`

**Location:** `internal/server/`

The localhost web UI (v4.0–v4.3): an HTTP server on **127.0.0.1 only**
serving the embedded single-page app (`index.html`) plus a small JSON API
with a login gate. The UI acts as the **human** actor; the engine guardrails
(`humanOnlyLand`, human-only trust) are enforced inside the engine, so the
web layer cannot bypass them.

## Type `Server`

Holds the settings, the in-memory session token set, and the embedded assets.

| Field / constant | For |
| :-- | :-- |
| `SessionTokenLength` (32) | Random hex token length for login sessions (in-memory only, never persisted). |

## Functions

| Function | For |
| :-- | :-- |
| `New(s *appsettings.Settings) *Server` | Build the server with routes: `GET /` (SPA), `POST /api/login` (`{password}` → `{token, actor:"human"}`), `POST /api/logout`, `GET /api/state` (envelope `{snap, overview, project, entryCount, shown, limit, ignoreSources, ignoredCount}`; entries capped to the newest 30, `?limit=` 1..500), `POST /api/action` (`{root|project, action, params}` → sync/verify/submit/land/reopen/drop/trust/projects add+remove). |
| `(s *Server) SetIcon() []byte` | The tray icon bytes (from `internal/icon`). |

*Internal:* `bearer` (token extraction from `X-Marktrail-Token` /
`Authorization: Bearer`), `randomToken`, `writeJSON`, `entryLimit`,
`runAction` (the dispatch table that maps API actions onto engine calls as
actor `human`).

---

# Package `marktrail/internal/tray`

**Location:** `internal/tray/`

The system-tray host (v4.0). Runs the server in a background process,
registers shortcuts on first run, opens the browser, and offers **Open UI** /
**Re-register shortcuts** / **Quit**.

| Function | For |
| :-- | :-- |
| `Run(s *appsettings.Settings, port int) (string, error)` | Start the tray + server; returns the UI URL. Refuses to start when login is on and no password is set. v4.7: registers shortcuts on first run when `appsettings.ShortcutVersion` differs from the binary's `"4.7"`. **v4.7.1:** probes the port before binding (a collision names the owning process) and takes a single-instance lock so two trays cannot coexist. |
| `onReady(url string)` *(internal)* | First-run behaviour: register shortcuts, open the browser. |
| `watchQuitMarker()` *(internal)* | Poll `appsettings.json.quit` every second; **consume** (delete) it when noticed so a stale marker never kills the next tray. |
| `checkPortFree(port int) error` *(internal)* | v4.7.1: probe the port; on a collision return an actionable error naming the process bound to it (via `netstat`/`tasklist`). |
| `acquireInstanceLock() (func(), error)` *(internal)* | v4.7.1: single-instance lock file next to `appsettings.json` (stolen when its pid is gone); returns the release function. |

---

# Package `marktrail/internal/shortcuts`

**Location:** `internal/shortcuts/shortcuts.go`

Windows Desktop + Start Menu shortcut registration (PowerShell COM, works
with `pwsh` or `powershell`). `AppName` = `"Marktrail"`. **v4.7:** shortcuts
are wrapped as `TargetPath=cmd.exe` + `Arguments=/c <command>` — the wrapping
is what makes a shortcut work regardless of where the `.lnk` lives (the
command resolves everything from absolute paths).

| Function | For |
| :-- | :-- |
| `Register() ([]string, error)` | Create/refresh the tray's two `.lnk` files (hidden window); returns the paths written. |
| `ProjectShortcut(lnkPath, marktrailExe, projectRoot string) error` | v4.7: a terminal `.lnk` for one project (`cmd.exe /c "<exe>" --root "<root>" home`, visible window). |
| `Remove()` | Best-effort delete of both shortcuts. |

*Internal:* `lnkScript` (the PowerShell script that writes the `.lnk`),
`targetCommand` (the `cmd.exe /c` wrapping), `quote` (space quoting),
`desktopDir`/`startMenuDir`, `runPS`, `appExe`.

---

# Package `marktrail/internal/guide`

**Location:** `internal/guide/`

The built-in documentation, compiled into the binary and also shipped as
`docs/GIT_MIRROR.md` / `docs/AGENT_ONBOARDING.md` (regenerated from the
binary, so the two never drift).

| Function | For |
| :-- | :-- |
| `GitMirror() string` | The student-facing guide: every Marktrail operation mapped onto the git command it teaches, with the why of each step. Printed by `marktrail guide`. |
| `AgentOnboarding() string` | The agent-facing onboarding context (what Marktrail is, the working loop, the guardrails, the v4.6 quick reference). Printed by `marktrail guide agent` **and** the global `--agent` switch (v4.6). |
| `AgentSnippetMarkdown(projectName string) string` | `AgentOnboarding` + a project-specific footer — the content `init` writes to `.changes/AGENTS_SNIPPET.md`. |

---

# Package `marktrail/internal/cli`

**Location:** `internal/cli/`

The command-line front end: argument parsing, command dispatch, guardrail
messages, and the human-readable output formats. It is a thin layer over
`engine` + the support packages; **all** rules live in the engine, so the CLI
can never bypass them.

## Functions

| Function | For |
| :-- | :-- |
| `Run(argv []string) int` | *The entry point.* Parses args (including the global `--agent` switch, which prints the onboarding context with or without a command), resolves the root (`--root` > `--project` > `MARKLINE_ROOT` > cwd — v4.16: no default-project fallback), applies the wrong-ledger guard to write commands, dispatches the command, prints per-command output or JSON, and returns the process exit code. `fail(...)` prints the error **plus the correct usage of the command that failed** (also inside `--json`'s `error` string). |
| `usageFor(cmd string) string` | The one-line correct usage per command (the "failure hint" feature). |
| `printHelp()` | The full `marktrail help` / no-argument output, including the per-version changelog. |
| `Version` | Re-export of `engine.MarktrailVersion` (`4.7.0`). |

*Internal:* `parseCLIArgs`/`parsedArgs` (the flag parser: positionals +
`key=value`/`key value`/boolean flags), `resolveRoot`, `parseActor` (defaults
to `human`), `splitCSV`, `printJSON`, `yesNo`, `printError`, `findTrayBinary`
(`serve` locates `marktrail-tray.exe`), `reg0Default`, `compiledNames`,
`eventStrings`, `parseIntOr`.

## Commands handled (dispatch table)

`init` · `start` · `sync` · `sync-active` · `active-id` · `verify` ·
`submit` · `land` · `reopen` · `list` (`--status` friendly words,
`--actor`) · `recent` (v4.6) · `show` · `trust` · `repair` · `migrate` ·
`hooks` · `ide` (status/enable/disable - v4.6 disabled/planned feature) ·
`guide` · `projects` · `plugins` · `ignore` (v4.4) · `serve` · `map` ·
`home` · `edit` · `terminal` · `code` · `bom` · `deps` · `nanolize` ·
`bridge` · `shortcut` · `version` · `help`.

---

# Package `marktrail/internal/codeport`

**Location:** `internal/codeport/codeport.go`

The v4.7 code-graph reader: it wraps the codegraphcontext (cgc) CLI
(PyPI, MIT). Marktrail never embeds or registers MCP — cgc's MCP server is
out of scope, and `code` shells out to the `cgc` executable on PATH.

## Type `StatusInfo`

Whether cgc is installed: `Installed` (bool), `Version` (probed version
string), `Path` (resolved executable).

## Type `RunResult`

The envelope every cgc call returns: `Command` (subcommand that ran),
`Root` (project), `ExitCode` (cgc's status), `Output` (stdout+stderr with
cgc's startup banner stripped and leading/trailing newlines trimmed). cgc's
query subcommands have no machine-readable mode (its JSON lives behind the
MCP server), so `--json` wraps this human output in the RunResult.

## Functions

| Function | For |
| :-- | :-- |
| `Status() StatusInfo` | Probe cgc on PATH (version + path, or not installed). |
| `Index(root string, asJSON bool) (RunResult, error)` | `cgc index` — build/refresh the graph for the project (first run indexes all repos; ~20 s). |
| `Find(root, query string, asJSON bool) (RunResult, error)` | `cgc find` — search symbols by name. |
| `FindContent(root, query string, asJSON bool) (RunResult, error)` | `cgc find-content` — full-text search inside indexed files. |
| `Callers(root, symbol string, asJSON bool) (RunResult, error)` | `cgc callers` — who calls this symbol. |
| `Calls(root, symbol string, asJSON bool) (RunResult, error)` | `cgc calls` — what this symbol calls. |
| `Chain(root, from, to string, asJSON bool) (RunResult, error)` | `cgc chain` — the call chain between two symbols. |
| `Stats(root string, asJSON bool) (RunResult, error)` | `cgc stats` — graph statistics (files, symbols, edges). |
| `Dead(root string, asJSON bool) (RunResult, error)` | `cgc dead` — symbols nobody references. |
| `Doctor(root string, asJSON bool) (RunResult, error)` | `cgc doctor` — cgc's own health check. |

*Internal:* `cleanOutput` strips cgc's config/load banner lines; `firstLine`
extracts a version line; `run` is the shared child-process runner — it forces
`PYTHONIOENCODING=utf-8` + `PYTHONUTF8=1` on every cgc child (cgc crashes with
UnicodeEncodeError on emoji through pipes).

---

# Package `marktrail/internal/bomport`

**Location:** `internal/bomport/bomport.go`

The v4.7 Bill of Materials (BOM) and external-dependency registry. The BOM
itself is generated by Syft (Anchore's open-source scanner); the registry
tracks the optional dependencies the feature set uses — blood (v4.19), cgc,
nanolize, syft, fresh — each with an agent install command and human steps.

## Type `Dependency`

One registry entry: `Name`, `Exe`, `Installed`, `Version`, `Path`,
`Purpose` (why the library is here), `InstallAgent` (the command an agent
requests through the permission structure), `InstallHuman` (step-by-step
instructions for the human), `Optional` (always true — none is required).

## Type `InstallResult`

What a gated install produced: `Requested`, `Installed`, `Version`,
`AgentCommand` (Marktrail never runs it itself — the human or the agent's
own permission structure does).

## Type `BOMResult`

One SBOM generation: `Tool` (syft version), `Format`, `Output` (the SBOM
body), `Path` (file written when `--output` was given), `PackageCount`,
`Message` (install hint when syft is missing).

## Functions

| Function | For |
| :-- | :-- |
| `Check() []Dependency` | Probe every registry entry against PATH. |
| `Find(name string) (Dependency, bool)` | Look one dependency up by short name. |
| `RequestInstall(name string) (InstallResult, error)` | The permission-gated install path: returns the agent command (never executed by Marktrail). |
| `Generate(root, format, output string) (BOMResult, error)` | Generate the SBOM via syft (`syft-table` \| `syft-json` \| `syft-cyclonedx`). |

---

# Package `marktrail/internal/bridge`

**Location:** `internal/bridge/bridge.go`

The v4.7 answer to "should Marktrail be an engine, and where does MCP fit?"
in code. Marktrail **is** an engine (`internal/engine` owns state and
guardrails; CLI, web UI and tray are thin clients) and **never** embeds or
registers MCP — MCP stays an external hub (MCPProxy) that agents connect to
separately.

## Type `Status`

The assessment: `Engine` (always `"engine"`), `MCPExposed` (always false),
`CLIOnly` (true), `CodeReader` (names cgc + how it is reached),
`HubReachable` (best-effort probe of `http://127.0.0.1:8089/mcp`),
`Note` (one-paragraph explanation).

## Type `MCPConfig`

The printed (never written) external hub config for an MCP client.

## Functions

| Function | For |
| :-- | :-- |
| `Assess() Status` | The full engine/MCP assessment. |
| `ConfigJSON() (string, error)` | Print-only config JSON for the external hub (MCPProxy at `http://127.0.0.1:8089/mcp`). |
| `CheckReports() map[string]string` | Human-readable status lines for `bridge status`. |
| `EnsureNoMCPFiles(changesDir string) []string` | Guard: report any `mcp`-named files found in a folder (they must not exist in a ledger). |

---

# Package `marktrail/internal/nanolizeport`

**Location:** `internal/nanolizeport/nanolizeport.go`

The v4.7 integration with nanolize (NVlabs, Apache-2.0): a Python CLI and
agent plugin that installs a nano-skill (SKILL.md) into an agent. Marktrail
delegates to the `nanolize` executable and never vendors it.

## Type `StatusInfo` / `DoctorResult` / `RunResult`

Install probe (installed/version/path), doctor output, and the pass-through
envelope (`Command`, `ExitCode` — 127 when not installed, `Output`).

## Functions

| Function | For |
| :-- | :-- |
| `Status() StatusInfo` | Probe nanolize on PATH. |
| `Doctor(root string) (DoctorResult, error)` | Run `nanolize doctor` for the skill health. |
| `SkillSnippet() string` | The nano-skill definition Marktrail ships with (for agents that cannot run nanolize). |
| `Run(root string, args ...string) (RunResult, error)` | Pass arguments through to the nanolize CLI. |

---

# Package `marktrail/internal/bloodport`

**Location:** `internal/bloodport/bloodport.go`

The v4.19 integration with Blood (https://github.com/anomalyco/blood): an
external language paired with Marktrail and used as executable pseudocode for
agent-driven projects. Marktrail detects the `blood` executable on PATH,
delegates checking/testing to it, and never vendors the compiler. Agents write
the design in `<project>/blood/` as `.blood` files and prove it true with
`blood check` + `blood test`; that proof is part of the run check
(`engine.VerifyChange` records the `blood-proof` result, the CI pipeline
carries a `pseudocode` stage). The staged flow — Blood pseudocode → grammar
engine (implemented, `internal/grammarport`) → release build (PENDING,
blocked on the toolchain) — is reported by `Pipeline()`, never silently
skipped.

## Constants

| Constant | Value / meaning |
| :-- | :-- |
| `SourceURL` | `https://github.com/anomalyco/blood` — the external component. |
| `FolderName` | `"blood"` — the project folder holding the pseudocode. |
| `CommandTimeout` | 60 s bound per `blood` invocation. |
| `InstallHint` | Permission-gated install guidance (never installed silently). |

## Types

- `StatusInfo` — install probe (`Installed`, `Version`, `Path`).
- `ProofResult` — proof outcome (`Available`, `HasFolder`, `Files`, `Status`,
  `Passed`, `CheckPassed`, `TestsPassed`, `Steps`, `Message`).
- `Step` — one `blood` command run (`ID`, `Command`, `Status`, `Output`,
  `ExitCode`, `DurationMs`).
- `Stage` — one pipeline stage (`ID`, `Name`, `Status`, `Detail`, `Pending`).

## Functions

| Function | For |
| :-- | :-- |
| `Status() StatusInfo` | Probe the external `blood` CLI on PATH (diag-logged). |
| `FolderPath(root string) string` | `<root>/blood` (does not create it). |
| `Files(root string) []string` | List `.blood` pseudocode files under `blood/` (recursive, sorted, capped). |
| `Proof(root string) ProofResult` | Run `blood check` + `blood test` in `blood/`; missing tool/pseudocode degrades to a skipped advisory, a failing proof reports `failed`. |
| `Pipeline(root string, proof ProofResult) []Stage` | The staged flow: pseudocode (implemented when proven) → grammar engine (implemented) → release build (blocked). |
| `AgentGuidance() string` | The agent rule for v4.19 pseudocode work. |
| `IsAgentActor(actor string) bool` | Whether an actor is an agent identity (everything except explicit `human`). |

---

# Package `marktrail/internal/grammarport`

**Location:** `internal/grammarport/`

The v4.19 grammar engine: the language grammar converter of the Blood
pipeline. **All languages are the same** — they use syntax and structure to
give meaning — so one grammar model serves every direction of conversion. The
engine holds two features:

- **BloodGraph** (`bloodgraph.go`) — reads a codebase or files written in
  another language and converts them entirely into Blood. Source languages:
  go, python, typescript, rust, csharp, java, c (each a `SourceGrammar`
  profile — keywords, comment markers, fn/struct/enum patterns; no compiler
  for the source language is ever vendored). Output lands under
  `<root>/bloodgraph/` (outside `blood/`, so the proof never sees the draft
  conversion). Anything a profile cannot express is preserved as comments.
- **BloodExport** (`blexport.go`) — transcribes Blood files or apps into the
  targeted language: go, python, typescript, rust, csharp, java, c, blood
  (no-op transcription) and json (declarations as structured data). Every
  Blood form maps onto the target's syntax; anything the target grammar
  cannot express is preserved as comments.

The engine also queries context available on the machine (`context.go`): if
the user has an MCP Hub (MCPProxy), it looks for context providers such as
context7, firecrawl, anysearch and others to determine the grammar of the
target languages; with no hub available it uses best guess — the built-in
profiles plus the agent's direction.

## Constants

| Constant | Value / meaning |
| :-- | :-- |
| `EngineName` | `"grammar-engine"` — the pipeline stage id. |
| `GraphFolderName` | `"bloodgraph"` — the output folder at the project root. |
| `AllTargets` | The export targets in help order. |
| `TargetAliases` | Friendly names/aliases → canonical target. |

## Types

- `TargetGrammar` — a target language's grammar profile (`Name`,
  `Extension`, `CommentLine`, `Indent`, `Keywords`, `Notes`).
- `SourceGrammar` — a source language's grammar profile for bloodgraph
  (`Name`, `Extensions`, `CommentLine`, `CommentBlock`, `FnPattern`,
  `StructPattern`, `EnumPattern`, `KeywordSet`).
- `LanguageInfo` — one row of `languages` (`Kind`, `Name`, `Extension`,
  `Extensions`, `Comment`, `Notes`).
- `Status` — the engine state (`Implemented`, `Targets`, `Sources`,
  `Message`).
- `ContextStatus` — the hub probe result (`HubUp`, `HubEndpoint`,
  `Providers`, `Fallback`).
- `Provider` — one context provider (`Server`, `Tool`, `Kind`).
- `GraphResult` — a bloodgraph run (`SourceLang`, `Files`, `Written`,
  `Skipped`, `Status`, `Message`).
- `ExportResult` — a blood export run (`Target`, `Files`, `Written`,
  `Skipped`, `Status`, `Message`).

## Functions

| Function | For |
| :-- | :-- |
| `ResolveTarget(raw string) (string, bool)` | Map a raw target name (any casing, with aliases) to a canonical target. |
| `Grammars(target string) (TargetGrammar, bool)` | The grammar profile of a target language. |
| `DefaultSourceGrammars() map[string]SourceGrammar` | The built-in source grammars bloodgraph recognizes. |
| `DetectSource(path string) (string, bool)` | Infer the source grammar for a file path (by extension). |
| `SourceKeywords(lang string) []string` | The scanner keyword set for a source language. |
| `Languages() []LanguageInfo` | Every language the engine knows (targets + sources). |
| `Status_() Status` | The engine state for the pipeline stage. |
| `BloodGraph(root string, paths []string, sourceLang string) (GraphResult, error)` | Convert a codebase written in another language entirely into Blood (under `bloodgraph/`). |
| `ConvertToBlood(src, lang, path string) string` | Convert one source file's text into a Blood file. |
| `BloodExport(root string, paths []string, target, outDir string) (ExportResult, error)` | Transcribe Blood files or apps into the targeted language. |
| `ExportTo(src, target, path string) string` | Transcribe one Blood file's text into the target language. |
| `ErrUnknownTarget(raw string) error` | The error for an unsupported export target. |
| `HubReachable() bool` | Probe the local MCP hub (127.0.0.1:8089) with a 1s TCP dial. |
| `DetectProviders() ContextStatus` | Probe the hub for grammar context providers (context7, firecrawl, anysearch, ...); carries the best-guess fallback reason when none are available. |
| `QueryGrammar(ctx, provider, language) (string, error)` | Ask a provider for a language's grammar (best effort, bounded 30s; the `mcpproxy.exe call tool-read` path). |
| `BestGuessGrammar(language, direction string) (TargetGrammar, string)` | The built-in profile fallback, with the agent's direction recorded. |

---

# Package `marktrail/internal/termport`

**Location:** `internal/termport/termport.go`

The v4.7 headless terminal launcher. Every terminal Marktrail opens from the
CLI or the web UI is created with `CREATE_NO_WINDOW`, so no console window
ever flashes on the user's desktop.

## Functions

| Function | For |
| :-- | :-- |
| `OpenTerminal(dir, command string) (*exec.Cmd, error)` | Build the (not yet started) headless process for `command` in `dir`. |
| `RunHeadless(cmd *exec.Cmd)` | Start the process with no window (used by `terminal` and the web-UI action). |
| `ShellCommand(dir string) string` | The shell command for a terminal at `dir` (cmd.exe with the working dir). |
| `EnsureDir(dir string) error` | Create a directory if missing (terminal roots). |
| `applyNoWindow(cmd *exec.Cmd)` | *Internal:* attach `CREATE_NO_WINDOW` to the child. |
| `quoteIfNeeded(s string) string` | *Internal:* quote a path when it contains spaces. |

---

# Package `marktrail/internal/homeport`

**Location:** `internal/homeport/homeport.go`

The v4.7 terminal home page: the ledger, projects and main commands on one
terminal screen, so Marktrail can be operated without the web UI. **Decision
record:** a native Go TUI was chosen over a Node/React renderer such as ink —
ink would add a runtime dependency (Node) to the dependency-free Go binary,
which the v4.7 spec forbids.

## Functions

| Function | For |
| :-- | :-- |
| `Render(root string) string` | Render the home page (ANSI) for the ledger at `root`. |
| `WriteANSI(w *os.File, s string)` | Write the page to a terminal (enables VT processing on Windows). |

---

# Package `marktrail/internal/editorport`

**Location:** `internal/editorport/editorport.go`

The v4.7 editor integration: one command (`edit`) that opens the project in
the best available editor. Detection order: **fresh** (terminal IDE,
sinelaw/fresh) → `$EDITOR`/`$VISUAL` → VS Code (`code`) → notepad. Marktrail
never vendors an editor; a human can also click the web UI's Edit button.

## Type `Candidate`

One editor option: `Name` (`fresh`/`editor`/`vscode`/`notepad`), `Title`,
`Exe` (probed on PATH), `Installed`.

## Functions

| Function | For |
| :-- | :-- |
| `Detect(root string) ([]Candidate, Candidate)` | Probe every candidate; returns all (in order) and the winner. |
| `Open(root, name string, headless bool) (Candidate, error)` | Open the project in the named candidate. |
| `PlatformNote() string` | Platform-specific note (fresh is a terminal IDE for any platform). |

---

# Package `marktrail/internal/icon`

**Location:** `internal/icon/`

The compiled-in application icon (`Data []byte`) used by the tray and the
web UI favicon. `main()` is a dev helper that regenerates the Go source from
a `.ico` file; it is not part of the shipped binaries.

---

# Executables (`cmd/`)

## `cmd/marktrail` — the CLI

`main()` is one line: `os.Exit(cli.Run(os.Args[1:]))`. No logic lives here —
the whole surface is `internal/cli`.

## `cmd/marktrail-tray` — the tray + web UI host

`main()` loads `appsettings`, then runs `tray.Run`. Built with
`CGO_ENABLED=1 -ldflags "-H=windowsgui"` so no console window appears.
`serve --status` reports the port/login state from `appsettings`;
`serve --stop` writes a quit marker file next to `appsettings.json`
(`appsettings.json.quit`) and then waits up to 3 s for the tray to consume
it, reporting `{"stopped": true/false}` — the marker is deleted when noticed,
so a stale marker from a previous run can never kill a fresh tray.

---

# Cross-cutting guarantees (auditor summary)

1. **Guardrails are in the engine, not the interface.** `humanOnlyLand`
   (land) and human-only trust are enforced in `engine`/`trustport`, so CLI,
   web UI and future IDE integration all hit the same walls.
2. **Command injection guardrail.** `trustport.TokenizeCommand` rejects
   shell operators in trusted and custom-hook commands; trust is bound to the
   command's SHA-256, so post-trust edits invalidate it (`repair` detects
   drift).
3. **Concurrency.** One writer at a time: every mutating engine call runs
   under `paths.WithLedgerLock` (steal-on-stale at 10 s).
4. **Audit trail.** Every action appends to `events.jsonl` (actor +
   timestamp); hook outcomes append to `hooks.jsonl`; both are append-only
   and TS-compatible.
5. **Byte compatibility.** Entry format, frontmatter keys, `config.json` and
   `events.jsonl` schema match Markline v1 exactly (see USAGE.md
   byte-compatibility notes); v3.2+ additions are additive and TS-safe.
6. **Secret hygiene.** Hook exports pass through `hookport.RedactSecrets`;
   the web-UI password is stored salted-hash only, outside any ledger.
7. **No network in the engine.** The only network surface is the
   127.0.0.1-bound web UI; the CLI and the agent path are offline. v4.7's
   external tools (cgc, syft, nanolize, fresh) are reached through their own
   CLIs on PATH — Marktrail adds no server and never registers MCP; the
   `bridge` package only *probes* a local MCP hub endpoint (best effort) and
   *prints* hub configs it never writes.
