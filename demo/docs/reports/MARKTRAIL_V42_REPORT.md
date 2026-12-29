# Marktrail v4.2.0 — report

**Date:** 2026-12-21 · **Scope:** the v4.2 milestone — the multi-project "core folder" redesign. The registry now lives with the install (core-local, wins over the user-wide file), `projects sync` gives a per-project status overview, and the web UI becomes a true overseer (project switcher + multi-project state). Version bumped 4.1.0 → 4.2.0. Verified against the rebuilt binaries, the live registry (5 projects), and the web API.

## 1. What shipped (v4.2)

### 1.1 Core folder + core-local registry

The registry is no longer only a user-wide file. It is looked up in this
order:

1. **`<core folder>\config\projects.json`** — the folder holding the running
   `marktrail.exe` (the "core folder"). When present it **wins**: the install
   travels with its project list.
2. **`%APPDATA%\marktrail\projects.json`** (Windows) /
   `~/.config/marktrail/projects.json` elsewhere — the v1 user-wide
   location, kept as a fallback.
3. Empty registry → commands error as before.

`MARKTRAIL_HOME` overrides both locations (test isolation preserved).

**Migration (non-breaking):** on first run the user-wide registry is
**auto-adopted** — copied into `<core>\config\projects.json` — so the core
location takes over from then on. The user-wide file stays as a fallback
(delete it to go core-only). The live 5-project registry (grammar, marktrail,
mcpproxy-protocol, sage, siren) was adopted on first run and verified.

- **Implementation:** `CoreDir()`, `CoreRegistryPath()`, `ActiveRegistryPath()`,
  `AdoptCoreRegistry()` in `internal/projects/projects.go`; adoption is called
  (best effort) from `resolveRoot()` in `internal/cli/cli.go`. `Save()` creates
  the core-local registry on a fresh install so the install owns its list from
  the start.

### 1.2 `marktrail projects sync` — per-project status overview

The overseer view: reads every registered root and reports its ledger state.

```
Registry: F:\020 DEV Space\Marktrail\config\projects.json
  grammar          1 active / 2 total · last 2026-12-21T12:56:07.150Z
  marktrail        3 active / 3 total · last 2026-12-21T11:43:08.968Z
  mcpproxy-protocol 1 active / 2 total · last 2026-12-21T10:24:30.778Z
* sage             3 active / 4 total · last 2026-12-21T09:40:57.782Z
  siren            1 active / 5 total · last 2026-12-21T13:08:53.773Z
(* = default)
```

- Missing roots are reported (`MISSING ROOT: <path>`), not errors — the
  overseer shows the problem instead of failing.
- `--json` returns the same data as `projects.ProjectSummary[]`
  (name, root, exists, initialized, active, total, lastUpdate, isDefault).
- **Implementation:** `Summarize()` in `internal/projects/projects.go` (uses
  the same `engine.ReadEntries` the CLI uses, so counts match `marktrail list`).

### 1.3 Web UI: multi-project overseer

- `/api/state` with no params returns `{ snap, overview }` — the default
  project's snapshot **plus** a summary of every registered project. With
  `?project=<name>` it returns that project's snapshot (registry lookup);
  `?root=<dir>` still works for backward compatibility.
- The SPA gains a **project switcher** (dropdown + per-project "open"
  buttons) and a **Projects table** (name, root, active/total, last update,
  missing-root marker) plus an inline **register** form.
- `/api/action` gains `addproject` / `removeproject` (registry management
  from the UI) and accepts `project` (name) instead of `root` on lifecycle
  actions.
- A fresh install with no default project shows the overseer view instead of
  an error.

### 1.4 Guardrails unchanged

- Engine-level: `humanOnlyLand`, human-only trust, SHA-256 command hashing,
  shell-operator prohibition — all untouched.
- Ledger layout: `.changes/` stays byte-compatible with TS Markline v1
  (`FormatVersion = 1`). The core folder's own `.changes/` is just another
  ledger (dogfooding).
- Tray: same login gate, 127.0.0.1-only, SHA-256+salt password, no preset
  password on a fresh install.

## 2. Files changed

| File | Change |
|------|--------|
| `internal/projects/projects.go` | Core-folder registry (CoreDir/CoreRegistryPath/ActiveRegistryPath/AdoptCoreRegistry), Save→core on fresh install, `Summarize()` + `ProjectSummary` |
| `internal/projects/projects_test.go` | **New** — 7 tests (core path, core-wins precedence, adoption, fresh-install save, summarize counts/missing root) |
| `internal/cli/cli.go` | Adoption hook in `resolveRoot`, `projects sync` subcommand, help/usage text, version 4.2.0 |
| `internal/server/server.go` | Multi-project `/api/state` (snap+overview, `?project=`), `addproject`/`removeproject` actions, `project` param on actions |
| `internal/server/server_test.go` | 4 new tests (overview, project param, unknown project, add/remove via API) |
| `internal/server/index.html` | Project switcher, Projects table, register form, overseer view |
| `internal/engine/engine.go` | `MarktrailVersion` 4.1.0 → 4.2.0 |

## 3. Verification

- `go build ./...`, `go vet ./...`, `go test ./...` — all clean (projects +
  server suites pass; 11 new tests).
- Rebuilt `marktrail.exe` + `marktrail-tray.exe` (cgo + `-H=windowsgui`).
- `marktrail version` → `4.2.0 (Markline v1-compatible)`.
- Live registry adoption: `config\projects.json` created with all 5 projects;
  `projects list` / `--project marktrail list` / `projects sync` all correct.
- Web API: `/api/state` (snap + 5-project overview), `?project=grammar`
  (resolves + 2 entries), `/` (SPA with switcher), `addproject` +
  `removeproject` round-trip (200, registry updated).
- Clean state restored: tray stopped, port 8730 free, login enabled with no
  password (fresh-install default).

## 4. Design decisions

- **Core-local wins** (user choice): the install owns its project list; the
  user-wide file is a fallback + migration source. Chosen over "%APPDATA%
  wins" and "merge both" for simplicity and portability.
- **Multi-project overview by default** (user choice): `/api/state` returns
  the default snapshot *plus* the overview, so the SPA needs no second
  request and a no-default install still renders something useful.
- **Adoption is a copy, not a move**: the user-wide registry stays intact as
  a fallback; deleting it is the only way to go core-only.
- **`Save()` writes core on fresh install**: a brand-new machine with no
  registry anywhere gets its first `projects add` written to the core
  location, so the install is self-contained from the start.