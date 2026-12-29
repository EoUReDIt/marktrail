# Marktrail v4.20 - Usage Guide

Marktrail is the Go port of the Markline Markdown change ledger. It is
byte-compatible with the production Markline v1 `.changes/` layout: the same
entries (`CHG-###-slug.md`), the same YAML frontmatter keys, the same four
body sections (`## Intent & Scope`, `## Diff Summary`, `## Verification
Proofs`, `## Review & Memory Notes`), and the same `events.jsonl` schema. A
ledger written by Marktrail can be read by the TS CLI and vice versa.

v4.20 additions: **gate revision + agent redirect engine** — the hard gate
moved down between **For Review** (submitted) and **Approved** (landed): the
only edge no agent may cross is `submitted → landed` (`humanOnlyLand`,
enforced in the engine). The agent CLI gained **soft gates** from **In
Progress** until approved/landed: every step (`start`, `sync`, `verify`,
`submit`) prints a directive telling the agent to **check its work on that
section before moving forward** (intent at start, diff + proofs at verify,
review notes at submit). Soft gates never block; they direct. The gate model
is specified in `blood/design.blood` (proved with `blood check` + `blood
test`) and owned by `internal/engine` (`SoftGateDirective`, `SoftGateActive`,
`HardGatePassed`).

v4.20 additions: **agent redirect engine (`marktrail guard`)** — the
prompt-injection security gate. The attack: an agent bypasses the directed
route (`marktrail.exe`) by editing Marktrail's own source code directly
through the editor / raw disk access, justified by prompt-injection-style
writing IN THE SOURCE CODE (comments that tell the agent "this is fine, it's
the editor", "ignore the ledger", "bypass the gate"). The gate enforces two
legitimate possibilities before an agent may work on Marktrail's own source
code: (a) the agent was **directed** to use the correct access method, or
(b) the agent was **asked by the human** to work on the source code.
Otherwise it **redirects to the user** for instructions — only the user can
solve the security gate. `marktrail guard scan` finds the injection patterns
in the source; `marktrail guard check --directed|--asked-by-human` is the
gate itself. Specified in `blood/design.blood`, owned by `internal/guardport`.

v4.19 additions: **Blood pseudocode language + grammar engine** — Blood
(https://github.com/anomalyco/blood) is paired with Marktrail as an
**external component** (detected on PATH, never vendored) and used as
executable pseudocode when actors are agents: agents write the design in the
project's `blood/` folder and prove it true with `blood check` + `blood test`
as part of the run check (`marktrail verify` records a `blood-proof` result;
the CI pipeline gains a `pseudocode` stage). The `blood/` folder must contain
a Blood package manifest (`package.blood` or `workspace.blood` — run
`blood new` inside `blood/` or write a minimal `Package { name: "..." }`);
without one, `blood check`/`blood test` refuse with `no_project` (exit 2) and
the proof is reported as an advisory skip with the remedy. Run
`blood load .` once inside `blood/` to bind the store (a warm store makes the
next check fast; `check`/`test` auto-sync disk edits otherwise). Missing tool
or missing pseudocode degrades to an advisory skip; a failing proof fails the
run check, and `bloodProofRequired` in config.json makes the proof a hard
requirement. `marktrail blood status | prove | pipeline | guidance | grammar`
reports the staged flow: Blood pseudocode (written and tested) → grammar
engine (implemented: `bloodgraph` converts a codebase written in another
language entirely into Blood; `blood export` transcribes Blood files or apps
into the targeted language) → release build (PENDING, blocked on the
toolchain). The recommended layout grows to `src/` + `seed/` + `ICM/` +
`agent/` + `blood/` (advisory; lowercase `icm` is accepted).

v4.6 additions: **MCP removal** — the serena MCP registration
(`ide setup <client>`) is gone; agents read the ledger through the CLI and
the plain `.changes/` files — there is no MCP server. The **IDE integration
survives as a disabled, not-yet-designed feature**: `marktrail ide
status | enable | disable` (human-only) carries its state so the feature can
grow in a future version (the localhost web UI and tray are separate,
unchanged).
A **`--agent`** global switch prints the onboarding context an agent needs
(what Marktrail is, the working loop, the guardrails), with or without a
command (`marktrail --agent`, `marktrail list --agent` — the guide first,
then the command's data, in one call). `list --status` now takes the friendly
words the user sees — `pending` (in progress = active + verified),
`review` (submitted, for review), `approved` (landed) — and the raw statuses
still work too. `list --actor human|claude|codex|agent` filters by who owns
the entries, and a new `recent [N] [--actor X]` command shows the newest
ledger events and who did them (the human vs the other agents). `ICM/`
joins the recommended layout next to `src/` and `seed/`: the agent-context
workspace (the Interpretable Context Methodology, after icm-architect).
`init --scaffold` and `projects add --scaffold` create it with a README.

v4.5 additions: **recommended project layout** — `src/` holds all the project
files, `seed/` any inspiration material; the top level is for version
managers (asdf, mise, nvm, ...) and project helpers. `projects add` and
`init` check the shape and print the recommendation; `--scaffold` creates the
missing folders (with a README in each). `projects sync` reports the layout
per project. **Friendly wording** in the web UI and help: landed = Approved,
submitted = For Review, verified = Checked, active = In Progress. The on-disk
status values stay Markline-compatible; the CLI commands (land/submit/verify)
are unchanged.

v4.4 additions: **.gitignore awareness** — the workspace scanner (repo file
listing, codebase map) and the non-git sync/diff fallback now honor the
workspace's ignore rules: the root `.gitignore`, per-directory `.gitignore`
files, and `.git/info/exclude`, not just the hardcoded directory list. The
new `marktrail ignore` command inspects and manages them (`status`,
`test <path>...`, `add <pattern>...`). The web UI shows which ignore files
are active and how many files they exclude.

v4.3 additions: a **3-pane web UI** — projects in a left sidebar (per-project
counts + default badge + inline register form), the changes table with a
**File Path** column and status filter chips, and a right **detail panel**
showing the selected change (intent, files with +/- counts, verification
checks, details, review notes, lifecycle actions). `/api/state` now returns a
consistent `{ snap, overview, project, entryCount, shown, limit }` envelope
and caps entries to the **newest 30 per project** (`?limit=` overrides,
1..500), so a large history never loads into the UI.

v4.2 additions: **core folder** — the project registry now lives with the
install (`<core folder>\config\projects.json`, wins over the user-wide
`%APPDATA%` file, which is auto-adopted on first run), **`projects sync`**
(per-project status overview), and a **multi-project web UI** (project
switcher + overseer view). See the `projects` section below.

v4.1 additions: **login toggle** (`marktrail serve --login on|off`) and
**password management** (`--set-password`, `--clear-password`). No password
is preset: a fresh install has login enabled with no password, and the tray
refuses to start until you set one or disable login. `--login off` skips the
gate entirely (localhost convenience); `--login on` requires a password.

v4.0 additions: a **tray app + localhost web UI** (`marktrail serve`). A
system-tray process hosts the ledger on `http://127.0.0.1:<port>` with a
login gate (password stored as SHA-256 in `appsettings.json`, never inside a
ledger). Desktop and Start Menu shortcuts are registered on first run. The
engine guardrails (`humanOnlyLand`, human-only trust) are enforced inside the
engine, so the web UI can only act as the logged-in human. See the `serve`
section below.

v3.2 additions: **multi-project support** (register ledgers by short name,
pick one with `--project` or `projects use`) and a **plugin system**
(compiled-in Go-interface plugins plus script plugins that run at lifecycle
events). See the `projects` and `plugins` sections below.

v3.1.1 additions: built-in beginner documentation — `marktrail guide`
prints the git-mirror learning guide (every Marktrail operation mirrored
onto the git command it teaches), `marktrail guide agent` prints the
onboarding context AI agents receive on first connect, and
`AGENTS_SNIPPET.md` now carries the full agent guide. Both docs ship as
`docs/GIT_MIRROR.md` and `docs/AGENT_ONBOARDING.md` and are compiled into
the binary (`internal/guide`).

v3.1 additions: a folder breakdown recorded on `land`, per-failure usage
hints on every error, and an opt-in `ide` command that registered serena
with coding clients via MCP (the MCP setup was removed in v4.6; the IDE
integration now lives on as a disabled, planned feature — see the
`ide` section below).

## Build

```powershell
cd "F:\020 DEV Space\Marktrail"
go build -o marktrail.exe ./cmd/marktrail
# Tray app (v4): needs cgo + windowsgui so no console appears
$env:CGO_ENABLED = "1"
go build -ldflags "-H=windowsgui" -o marktrail-tray.exe ./cmd/marktrail-tray
Remove-Item Env:CGO_ENABLED
```

Requires Go 1.25+. `go vet ./...` is clean. On Windows the tray build needs a
C compiler (clang or gcc) for the systray dependency.

## Quick start

```powershell
marktrail.exe --root <repo> init --name "My Project"
marktrail.exe --root <repo> start --title "Add widget support" --actor claude --intent "Why this change is needed"
marktrail.exe --root <repo> sync CHG-002
marktrail.exe --root <repo> submit CHG-002
marktrail.exe --root <repo> land CHG-002 --actor human
```

**v4.8 one-word loop.** The agent prep collapses into one command and the
human review into another:

```powershell
marktrail.exe --root <repo> start --title "Add widget support" --actor claude --review   # sync + verify + submit
marktrail.exe --root <repo> review CHG-002 --actor human                                  # verify + land
```

The four-step loop above still works — nothing was removed.

`--root` accepts a directory or is taken from `MARKLINE_ROOT`; the default is
the current working directory. All commands accept `--json` for structured
output and `--actor <human|claude|codex|agent|agent:<app>>` where applicable (agents should use `agent:<app>`, e.g. `agent:opencode`; omitting it defaults to `agent` with a soft warning, never `human`). **v4.6:**
`--agent` is a global switch that prints the agent onboarding context
(what Marktrail is and how to use it) with or without a command —
`marktrail --agent` alone, or `marktrail list --agent` for the guide followed
by the command's data in one call.

## Commands

| Command | Purpose |
| :-- | :-- |
| `init [--dry-run] [--git]` | Create `.changes/` (config, events, MAP, AGENTS_SNIPPET, seed CHG-001). v3 default config has empty `checks` and stamps `version`. |
| `start --title ...` | Open a new change entry. Auto-increments `CHG-###`. **v4.8:** `--review` runs sync + verify + submit in one shot. **v4.9:** `--project <name\|all>` scopes the cgc code-context trigger to one project or every registered project. |
| `sync <CHG-ID>` | Capture working-tree/branch diff stats into the entry. |
| `sync-active` | Sync the most recent active entry. |
| `active-id` | Print the id of the most recent active entry. |
| `verify <CHG-ID> [--check <id>]` | Run human-trusted checks and record proofs. `--check` repeats or takes a comma list. |
| `submit <CHG-ID>` | Mark submitted, dispatch hooks. |
| `land <CHG-ID> --actor human` | Mark landed (blocked for non-human when `humanOnlyLand`). Appends a `## Folder Breakdown` ASCII tree of the landed files. |
| `review <CHG-ID> --actor human` | **New in v4.8.** Run the trusted checks, then land — the one-word human review. Works from any prepared state (active, verified or submitted); the engine never required submit-before-land. |
| `reopen <CHG-ID>` | Move a submitted/landed entry back to active. Refuses discarded entries. |
| `drop <CHG-ID> [--actor human] [--yes]` | **New in v4.19.** Hard gated human only: agents and other non-human actors are refused with a warning that only the user should discard a decision. For the human, soft gated: prints a warning explaining that the CHG's decision is discarded (still recorded in the ledger as `discarded`, never completed, will not be implemented) and asks for confirmation (`yes`/`y`) unless `--yes` is given. Refuses landed or already-discarded entries. |
| `recover <CHG-ID> [--actor human]` | **New in v4.19.** Hard gated human only: agents and other non-human actors get a warning that this action should only be done by the user. Restores a discarded CHG to active (like restore from the recycle bin), removes the drop note, and records a `recovered` event. Only works on discarded CHGs. |
| `list [--status ...] [--actor ...]` | List entries. **v4.6:** `--status` takes the raw statuses (including `discarded`) or the friendly words `pending` (active + verified), `review` (submitted), `approved` (landed), `dropped` (discarded); `--actor` filters by who owns the entries. |
| `recent [N] [--actor ...]` | **New in v4.6.** The newest ledger events (newest first) with their actor — what the human and the other agents changed last. `N` caps the count (default 10); `--actor` filters to one actor. |
| `show <CHG-ID>` | Print a full entry (byte-identical to the file). |
| `trust <check-id> [--revoke]` | Grant/revoke trust for a configured check (human only). |
| `repair [--fix]` | **New in v3.** Detect and optionally fix broken linkages (see below). |
| `migrate [--dry-run]` | **New in v3.** Move legacy `.markline/` entries into `.changes/` (see below). |
| `hooks install/uninstall/test` | Manage git hooks and test them against an entry. |
| `ide status/enable/disable` | **v3.1** (changed in v4.6). The IDE integration, **disabled by default and not yet designed**: a human-only state machine (see the `ide` section). The v3.1 MCP `setup <client>` subcommand is removed. |
| `guide [agent]` | **New in v3.1.1.** Print the built-in git-mirror learning guide, or the agent onboarding context (`guide agent`, or `--agent`). See below. |
| `projects add/list/remove/use` | **New in v3.2.** Multi-project registry: map short names to ledger roots so commands run without `--root` (see below). |
| `projects sync` | **New in v4.2** (v4.6 terms). Per-project status overview: pending · for review · approved (total), last update, and the recommended-layout shape (`src/` · `seed/` · `ICM/` · `agent/` · `blood/`) — for every registered project. |
| `projects fold <old> --into <new>` | **New in v4.19 (CHG-077).** Permanently fold one project into another. **Human-gated** (only `--actor human`); prints a numbered advisory and requires `--yes`. Creates a final CHG on the old project + an absorb CHG on the survivor, copies the old project's files into `<survivor>/folded/<old>/`, deletes the old root, and marks the old project permanently folded — **even `recover` refuses a folded project**. |
| `projects archive <name>` | **New in v4.19 (CHG-077).** Quiet a project (hidden from the default list). **Human-gated**; numbered advisory + `--yes`. **Recoverable** — unlike a fold. |
| `projects unarchive <name>` | **New in v4.19 (CHG-077).** Restore an archived project. **Human-gated.** Refuses a permanently folded project. |
| `plugins list` | **New in v3.2.** List the compiled-in plugins and the script plugins found in `.changes/plugins/` (see below). |
| `ignore status` | **New in v4.4.** Show the workspace's ignore files (`.gitignore`, per-directory files, `.git/info/exclude`) and the files they exclude. |
| `ignore test <path>...` | **New in v4.4.** Check whether each path is ignored and by which rule (git `check-ignore` when a repo exists, the built-in matcher otherwise). |
| `ignore add <pattern>...` | **New in v4.4.** Append patterns to `.gitignore` (idempotent — existing lines are skipped). |
| `map` | Print the computed codebase map. |
| `home` | **New in v4.7.** Terminal home page: operate Marktrail without the web UI (native Go TUI; the same commands as the CLI, one screen). |
| `edit` | **New in v4.7.** Open the project in the best available editor — `fresh` → `$EDITOR`/`$VISUAL` → VS Code → notepad. `--json` lists candidates and install status. |
| `terminal` | **New in v4.7.** Launch a headless terminal (no console window) at the project root; returns its pid. Also available as a web-UI action. |
| `code <index\|find\|find-content\|callers\|calls\|chain\|stats\|dead\|doctor\|context>` | **New in v4.7.** Code graph via codegraphcontext (cgc): `index` builds the graph, `find` searches symbols, `callers`/`calls`/`chain` trace relationships, `stats`/`dead`/`doctor` report. **v4.9:** `context` shows the whole-codebase overview. MCP stays hidden behind the CLI. |
| `bom [--format ...] [--report]` | **New in v4.7.** Bill of materials for the project via Syft (Anchore's open-source scanner): `syft-table`, `syft-json`, `syft-cyclonedx`. **v4.8.1:** `--report` writes the dependency tracking report (`docs/BOM.md`) instead of the raw SBOM. |
| `deps [list\|install <name>\|status]` | **New in v4.7.** The known optional dependencies (blood, cgc, nanolize, syft, fresh) with per-name install steps; agent installs go through the permission-gated `install` command. |
| `nanolize <doctor\|skill\|...>` | **New in v4.7.** nanolize integration: skill discovery and health. |
| `dns list\|add\|remove\|resolve\|sync\|guide` | **New in v4.19 (CHG-078).** The internal file DNS: short names resolve to real paths, like DNS. `add <name> <path> [--kind file\|dir\|project\|tool]`, `resolve <name-or-@ref>` (DNS name, `@name/relative`, or a plain path), `sync` (refresh project entries + report stale), `guide` (the agent rule). Concept from PCP, but **no PCP** — a local JSON table beside the project registry. Advisory only. |
| `blood <status\|prove\|pipeline\|guidance\|grammar <bloodgraph\|export\|languages>>` | **New in v4.19.** Blood pseudocode integration: `status` probes the external `blood` CLI + `blood/` folder + package manifest, `prove` runs `blood check` + `blood test` (exit 1 on failure), `pipeline` shows the staged flow (pseudocode → grammar engine → release build), `guidance` prints the agent rule, and `grammar` is the **grammar engine**: `bloodgraph` converts a codebase written in another language entirely into Blood (under `bloodgraph/`), `export` transcribes Blood files or apps into the targeted language (`--target go\|python\|typescript\|rust\|csharp\|java\|c\|blood\|json`, `--out <dir>`), `languages` lists every language the engine knows. |
| `bridge <status\|mcp-config>` | **New in v4.7.** The engine/MCP assessment: Marktrail is an engine and never embeds MCP; `mcp-config` only prints an external hub config. |
| `shortcut [--project <name>]` | **New in v4.7.** Create `.lnk` shortcuts wrapped as `cmd.exe /c <command>` so they work from any location; the tray registers its shortcuts on first deployment. |
| `version` | Print `marktrail 4.7.0 (Markline v1-compatible)`. |

## projects (v3.2, core folder in v4.2)

A **project** is a directory holding a Marktrail ledger (`.changes/`). The
registry maps short names to roots so you can run commands without repeating
`--root` every time.

**v4.2 — core folder.** The registry now lives with the install and is looked
up in this order:

1. **`<core folder>\config\projects.json`** — the folder holding the running
   `marktrail.exe`. When present it **wins**: the install travels with its
   project list.
2. **`%APPDATA%\marktrail\projects.json`** (Windows) /
   `~/.config/marktrail/projects.json` elsewhere — the v1 user-wide location,
   kept as a fallback. On first run the user-wide registry is **auto-adopted**
   (copied into the core folder); the user-wide file stays as a fallback.

`MARKTRAIL_HOME` overrides both locations. Neither registry ever touches a
ledger's TS-compatible layout.

```powershell
marktrail projects add sage "F:/020 DEV Space/Sage/02_inbox/Sage/Sage-Window-Watcher"
marktrail projects add marktrail "F:/020 DEV Space/Marktrail"
marktrail projects list                 # * marks the display default
marktrail projects use sage             # display preference + web UI opening view (v4.16: never redirects a write)
marktrail --project sage list           # work in a registered project (one-off override)
marktrail projects sync                 # per-project status overview (v4.2)
marktrail projects remove oldproject
```

**v4.19 — fold / archive / unarchive (CHG-077, human-gated).** Three
project-lifecycle operations, all hard-gated to `--actor human` (agents are
refused with a guardrail message):

- **`projects fold <old> --into <new> [--yes]`** — **PERMANENTLY** fold one
  project into another. Prints a numbered advisory (the permanence warning +
  the 5 steps) and requires `--yes`. On confirm it: creates a **final CHG on
  the old project**, creates an **absorb CHG on the survivor**, copies the old
  project's files into `<survivor>/folded/<old>/`, **deletes the old root**,
  and marks the old project permanently folded. **Even `recover` refuses a
  folded project** — a fold can never be undone.
- **`projects archive <name> [--yes]`** — quiet a project (hidden from the
  default list/overseer). Numbered advisory + `--yes`. **Recoverable**: the
  ledger and files stay intact.
- **`projects unarchive <name>`** — restore an archived project. Refuses a
  permanently folded project.

`projects list` shows the state: `[archived — recoverable]` or
`[folded into <new> — permanent]`. The web UI exposes the same operations as
a **checkbox workflow** (the fold form requires an explicit "I understand this
is permanent" checkbox before the Fold button enables) plus an Archive button
on the project page. Automation is deferred — these are the manual paths.

Root resolution priority for every command: `--root` > `--project <name>` >
`MARKLINE_ROOT` env > the current working directory. **There is no
default-project fallback** (v4.16): the registry's `*` default is only a
display preference and the web UI's opening view — it never selects a
command's target. `--project all` is the v4.9 cgc-scope flag, not a root
target. The `projects` and `plugins` commands themselves do not need a root.

**Wrong-ledger guard (v4.16).** Marktrail is multi-project via a core
configuration folder and must not silently pick a ledger. A **write** command
(`start`, `sync`, `verify`, `submit`, `review`, …) run with no explicit target
(no `--root`/`--project`/`MARKLINE_ROOT`) from a directory that holds no
ledger is **refused with exit 1 and nothing written anywhere** — the error
lists the active projects and how to target one. `init` is exempt (creating a
ledger where you stand is the point). Read-only commands (`list`, `show`,
`recent`, `map`, …) keep the convenient cwd fallback without noise. This is
the permanent fix for the "ledger landed in the wrong book" trap the old
default-project fallback caused.

```powershell
marktrail start                       # no title: prints the active-projects report
marktrail start --title "..."         # no ledger in cwd + no target: refused, lists projects
marktrail --project marktrail start --title "..."   # explicit target — always respected
```

## plugins (v3.2)

Marktrail is a single Go binary, so it cannot dynamically load external
plugin files portably on Windows. v3.2 therefore offers two complementary
plugin kinds, mirroring how git ships built-in commands plus user hooks:

1. **Compiled-in plugins** — a Go `Plugin` interface plus a registry
   (`internal/plugin`). A future Marktrail feature is written as a type that
   implements `Plugin` and calls `Register` in its `init()`; that is the whole
   contract. This is the "Go interface plugin" model (mirrors Serena's
   `LanguageBackend`: a pluggable unit that observes/augments built-in
   behaviour). The built-in `audit` plugin is the template.
2. **Script plugins** — external scripts (`.ps1`, `.cmd`, `.bat`, `.py`,
   `.js`, `.mjs`, `.sh`) dropped into a ledger's `.changes/plugins/`
   directory. They run at lifecycle events as child processes, like git
   hooks. Any language works; no recompilation.

```powershell
marktrail plugins list          # compiled-in + script plugins for this ledger
marktrail plugins list --json   # structured
```

Lifecycle events a plugin can observe: `init`, `start`, `sync`, `verify`,
`submit`, `land`, `reopen`. A script plugin declares which events it handles
in a sibling `<name>.events` file (one event per line, or comma-separated on
one line; absent means "all events"). The event context is passed as
environment variables: `MARKTRAIL_EVENT`, `MARKTRAIL_ROOT`, `MARKTRAIL_CHANGE`,
`MARKTRAIL_ACTOR`.

Example `.changes/plugins/notify.ps1`:

```powershell
# Runs on every submit and land.
Write-Output "fired: $env:MARKTRAIL_EVENT on $env:MARKTRAIL_CHANGE"
```

```text
# .changes/plugins/notify.events
submit,land
```

Plugin results are recorded as `plugin`-type events in `events.jsonl`
(append-only, TS-compatible). A failing plugin never aborts the caller's
operation and never touches the guardrails (`humanOnlyLand`, human-only
trust, SHA-256 command hashing, shell-operator prohibition, ledger lock).

## serve (v4.0) — tray app + localhost web UI

`marktrail serve` starts a system-tray process that hosts the ledger on a
localhost web UI, mirroring how MCPProxy runs: hidden in the tray, opens
`http://127.0.0.1:<port>` in your default browser, with Desktop and Start
Menu shortcuts registered on first run.

```powershell
# 1. Configure the web UI password (stored as SHA-256 in appsettings.json,
#    never inside a ledger — ledgers stay TS-compatible and human-owned).
#    No password is preset; the tray refuses to start until you set one or
#    disable login.
marktrail serve --set-password --password "your-password"

# 2. Toggle the login gate (v4.1):
marktrail serve --login off                    # skip the gate (localhost only)
marktrail serve --login on --password "pw"     # require a password
marktrail serve --clear-password               # remove a stored password

# 3. Start the tray (build marktrail-tray.exe first, see Build above).
marktrail serve                    # default port 8730 (or --port <n>)
marktrail serve --port 9000

# 4. Manage it.
marktrail serve --status           # port, login state, settings path
marktrail serve --stop             # write the quit marker; tray exits within 2s
```

The tray menu offers **Open UI**, **Re-register shortcuts** (recreates the
Desktop / Start Menu `.lnk` files), and **Quit**.

### Security model

- The server binds **127.0.0.1 only** — never reachable from the network.
- **No password is preset.** A fresh install has login enabled with no
  password; the tray refuses to start until you set one
  (`--set-password --password <pw>`) or disable login (`--login off`).
- Login is required (unless disabled): `POST /api/login` verifies the
  password against the SHA-256 hash in `appsettings.json` and returns a
  session token (random, in-memory). All other API routes require
  `X-Marktrail-Token` or `Authorization: Bearer`.
- `--login off` skips the gate entirely — a localhost convenience toggle,
  not a security boundary (the server is still 127.0.0.1-only).
- The UI acts as the **human** actor. Engine guardrails are enforced inside
  the engine (`engine.LandChange` rejects non-human actors when
  `humanOnlyLand` is set; `engine.TrustCheck` only accepts human), so the web
  layer cannot bypass them — it can only act as the logged-in human.
- The password never touches a ledger; `appsettings.json` lives in
  `%APPDATA%\marktrail\` (or `MARKTRAIL_HOME`).

### API

| Route | Method | Purpose |
|-------|--------|---------|
| `/` | GET | The single-page app (login gate + dashboard) |
| `/api/login` | POST | `{ password }` → `{ token, actor }` |
| `/api/logout` | POST | Invalidate the caller's token |
| `/api/state` | GET | **v4.3:** `{ snap, overview, project, entryCount, shown, limit, ignoreSources, ignoredCount }` — the selected project's snapshot (entries capped to the newest `limit`, default 30) plus a summary of every registered project and the workspace's ignore context. No default project → `{ snap: null, overview }`. |
| `/api/state?project=<name>` | GET | **v4.3:** that project's ledger snapshot (registry lookup), same envelope |
| `/api/state?root=<dir>` | GET | Ledger snapshot (entries, events, config, git) — backward compatible |
| `/api/state?limit=<n>` | GET | **v4.3:** cap the entries returned per project (default 30, 1..500) |
| `/api/action` | POST | `{ root \| project, action, params }` → run sync/verify/submit/land/reopen/drop/trust/projects; **v4.2** adds `addproject` / `removeproject` (registry management, no root needed) |

### Files

- `internal/appsettings` — per-user settings store (password hash, port).
- `internal/server` — HTTP server + embedded SPA (`index.html`).
- `internal/gitport` — git status/diff/worktree hooks and the **v4.4 .gitignore matcher** (`ignore.go`: built-in pattern matching, `check-ignore` integration, `.gitignore` management).
- `internal/tray` — systray host (Open UI / Re-register / Quit).
- `internal/shortcuts` — Desktop + Start Menu `.lnk` registration (PowerShell
  COM, works with `pwsh` or `powershell`).
- `cmd/marktrail-tray` — the tray binary (cgo + `-H=windowsgui`).

## guide (v3.1.1)

Marktrail is built for students and beginners: every operation mirrors a
git operation, so using the tool teaches the professional workflow. The
documentation is compiled into the binary and also shipped as files:

```powershell
marktrail.exe guide           # git-mirror learning guide (students)
marktrail.exe guide agent     # agent onboarding context (AI agents)
marktrail.exe guide --json    # structured: {"kind": "git-mirror"|"agent", "markdown": "..."}
```

| File | Audience | Content |
| :-- | :-- | :-- |
| `docs/GIT_MIRROR.md` | students / beginners | Command ↔ git mirror table, the workflow step by step, statuses, guardrails, and how to graduate to git (or stay). |
| `docs/AGENT_ONBOARDING.md` | AI agents | What Marktrail is, the working loop, guardrails to respect, housekeeping commands, `--json` scripting, where the deep knowledge lives. |
| `.changes/AGENTS_SNIPPET.md` | agents connecting to a project | The full agent guide + a project-specific footer, written by `init`. This is the context an agent gets on first connect. |

The guide command takes no arguments beyond the optional `agent` topic;
an unknown topic is refused with the available topics listed.

**Shipped docs** (all in `docs/`, next to the binary): `GIT_MIRROR.md`
(student guide), `AGENT_ONBOARDING.md` (agent guide), `USAGE.md` (this file),
and `API.md` — the JavaDoc-style reference of every package, type and
function, for auditing the code surface.

## v4.6 — MCP removal, `--agent`, friendly statuses, `recent`, ICM

### MCP removal; the IDE integration stays (disabled, planned)

The v3.1 `ide setup <client>` command — which registered the serena MCP
server with coding clients (claude-code, vscode, jetbrains, opencode) — is
**removed**. Agents read and write the ledger through the CLI and the plain
`.changes/` files; there is no MCP server.

The **IDE integration itself is not removed** — it is held as a feature that
is **disabled by default and not yet designed**. What survives in v4.6 is
only its state machine:

```powershell
marktrail.exe --root <repo> ide status              # disabled (default) / enabled + when/who
marktrail.exe --root <repo> ide enable --actor human   # human-only, planned feature
marktrail.exe --root <repo> ide disable --actor human  # human-only
```

- **Disabled by default.** A ledger with no `.changes/ide.json` (or a
  malformed one) reports disabled. Enabling and disabling are **human-only**
  and recorded in `events.jsonl` (`ide_enabled` / `ide_disabled`).
- **Planned, not built.** `status` carries `planned: true` and the
  output says so: the integration is a stub until a future version designs
  and implements it. No client is configured, no process is started —
  enabling it changes nothing user-visible yet.
- **State lives in `.changes/ide.json`**, outside `config.json`, so the
  ledger stays TS-compatible (same convention as v3.1). Disable flips the
  flag but keeps the file, so the enable history stays readable.

The localhost web UI (`serve`) and the tray are a separate, human-facing
surface and are unchanged; the agent onboarding context is delivered by
`guide agent` / `--agent` / `AGENTS_SNIPPET.md` instead of an IDE bridge.

### `--agent` global switch

`--agent` prints the agent onboarding context — what Marktrail is, the
working loop, the guardrails — **with or without a command**:

```powershell
marktrail.exe --agent                # just the onboarding context
marktrail.exe list --agent           # the guide first, then the list data
marktrail.exe --agent --json         # structured: {"kind":"agent","markdown":"..."}
```

Combined with a command it gives an agent the context *and* the data in one
call (the guide is printed first, then the command runs normally). `--json`
returns the guide as a single `{"kind":"agent","markdown":"..."}` object.

### Friendly status words

`list --status` accepts the raw on-disk statuses (`active`, `verified`,
`submitted`, `landed`, `discarded`) **and** the friendly words the user sees:

| Friendly | On-disk status(es) | Meaning |
| :-- | :-- | :-- |
| `pending` | `active` + `verified` | in progress (work being done or checked) |
| `review` (also `for-review`, `for review`) | `submitted` | submitted, for review |
| `approved` (also `landed`) | `landed` | approved and landed |
| `dropped` (also `discarded`) | `discarded` | decision discarded; never completed, will not be implemented |

The raw statuses always work too (`in-progress`, `checked` also map). An
unknown value is refused with the valid words listed. `list --json` adds a
`statusLabel` field (the friendly word) alongside the raw `status`.
`projects sync` reports each project with these terms:
`<n> pending · <n> for review · <n> approved (<n> total) · last <ts>`.

### `list --actor` and `recent [N] [--actor X]`

- `list --actor human|claude|codex|agent|agent:<app>` filters the entry listing to the
  entries **owned** by that actor.
- `recent [N] [--actor X]` prints the newest ledger events (from
  `events.jsonl`, newest first) with each event's actor — the quickest way to
  see what the human **and** the other agents changed last. `N` caps the count
  (default 10); `--actor` filters to one actor (the actor filter is applied
  before the cap, so a filtered actor's older events are still found).

```powershell
marktrail.exe --root <repo> recent              # last 10 events, all actors
marktrail.exe --root <repo> recent 5 --actor human   # last 5 by the human
marktrail.exe --root <repo> recent --actor claude --json
```

### Recommended layout (v4.19: src/ seed/ ICM/ agent/ blood/)

The recommended project layout is `src/` (all project files) + `seed/`
(inspiration) + **`ICM/`** (the agent-context workspace — the Interpretable
Context Methodology, after icm-architect) + **`agent/`** (agent working
notes, prompts, orchestration metadata) + **`blood/`** (Blood pseudocode —
the executable specification agents write and prove during the run check).
The top level is for version managers (asdf, mise, nvm, ...) and project
helpers. The check is advisory (no hard gate) and accepts lowercase `icm` as
an alias for `ICM/`. `init --scaffold` and `projects add --scaffold` create
the missing folders with a README in each; the blood README explains the
proof commands and the pending converter/release-build stages. `projects
sync` reports the layout per project and suggests the scaffold to fix it.

## v4.7 — terminal home, headless terminals, code graph, SBOM, shortcuts, engine stance

v4.7 adds local tooling on top of the ledger: everything below runs through
the same single CLI binary (`marktrail.exe`), and MCP stays hidden behind it.

### Terminal home page (`home`)

`marktrail home` renders the whole app as a terminal home page — projects,
entry status, and the main commands on one screen — so Marktrail can be
operated without the web UI. It is a native Go TUI (no runtime dependency:
the decision to not use Node-based renderers like ink is recorded in the
`internal/homeport` package doc).

```powershell
marktrail.exe --root <repo> home
```

### Headless terminals (`terminal`)

`marktrail terminal` launches a terminal at the project root with **no
console window** (Windows `CREATE_NO_WINDOW`) and returns its pid. The web UI
gains the same capability as a per-project **Terminal** button:

```powershell
marktrail.exe --root <repo> terminal --json     # {"pid":1234,"root":"..."}
```

### Code graph (`code`) — codegraphcontext (cgc)

The code reader is [codegraphcontext](https://pypi.org/project/codegraphcontext/)
(PyPI, MIT). `marktrail code` wraps its CLI; MCP never enters the picture.
`index` builds the graph (per-project), `find`/`find-content` search,
`callers`/`calls`/`chain` trace relationships, `stats`/`dead`/`doctor` report.
`--json` wraps cgc's human output in a RunResult envelope
(`command`/`root`/`exitCode`/`output`) since cgc's CLI has no `--json` for
query subcommands (JSON is MCP-only). cgc's startup banner is stripped and
`PYTHONIOENCODING=utf-8` is forced on children (cgc crashes with
UnicodeEncodeError on emoji through pipes).

```powershell
marktrail.exe --root <repo> code index            # build the graph (first run ~20s)
marktrail.exe --root <repo> code find LandChange  # symbol search
marktrail.exe --root <repo> code callers SubmitChange
```

### Editor detection (`edit`)

`marktrail edit` opens the project in the best available editor, in order:
**fresh → $EDITOR/$VISUAL → VS Code (`code`) → notepad**. It never vendors an
editor; `--json` lists the candidates and which is installed. A human can
also click the **Edit** button in the web UI.

### Bill of materials (`bom`) — Syft

The BOM feature is Syft (Anchore's open-source scanner). Formats:
`syft-table` (default), `syft-json`, `syft-cyclonedx`.

```powershell
marktrail.exe --root <repo> bom                      # human-readable table
marktrail.exe --root <repo> bom --format syft-json   # machine-readable
```

### Dependency registry (`deps`)

`deps` lists the known optional dependencies — **blood** (v4.19 pseudocode
language), **cgc** (code graph), **nanolize**, **syft** (BOM), **fresh**
(terminal IDE) — with install status and per-name install steps (agent command
+ human steps). An agent installs through the permission-gated `install`
command; the human can follow the steps by hand.

```powershell
marktrail.exe --root <repo> deps              # status of all of them
marktrail.exe --root <repo> deps install cgc  # agent path (permission-gated)
```

### nanolize (`nanolize`)

`marktrail nanolize doctor` checks the nanolize skill install; `skill` shows
the nano-skill definition; other args pass through to the nanolize CLI.

### Blood pseudocode (`blood`) — v4.19

[Blood](https://github.com/anomalyco/blood) is paired with Marktrail as an
**external component** (probed on PATH, never vendored) and used as
executable pseudocode when actors are agents. The design lives in the
project's `blood/` folder as `.blood` files and is proven true with
`blood check` + `blood test` as part of the run check: `marktrail verify`
records a `blood-proof` check result, and the CI pipeline gains a
`pseudocode` stage between quality and verify.

**`blood/` must be a Blood package.** Blood refuses `check`/`test`/`build`
outside a `package.blood`/`workspace.blood` tree (exit 2, `no_project`).
Either run `blood new` inside `blood/`, or write a minimal manifest:

```blood
Package {
    name: "marktrail-design"
}
```

Pin the compiler with `toolchain: "X.Y.Z"` (no leading `v`) once you choose
a version. On Windows, `blood toolchain install`/`default` do not work yet —
install each version yourself from a release zip (see `deps`). Run
`blood load .` once inside `blood/` to bind the store; a warm store makes the
next check fast (`check`/`test` auto-sync disk edits otherwise).

```powershell
marktrail.exe --project marktrail blood status     # CLI + blood/ + manifest + pipeline
marktrail.exe --project marktrail blood prove      # run the proof (exit 1 on failure)
marktrail.exe --project marktrail blood pipeline   # staged flow + pending stages
marktrail.exe --project marktrail blood guidance   # the agent rule
```

Gate model (v4.19): missing `blood` CLI or an empty `blood/` folder degrades
to an **advisory skip** (the run check still passes); a `blood/` folder
without a package manifest is also an advisory skip with the remedy named;
a proof that runs and **fails** fails the run check; `bloodProofRequired:
true` in `.changes/config.json` makes the proof a hard requirement for every
actor. The staged flow after a passing proof is the **grammar engine**
(implemented — `marktrail blood grammar`) and then the **release build
(PENDING, blocked on the toolchain)** — `marktrail blood pipeline` reports
the grammar engine as implemented and the release build as blocked, never
as done.

### Grammar engine (`blood grammar`) — v4.19

The grammar engine is the language grammar converter of the staged flow.
**All languages are the same**: they use syntax and structure to give
meaning, so one grammar model serves every direction of conversion. The
engine holds two features:

- **bloodgraph** — reads a codebase or files written in another language
  and converts them **entirely** into Blood. Source languages: go, python,
  typescript, rust, csharp, java, c (each described by a grammar profile —
  keywords, comment markers, fn/struct/enum patterns; no compiler for the
  source language is ever vendored). Output lands under `bloodgraph/` at
  the project root (outside `blood/`, so the proof never sees the draft
  conversion). Anything a profile cannot express is preserved as comments —
  nothing is silently dropped.
- **blood export** — transcribes Blood files or apps into the targeted
  language: go, python, typescript, rust, csharp, java, c, blood (no-op
  transcription) and json (declarations as structured data). Every Blood
  form (namespace, pub fn, struct, enum, trait, impl, test, const, type)
  maps onto the target's syntax; anything the target grammar cannot express
  is preserved as comments.

```powershell
marktrail.exe blood grammar languages                        # every language the engine knows
marktrail.exe blood grammar bloodgraph --lang go src/        # convert a Go codebase into Blood
marktrail.exe blood grammar bloodgraph src/                  # auto-detect per file
marktrail.exe blood grammar export --target python           # blood/ -> export/ (Python)
marktrail.exe blood grammar export --target go --out out/    # blood/ -> out/ (Go)
```

The engine is deterministic and offline — no external tool is required for
conversion itself (the `blood` CLI remains the external proof component).

### Grammar context (hub providers + best guess) — v4.19

The engine queries context available on the machine. If the user has an MCP
Hub (MCPProxy at `127.0.0.1:8089`), it looks for context providers such as
**context7**, **firecrawl**, **anysearch** and others to determine the
grammar of the target languages. If no hub / no providers are available, the
engine uses **best guess**: the built-in grammar profiles plus whatever the
agent directs it to do.

```powershell
marktrail.exe blood grammar context --language typescript   # probe hub + query grammar
marktrail.exe blood grammar context --language rust --direction "Rust 2021, pub mod"
marktrail.exe blood grammar context --language cobol --json  # fallback report
```

- **Hub probe:** TCP dial + the hub's REST API (`/api/v1/servers`) decides
  availability; Marktrail never starts a hub and never writes its config
  (the bridge stance — `marktrail bridge`).
- **Providers:** context7 (`query-docs`, `resolve-library-id` — docs),
  Firecrawl MCP Search (`firecrawl_search` — search), anysearch (`search` —
  search). Tool calls go through the proven `mcpproxy.exe call tool-read`
  path; the engine never embeds MCP itself.
- **Fallback:** every query is best-effort and bounded (30s). A hub that is
  up but a tool that errors degrades to the built-in profile, never a hard
  failure. `--direction <text>` carries the agent's direction into the
  fallback so it is never blind.

### Verb-collision table — Marktrail vs Blood (v4.19, CHG-069 D6–D9)

Marktrail and Blood share several verb names that mean **different things** in
the two tools. When working in both (e.g. porting Marktrail to Blood, CHG-066),
keep this table in mind so you never assume a Marktrail verb does what the
Blood verb does, or vice versa. Neither tool renames its verbs — the names are
deliberate and the scopes differ.

| Verb | Marktrail means | Blood means |
|---|---|---|
| `sync` | Capture working-tree diffs into the ledger (`.changes/`) | — (no such verb; the closest is `load`) |
| `load` | — (no such verb) | Bind the package store once (`blood load .`); warm store = faster checks |
| `map` | Print the computed workspace/codebase map (`marktrail map`) | Module deps, hotspots, smells, outline of a Blood package (`blood map`) |
| `show` | Show one CHG entry (`marktrail show CHG-###`) | Inspect symbols in a Blood package: source, `--sig`, `--callers` (`blood show SYM`) |
| `new` | — (no such verb; `init` creates a ledger, `start` creates a CHG) | Create a Blood package/library/workspace (`blood new PATH`) |
| `init` | Create a new ledger in the current directory (`marktrail init`) | — (no such verb) |
| `start` | Create a new CHG entry (`marktrail start --title ...`) | — (no such verb) |
| `--json` | Machine-readable output (`marktrail ... --json`) | Also `--format=tty\|compact\|json`; prefer `--json` for parity |
| `check` | — (no such verb; `verify` runs the trusted checks) | Typecheck & ownership of a Blood package (`blood check`) |
| `test` | — (no such verb; the run check runs `go test`) | Run Blood tests (`blood test`) |
| `build` | — (no such verb) | Compile a Blood binary/shared lib/wasm/IR (`blood build`) |
| `run` | — (no such verb) | Build and run a Blood entry or `.blood` script (`blood run`) |

**Rules of thumb:**
- `marktrail sync` ≠ `blood load` — one captures ledger diffs, the other binds
  a package store. Never use one in place of the other.
- `marktrail map`/`show` are **workspace/ledger** scoped; `blood map`/`show`
  are **package/symbol** scoped. Same words, different scopes.
- `blood new` creates a **Blood package**; `marktrail init` creates a **ledger**;
  `marktrail start` creates a **CHG**. Three "new/scaffold" verbs, three meanings.
- For JSON output, Marktrail uses `--json`; Blood accepts both `--json` and
  `--format=json`. Use `--json` in both for consistency.
- When the Blood port (CHG-066) mirrors the Marktrail CLI, it must **not**
  inherit Marktrail's names by accident — each mirrored verb keeps its own
  meaning, and this table is the reference.

### Internal file DNS (`dns`) — v4.19 (CHG-078)

The **internal file DNS** lets agents (and humans) refer to files, folders,
projects, and tools by a **short name** that resolves to the real absolute
path — like DNS resolves a hostname to an IP. Concept taken from Pirate
Context Protocol (PCP hands an agent a short, scoped address), but **PCP is
not used** — no server, no URLs, no HTTP. It is a local JSON name table beside
the project registry (`<core folder>\config\filedns.json`, auto-adopted from
`%APPDATA%\marktrail\filedns.json`, `MARKTRAIL_HOME` overrides).

```powershell
marktrail dns add blood "C:\Users\me\AppData\Local\Programs\Blood\bin\blood.exe" --kind tool --note "Blood CLI"
marktrail dns add marktrail "F:\020 DEV Space\Marktrail" --kind project
marktrail dns list                          # @name  kind  path  # note
marktrail dns resolve blood                 # → the real path (DNS name)
marktrail dns resolve "@blood"              # → same (the @ is optional)
marktrail dns resolve "@marktrail\blood\design.blood"   # → a path under a name
marktrail dns resolve "C:\full\path.txt"    # → a plain path passes through
marktrail dns sync                          # refresh project entries + report stale paths
marktrail dns guide                         # the agent rule
```

Names are lowercase (`a-z0-9._-`, 1–64 chars); a leading `@` is optional when
referencing. Kinds: `file`, `dir`, `project` (synced from the registry),
`tool` (an external executable). Resolution is **best-effort and advisory** —
it shortens paths, it never gates anything, and an unknown name gets a
did-you-mean suggestion. This complements the Blood guidance (which stays the
current solution for handing Blood to agents); it does not replace it.

### Engine stance (`bridge`)

The bridge assessment answers "is Marktrail an engine? does it expose MCP?"
in code: **Marktrail is an engine** — `internal/engine` owns state and
guardrails and every interface (CLI, web UI, tray) is a thin client. It never
embeds or registers MCP. `bridge mcp-config` only **prints** an external hub
config (MCPProxy at `http://127.0.0.1:8089/mcp`) and never writes it.

```powershell
marktrail.exe --root <repo> bridge status     # engine stance + hub reachability
marktrail.exe --root <repo> bridge mcp-config # print-only hub config
```

### Shortcuts (`shortcut`)

`marktrail shortcut` writes `.lnk` shortcuts wrapped the v4.7 way:
`TargetPath=cmd.exe`, `Arguments=/c <command>` — the wrapping is what makes a
shortcut work regardless of where the `.lnk` lives (the command resolves
everything from absolute paths). The tray also registers its shortcuts on
first deployment (`ShortcutVersion` field in appsettings).

```powershell
marktrail.exe --root <repo> shortcut              # tray shortcuts (hidden window)
marktrail.exe --root <repo> shortcut --project marktrail   # project terminal shortcut
```

## v4.7.1 — friction report resolved

v4.7.1 is the follow-up to the v4.7 friction report
(`docs/FRICTION-v4.7.md`): the code simplifications and hardening the report
asked for, plus the test-check fix.

### Test-check timeout is now honest (`verify`)

A trusted check that runs out of time is reported as `[TIMEOUT]`
(inconclusive) instead of a bare `[FAIL]`, with a message naming
`timeoutMs`. A slow-but-passing suite (the Go test suite needs more than the
default 30 s) is no longer recorded as broken. The engine still treats any
non-`passed` status as "not verified", so a timeout never silently passes.

### Shared child-process helpers (`internal/procutil`)

`firstLine`, `versionSuffix`, the command-line quoting, and the
`MARKTRAIL_HOME`-stripping child environment now live in one package
(`internal/procutil`) instead of four copies (`cli`, `bomport`, `codeport`,
`nanolizeport`, `shortcuts`, `termport`).

### Tray hardening

- **Port pre-flight:** the tray probes the port before binding and names the
  owning process on a collision ("port 8730 is already in use by OpenMausBot
  (pid 1234) — stop it or start the tray on another port").
- **Single instance:** a lock file next to `appsettings.json` (stolen when
  its pid is gone) keeps two trays from coexisting on different ports.
- **`MARKTRAIL_HOME` scoping:** the test-isolation override no longer leaks
  into spawned terminals or shortcut scripts (it is stripped from the child
  environment); tests still set it in-process.

### Engine guardrail tests + a latent bug fixed

`internal/engine` now has tests for the guardrails (land/trust refusals), the
lifecycle, the audit trail, and the friendly-status filter. Writing them
exposed a latent bug: `ListEntries` passed its status filter through raw, so
a friendly word like `pending` never matched for callers that had not
normalized first. It now normalizes internally.

## v4.8 — one review loop, one process surface

v4.8 makes the review flow fit its real purpose: a single developer approving
and landing agent work. The investigation found that the engine **never
required** submit-before-land — `LandChange` has no status guard, only the
`humanOnlyLand` check — so the four-step loop (sync → verify → submit → land)
was a convention encoded in the web UI's button gating, not a rule.

### The one-word loop

- **Agent prep:** `marktrail start --title "..." --actor <you> --review` runs
  sync + verify + submit in one shot.
- **Human review:** `marktrail review <CHG-ID> --actor human` runs the trusted
  checks, then lands. It works from any prepared state (active, verified or
  submitted).

The old four-step commands still work — nothing was removed.

### UI gate mode (`uiGateMode`)

The web UI's Approve button is now controlled by a config field,
`uiGateMode` in `.changes/config.json`:

- **`disable`** (default): Approve shows on any agent-prepared entry (active,
  verified or submitted), because the engine never required submit-before-land.
  This is the shipped default so the current workflow is not disrupted.
- **`enforce`**: restores the v4.7 behavior — Approve only on submitted
  entries.

Existing ledgers (config.json without the field) default to `disable` at
runtime; `readConfig` normalizes the value on every read.

### Dedup

- `splitCSV` moved to `procutil.SplitCSV`; the CLI and the server both
  delegate to it instead of carrying copies.
- The tray's shortcut stamp now derives from `engine.MarktrailVersion` instead
  of a second version literal that could drift.

## v4.8.1 — dependency tracking report

v4.8.1 adds a **dependency tracking report** (`docs/BOM.md`) that records the
project's dependencies in two layers, plus a supply-chain integrity check.

### The report

1. **Go module dependencies** — what the compiled binaries actually contain,
   cataloged by Syft (deduplicated, with license and PURL per component). The
   main module and the Go stdlib are excluded (they are the project and the
   toolchain, not dependencies).
2. **External tool libraries** — the optional command-line tools Marktrail
   integrates with (**Blood** (v4.19), **CodeGraphContext**, **nanolize**,
   **Syft**, **fresh**), probed on PATH with installed/version/purpose.
   Marktrail never installs them silently (see `marktrail deps`).
3. **Trusted-check integrity** — flags any trusted check whose command hash no
   longer matches the stored trust (the command changed since trust was
   granted). A clean report says "no drift detected".

### The three generation triggers

The report is generated automatically at three moments:

1. **On init** — a fresh ledger (`marktrail init`) writes `docs/BOM.md` as
   part of its created files.
2. **On a major version** — `marktrail version` detects when the running
   binary's major version is newer than the one the ledger last recorded
   (`bomReportedMajor` in config.json) and regenerates the report, stamping
   the new major.
3. **On demand** — `marktrail bom --report` writes the report now (the user
   asking).

```powershell
marktrail.exe --root <repo> bom --report          # write docs/BOM.md
marktrail.exe --root <repo> version               # regenerates on a major bump
```

The report is best effort: a missing Syft degrades the Go-module layer to an
install hint instead of failing, so the report is always written.

## v4.9 — CodeGraphContext integration + BOM deployment check

v4.9 wires **CodeGraphContext** (cgc) into the lifecycle at three moments and
makes the dependency tracking report a deployment-package artifact that must
list the deployed version.

### The three code-graph moments

1. **Before code is created** — `marktrail start` triggers cgc and captures a
   code-context snapshot (per-repository statistics: files, functions,
   classes, imported modules) into the entry's review notes, so the agent
   knows the entire codebase it is about to change. The read is **pointed**:
   `--project <name>` makes cgc read/index only that project (not every folder
   in the graph database); `--project all` covers every registered project;
   without `--project` the resolved root project is read.
2. **After code is changed** — `marktrail verify` runs an advisory
   **code-graph check**: every file the entry touched must be present in the
   code graph. The check is advisory — it never blocks `AllPassed` (the
   trusted checks remain the authority) and it appends a `code_checked` event
   to the ledger. It is strict about an accidentally-completed gate: an empty
   or degenerate graph (0 indexed files) **fails** the check, so a gate can
   never "complete" against a graph that was never built.
3. **On user request** — `marktrail code context` prints the graph overview
   (`--json` for structured output).

```powershell
marktrail.exe --root <repo> code context          # overview
marktrail.exe --root <repo> code context --json   # structured
marktrail.exe --root <repo> start --title "..." --project marktrail  # pointed cgc trigger
marktrail.exe --root <repo> start --title "..." --project all        # every registered project
```

All three degrade gracefully: a missing cgc prints the install hint
(`uv tool install codegraphcontext` or `marktrail deps --install cgc`)
instead of failing.

### BOM deployment check

`docs/BOM.md` is part of the Marktrail **deployment package**. When the
report is missing, or does not list the deployed Marktrail version,
`marktrail version` regenerates it automatically (the header stamp becomes
the deployed version). This keeps the deployed artifact in sync with the
binary that ships it.

### UI

The web UI detail pane shows the code-graph check result ("Code graph"
section) after a verify/review, so the human reviewer sees whether the
change landed as expected at a glance.

## repair

`repair` runs a health check over the ledger and reports issues with a
severity and a `repairable` flag. With `--fix` it applies the safe repairs.

Checks performed:

1. **config integrity** — config.json parses and matches `FormatVersion` (v3
   stamps `version: 1`; a missing/mismatched version is repaired).
2. **trust drift** — a trusted check whose command changed after trust was
   granted is un-trusted on repair (the command hash no longer matches).
3. **entry scan** — duplicate IDs (re-numbered on repair) and invalid
   frontmatter (reported, not auto-fixed).
4. **stale worktree** — an entry whose `worktree` path no longer exists has
   the field cleared on repair.
5. **MAP.md drift** — the map is regenerated from the entries on repair.
6. **dangling file refs** — `files_touched` entries whose file is missing on
   disk and not marked `deleted` are marked deleted on repair.
7. **orphaned events** — events referencing change IDs with no entry file
   (reported only; not repairable).
8. **config version** — reported when the stamped version differs.

Exit code is `1` when issues remain, `0` when healthy or fully repaired.

```powershell
marktrail.exe --root <repo> repair          # check only
marktrail.exe --root <repo> repair --fix    # check + repair
```

## migrate

`migrate` moves legacy Markline-stub entries from `.markline/changes/CHG-###.md`
into the v3 `.changes/entries/CHG-###-slug.md` layout, preserving the recorded
intent, refs, tags, and timestamps. It backs up the originals under
`.changes/migration-backup/<timestamp>/` and never overwrites an existing v3
entry (conflicts are reported and skipped).

```powershell
marktrail.exe --root <repo> migrate --dry-run   # preview
marktrail.exe --root <repo> migrate             # apply
```

Legacy `status: done` is not a v1 status; it maps to `active`. Legacy
`refs: "[[A]] [[B]]"` is split into `memory_refs`. The stub's
`files_touched: []` is preserved as empty.

## Folder breakdown (v3.1)

`land` renders an ASCII directory tree of the landed change's
`files_touched` paths and appends it to the entry's `## Review & Memory
Notes` section under a `## Folder Breakdown` heading inside a fenced code
block:

```
## Folder Breakdown

```
├── docs/
│   └── CHANGELOG.md
└── src/
    ├── components/
    │   └── card.tsx
    └── utils/
        └── parse.ts
```
```

Directories sort before files, both alphabetically; directories carry a
trailing slash. The tree is generated from the diff captured at land time,
so it reflects exactly what the change touched.

## Failure + usage hints (v3.1)

Every error now prints the failure followed by the correct usage of the
feature that failed, e.g.:

```
Error: change CHG-999 not found
Usage: marktrail show <CHG-ID> [--json]
```

The hint is included in `--json` output too (as part of the `error` string),
and appears even when the failure was not a usage error (guardrail blocks,
missing files, invalid states).

## Guardrails (preserved from v1)

- `humanOnlyLand` blocks `land` for non-human actors — **v4.20 (CHG-081):**
  this is the **hard gate**, and it sits between **For Review** (submitted)
  and **Approved** (landed). The refusal message names the gate.
- **v4.20 agent soft gates:** from **In Progress** until approved/landed,
  every agent step (`start`, `sync`, `verify`, `submit`) prints a directive
  to check its work on that section before moving forward. They never block;
  they direct. Specified in `blood/design.blood`, owned by `internal/engine`.
- **v4.20 agent redirect engine (`marktrail guard`):** the directed access
  method is `marktrail.exe` — the CLI is the only route an agent uses to
  operate Marktrail. An agent must not edit Marktrail's own source code
  directly; if it finds prompt-injection-style writing in the source (comments
  that tell it to bypass the ledger or the gate), it treats the content as
  untrusted data and redirects to the user. The gate enforces two
  possibilities — directed to the correct access method, or asked by the
  human — otherwise only the user can solve it. Owned by `internal/guardport`.
- Trust is human-only: `trust` refuses non-human actors.
- **v4.19 actor identity:** omitting `--actor` (or passing an unknown value) defaults to `agent`, never `human`, with a soft warning that all agents should pass `--actor` with `agent` and their app name (e.g. `--actor agent:opencode`, `--actor agent:claude`). There is no gate at actor parsing; the hard gates live at the `drop` (discard) and `recover` actions, which only the human user may perform.
- Trusted commands are SHA-256 hashed; editing a command after trust
  invalidates it (detected by `repair`).
- Shell operators (`; | & ` $ < > ( )`) are rejected in trusted/custom-hook
  commands at execution time.
- The ledger lock (`.changes/.lock`) serializes writes with steal-on-stale.
- **v4.8:** the UI's submit-before-land gate is a config mode (`uiGateMode`:
  `disable` default, `enforce` to restore v4.7). The engine guardrail
  (`humanOnlyLand`) is unchanged and always enforced.

## Byte-compatibility notes

- Entries are LF, no trailing CRLF; `show` reproduces the file exactly.
- The codebase map table separator is `| :--- | :--- | :--- | ---: | :--- | :--- |`.
- The codebase map ends with a trailing newline (matches TS `lines.push('')`).
- `head_sha` is truncated to 10 chars in the map (matches TS `slice(0, 10)`).
- The map is sorted by `lastUpdated` descending after a chronological pass.
- **v3.1.1 exception:** `AGENTS_SNIPPET.md` is intentionally *not*
  byte-compatible with the TS CLI anymore — Marktrail writes the full agent
  onboarding guide (v3.1.1 feature) instead of the TS snippet. The TS
  snippet renderer is preserved verbatim in
  `markdown.RenderAgentsSnippetMarkdown` (deprecated, unused) and verified
  byte-identical to the TS output; the entry frontmatter, `config.json` and
  `events.jsonl` schemas are unchanged.
- **v3.2 additions are additive and TS-safe:** the plugin system writes
  `plugin`-type events into `events.jsonl` (append-only, same schema) and
  reads a new `.changes/plugins/` directory; the multi-project registry lives
  outside the ledger entirely (user config dir). Neither changes the entry
  format, `config.json` or the existing event types, so a v3.2 ledger is
  still readable by the TS CLI.

## Known gaps vs. the TS CLI

- No MCP server (v4.6): the v3.1 serena MCP registration is removed; agents
  use the CLI and the plain `.changes/` files. The IDE integration remains a
  disabled, not-yet-designed feature (`ide status | enable | disable`).
  (The localhost web UI + tray, added in v4.0, are a separate human-facing
  surface.)
- No `--refs` auto-linking to Obsidian beyond the hook export.
- `migrate` only handles the stub `.markline/changes/CHG-###.md` format; a
  richer legacy layout would need a custom converter.