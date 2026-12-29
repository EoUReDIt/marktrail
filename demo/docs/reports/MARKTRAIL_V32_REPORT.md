# Marktrail v3.2.0 — report

**Date:** 2026-12-21 · **Scope:** the v3.2 milestone — multi-project support and a plugin system so future features can be delivered as plugins. Version bumped 3.1.1 → 3.2.0. Verified against the rebuilt binary, a scratch ledger, and the Sage ledger.

## 1. What shipped (v3.2)

### 1.1 Multi-project support (`marktrail projects`)

A **project** is a directory holding a Marktrail ledger (`.changes/`). The
registry maps short names to roots so commands run without repeating `--root`:

```powershell
marktrail projects add sage "F:/020 DEV Space/Sage/02_inbox/Sage/Sage-Window-Watcher"
marktrail projects add marktrail "F:/020 DEV Space/Marktrail"
marktrail projects list          # * marks the default
marktrail projects use sage      # set the default project
marktrail --project sage list    # one-off override
marktrail projects remove old
```

- **Registry location:** `%APPDATA%\marktrail\projects.json` (Windows) or
  `~/.config/marktrail/projects.json` (elsewhere); override with
  `MARKTRAIL_HOME`. Shared across every workspace on the machine; never
  touches a ledger's TS-compatible layout. Atomic writes (temp + rename).
- **Root resolution priority** for every command: `--root` > `--project` >
  `MARKLINE_ROOT` env > the registry's default project > the cwd. The
  `projects`/`plugins` commands need no root.
- **Implementation:** `internal/projects/projects.go` (Load/Save/Add/Remove/
  SetDefault/Resolve/List); `resolveRoot()` in `internal/cli/cli.go`.

### 1.2 Plugin system (`marktrail plugins`)

Marktrail is a single Go binary, so it cannot dynamically load external
plugin files portably on Windows (Go's `plugin` package is
Linux/macOS-only). v3.2 offers two complementary kinds, mirroring how git
ships built-in commands plus user hooks:

1. **Compiled-in plugins** — a Go `Plugin` interface plus a registry
   (`internal/plugin/plugin.go`). A future feature is a type implementing
   `Plugin` that calls `Register` in its `init()`; that is the whole
   contract. This is the "Go interface plugin" model, mirroring Serena's
   `LanguageBackend` (a pluggable unit that observes/augments built-in
   behaviour). The built-in `audit` plugin (`internal/plugin/audit.go`) is
   the template and proof the path works end to end.
2. **Script plugins** — external scripts (`.ps1`, `.cmd`, `.bat`, `.py`,
   `.js`, `.mjs`, `.sh`) dropped into a ledger's `.changes/plugins/`
   directory. They run at lifecycle events as child processes, like git
   hooks. Any language; no recompilation.

- **Lifecycle events:** `init`, `start`, `sync`, `verify`, `submit`, `land`,
  `reopen`. A script plugin declares its events in a sibling `<name>.events`
  file (one per line or comma-separated; absent = all).
- **Context passed to scripts** as environment variables:
  `MARKTRAIL_EVENT`, `MARKTRAIL_ROOT`, `MARKTRAIL_CHANGE`, `MARKTRAIL_ACTOR`.
- **Interpreter resolution:** PowerShell tries `pwsh` then `powershell`;
  Python tries `python`/`python3`/`py`; Node uses `node`. `.sh` is refused
  on Windows (use `.ps1`/`.cmd`).
- **Wiring:** `dispatchPlugins()` in `internal/engine/engine.go` fires the
  compiled-in registry and the script plugins at each lifecycle moment
  (StartChange, SyncChange, VerifyChange, SubmitChange, LandChange,
  ReopenChange, InitLedger). Results are recorded as `plugin`-type events in
  `events.jsonl`. A failing plugin never aborts the operation and never
  touches the guardrails.
- **Inspection:** `marktrail plugins list [--json]`.

## 2. Compatibility decisions

- **Entry format, `config.json`, existing `events.jsonl` types: unchanged.**
  The ledger remains byte-compatible with the TS Markline v1 CLI. The plugin
  system adds only `plugin`-type events (append-only, same schema) and a new
  `.changes/plugins/` directory — both additive, like the v3.1 `ide.json`
  precedent. The multi-project registry lives entirely outside the ledger.
- **Guardrails untouched:** `humanOnlyLand`, human-only trust, SHA-256
  command hashing, shell-operator prohibition, ledger lock. Plugins observe
  lifecycle moments; they cannot change an entry's status or bypass a
  guardrail.
- **`AGENTS_SNIPPET.md`:** unchanged from v3.1.1 (still the full agent guide;
  the TS snippet renderer stays preserved and unused).

## 3. Verification

- **Build:** `go build ./...` and `go vet ./...` clean; `marktrail.exe`
  rebuilt as 3.2.0; `version` prints `marktrail 3.2.0 (Markline v1-compatible)`.
- **Multi-project:** `projects add` ×2, `projects list` (default marked),
  `projects use`, and `--project sage list` all resolve correctly against the
  real Sage ledger (CHG-001..004 listed). Registry round-trips through
  `%APPDATA%\marktrail\projects.json`.
- **Plugins:** `plugins list` shows the compiled-in `audit` plugin and a
  discovered script plugin; a `hello.ps1` script plugin fired on `start`
  (logged `start CHG-005 agent` + `script hello [ok] start (408ms)` event);
  a `probe.ps1` with a comma-separated `submit,land` events file fired on
  both submit and land (`script probe [ok] submit` / `[ok] land`).
- **Byte-compatibility:** `show CHG-001` output is byte-identical to the
  entry file (SHA-256 match) on a scratch ledger; `config.json` schema
  unchanged; the v3.2 additions are additive.
- **Sage ledger:** `repair` healthy with the new binary (4 entries, 61
  events, 0 repaired).
- **Help banner:** v3.2.0 header, `projects` + `plugins` lines, v3.2 notes.

## 4. Known gaps / next steps

- The plugin system is **observational** (lifecycle hooks). It does not yet
  let a plugin *replace* a built-in command the way Serena's
  `get_lsp_tool_class_replacements()` swaps tool classes — that would need a
  deeper engine refactor and is a candidate for v3.3 if a real use case
  appears.
- Script plugins run synchronously inside the ledger lock; a slow script
  slows the command. A future improvement could run them async or with a
  timeout.
- The `audit` compiled-in plugin is deliberately a no-op template; real
  compiled-in features (e.g. an Obsidian-export plugin, a CI-status plugin)
  would be the first production users of the interface.
- Carried from v3.1.1: the `docs/` markdown files and the compiled constants
  are duplicated by design; the VS Code integration plan remains the next
  work item. Sage v0.3 human-call items (installer, GUI pass, git commit)
  unchanged.