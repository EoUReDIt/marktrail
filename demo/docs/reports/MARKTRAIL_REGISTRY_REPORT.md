# Marktrail: remove the default project

Date: 2026-12-23. Review report only. No code, docs or config were changed.

Inspected by text search and file reads. **Serena was not used**: it is installed (2.1.0) but not connected to this session, and the Go language server it needs (`gopls`) was not found. References below have not been confirmed by symbol lookup.

## Goal

CHG-004 says to replace the single-default-folder model with a core folder plus config-registered projects. Only part of that was done. The target is no default anywhere, even when a command names no project.

## Current behaviour

`resolveRoot` (`internal/cli/cli.go:83-113`) picks a folder in this order:

1. `--root`
2. `--project`
3. `MARKLINE_ROOT`
4. the registry's default project
5. the current directory, silently

**Harm:** your live `config\projects.json` has `"default": "serena-vscode"`. A command run inside the Marktrail folder without `--root` or `--project` writes to serena-vscode's ledger.

## Target behaviour

This is my reading of your instruction. Correct it before handing it over if it is wrong.

- Only `--root`, `--project` or `MARKLINE_ROOT` name a folder.
- Nothing named: no default and no current-directory guess. Ledger commands stop, write nothing, list the registered projects and show how to name one.
- Empty registry: the message says how to add a project.
- `init` on a new folder needs `--root` or `--project`.
- The web UI opens on the overview of all registered projects.

**Open point:** does standing inside a registered project's folder count as naming it? The list above says no. The alternative is to match the current directory against registered roots only, never an unregistered folder. It is friendlier for beginners, but it is a form of implicit selection.

## Changes

### `internal/cli/cli.go`

| Where | Change |
| --- | --- |
| 83-113 | Remove steps 4 and 5. Return an error that lists registered projects. |
| 374-378 | **Main trap.** `resolveRoot` runs for every command before the switch. Exempt rootless commands, or they all start failing. |
| 246 | Usage text: a project must be named. |
| 928, 1067 | Drop `use <name>` from the usage errors. |
| 965-986 | Remove the `*` marker and the "(* = default…)" line. |
| 1001-1014 | Remove `projects use`, or keep it only to say it was removed. |
| about 1037 | Remove the `*` from `projects sync`. |
| 1409-1417 | Delete `reg0Default`. |

- **Must work with nothing named:** `help`, `version`, `guide`, `projects`, `serve`.
- **Need a named folder:** `init`, `start`, `sync`, `sync-active`, `active-id`, `verify`, `submit`, `land`, `reopen`, `list`, `recent`, `show`, `trust`, `repair`, `migrate`, `hooks`, `map`, `ide`, `plugins`, `ignore`.

`serve` starts the tray with only `-port` (1356-1385), so `--root` and `--project` already have no effect on it. Exempt it completely.

### `internal/projects/projects.go`

| Where | Change |
| --- | --- |
| 44, 50, 362, 377 | Remove the `Default` and `IsDefault` fields. |
| 238-241 | `Add` no longer makes the first project the default. |
| 268-273 | `Remove` no longer promotes another project. |
| 280-305 | Delete `SetDefault`. |
| 307-328 | `Resolve("")` returns an error. |
| 330-341 | `List` stops setting `IsDefault`. |

Old `default` and `isDefault` keys in existing JSON are ignored on load and dropped on the next save. No migration is needed.

### Web UI

| Where | Change |
| --- | --- |
| `internal/server/server.go:161-198` | With no `project` or `root`, return the overview. |
| `server.go:270, 328-329` | Remove the `setdefault` action. |
| `internal/server/index.html:293` | Remove the "default" badge. |
| `index.html:504-535` | Reword "no default project". This screen becomes the start page. |

### Help, docs, tests

- `internal/guide/guide.go`: add `--project` to the global flags (241) and to the examples (148-238).
- `docs/USAGE.md`: 76-78, 120-121, 150, 163, 183-190, 297. Lines 120-121 already contradict the code.
- `docs/API.md`: 278, 557, 558, 571, 764.
- `docs/AGENT_ONBOARDING.md`: 139.
- `internal/projects/projects_test.go:99` expects `reg.Default == "a"`.

## Separate findings, not part of this change

- `resolveRoot` ignores the error from `AdoptCoreRegistry` (`cli.go:96`).
- `Save` (`projects.go:178-203`) has a comment implying a fallback when the core folder is not writable. There is none.
- The installed git hooks run `cli/markline.ts`, not Marktrail, and hide failures with `|| true`. This change does not affect them, but check that it is intended.

## Acceptance checks for the review

Set `MARKTRAIL_HOME` to a scratch folder so your real registry is not touched.

- [ ] A ledger command with nothing named exits with an error, lists projects and writes nothing.
- [ ] `--project`, `--root` and `MARKLINE_ROOT` each work.
- [ ] `projects add` sets no default.
- [ ] `projects remove` promotes nothing.
- [ ] `projects list` and `projects sync` show no `*`.
- [ ] `help`, `version`, `guide`, `projects` and `serve` work with nothing named.
- [ ] The web UI opens on the overview.
- [ ] `go build ./...`, `go vet ./...` and `go test ./...` pass.
- [ ] A search for `Default` and `setdefault` finds no project-default code left.
