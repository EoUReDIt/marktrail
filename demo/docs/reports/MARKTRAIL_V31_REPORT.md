# Marktrail v3.1 — report

**Date:** 2026-12-21 · **Scope:** the three v3.1 features (folder breakdown on `land`, per-failure usage hints, opt-in serena IDE integration), the bugs found while testing them against the real Sage ledger, and the fixes. Verified against the working tree, the rebuilt binary (`marktrail.exe` 3.1.0), the scratch test ledger and the live Sage ledger (CHG-002).

## 1. What shipped (v3.1)

### 1.1 Folder breakdown on `land`
`land` now records the landed change's file tree in the entry's `Review & Memory Notes` section under a `## Folder Breakdown` heading, inside a fenced code block:

```
├── sage-tauri/
│   ├── dist/
│   │   ├── index.html
│   │   └── viewer.html
│   └── src-tauri/
│       └── src/
│           └── ...
```

- `markdown.RenderFolderTree` / `writeTree` build the tree (directories first, alphabetical, then files; `├──` / `└──` / `│` connectors).
- `engine.filePathsOf` extracts the path list from the diff; the tree renders only when there is at least one file.
- `.changes/` internals are filtered out of the diff, so the tree never shows ledger files.
- **Idempotent:** `markdown.StripFolderBreakdown` removes every previously recorded breakdown before appending, so a re-land replaces the tree instead of stacking duplicate sections.

### 1.2 Failure + usage hints
Every error now prints the failure followed by the correct usage of the feature that failed, even when the failure was not a usage error (guardrail blocks, missing entries, trust refusals). Implemented as `usageFor(cmd)` + `printError(asJSON, cmd, err)` in `cli.go`; all `fail(...)` call sites route through it. Verified on every probed error path, including `--json` (the JSON error object carries a `usage` field).

Also fixed in this pass: `--check` now splits comma lists and accepts repeated flags (`parsedArgs.repeated` / `setFlag` / `all`).

### 1.3 Opt-in serena IDE integration (`ide`)
`marktrail ide` registers the serena MCP server with coding clients. **Disabled by default**; enable/disable are human-only actions recorded in `events.jsonl`. State lives in `.changes/ide.json` (a v3.1 addition; `config.json` stays TS-compatible).

| Client | Config | Container | serena args |
| :-- | :-- | :-- | :-- |
| `claude-code` | project `.mcp.json` | `mcpServers` | `--context claude-code` |
| `vscode` | workspace `.vscode/mcp.json` | `servers` | `--context=vscode --project ${workspaceFolder}` |
| `jetbrains` | user-level `mcp.json` (printed, not written) | `servers` | `--context=jb-copilot-plugin` |
| `opencode` | project `opencode.json` | `mcp` | `--context ide` |

- `setup` is refused while the feature is disabled; `enable`/`disable` refuse non-human actors.
- Writes are idempotent: an existing `serena` entry is replaced, unrelated keys are preserved.
- VS Code resolves `${workspaceFolder}` only in workspace config (microsoft/vscode#245905 / #264535), so `ide setup vscode --global` is refused with an explanation.
- VS Code's current docs (Dec 2026) mark the editor-managed `.vscode/mcp.json` (`servers`) as the deprecated Local-harness format and recommend the portable workspace-root `.mcp.json` (`mcpServers`); both are read today and the editor-managed one is what serena's own docs recommend. The `vscode` client keeps the serena-recommended shape; `claude-code` already writes the portable `mcpServers` shape.
- `disable` leaves client config files in place (removal is the user's call); the report says so.

## 2. Bugs found while testing, and fixes

### 2.1 Quoted git paths entered `files_touched` and the tree (root cause of the stale tree)
git's `--porcelain` and `--numstat` C-quote paths containing spaces / quotes / non-ASCII (e.g. `".changes/exports/obsidian/Ledger Index.md"`). `CollectWorkspaceDiff` kept the quotes, so:
- the `.changes/` prefix filter missed quoted paths (`".changes/...` starts with `"`), letting ledger files into `files_touched`;
- the folder tree rendered a path wrapped in literal `"` characters.

**Fix:** `unquoteGitPath` in `gitport.go` strips the C-style quoting (incl. `\t`, `\n`, `\"`, `\\` and `\ooo` octal escapes) before the prefix filter, for both `--numstat` and `--porcelain`. Verified in the scratch dir: `docs/my notes.md` round-trips clean (unquoted frontmatter, unquoted tree).

### 2.2 Stale folder breakdown on re-land
The first (buggy) land baked the quoted tree into `ReviewNotes`; `LandChange` appended a new tree without removing the old one, so repeated re-lands stacked sections (CHG-002 accumulated three).

**Fix:** `markdown.StripFolderBreakdown` removes every `## Folder Breakdown` section (heading through the next top-level `## ` heading or end of notes) before the new tree is appended. Re-landing CHG-002 twice after the fix left exactly one clean section; the original review-notes content is preserved.

## 3. Verification

- **Build:** `go build ./...` and `go vet ./...` clean; `marktrail.exe` rebuilt as 3.1.0; `unquoteGitPath` confirmed present in the binary.
- **Scratch test ledger** (`%TEMP%\opencode\mt31-test`): `land` produces a correct UTF-8 tree (bytes verified `251C 2500 2500`); usage hints on every failure; `ide` lifecycle (disabled default, setup-while-disabled refused, agent enable/disable refused, human enable/disable OK, all 4 clients, idempotent re-setup, `ide.json` + events recorded, `config.json` untouched); spaced path round-trips clean.
- **serena end-to-end:** `serena start-mcp-server --context=vscode --project <dir>` handshake PASS — valid JSON-RPC `initialize` result, `serverInfo: Serena 2.1.0`, protocol `2024-11-05`. (53 tools, REPL interface by default.)
- **VS Code presence:** VS Code 1.151.0 + GitHub Copilot 1.364.0 installed; both config formats researched (see §1.3).
- **Live Sage ledger:** CHG-002 reopened → synced (38 files, clean frontmatter, no quotes, no `.changes/` paths) → verified → submitted → re-landed; the entry now has exactly one clean `## Folder Breakdown` section (0 quote chars, 0 `.changes/` refs); `repair` healthy ("All checks healthy").

## 4. Known gaps / next steps

- **VS Code integration plan** (drafted, not yet implemented): the plan doc for wiring serena into VS Code via marktrail + serena is the next work item.
- `ide setup` for `vscode` still writes the serena-recommended `.vscode/mcp.json` (`servers`); if the editor-managed Local harness is removed in Feb 2027, switch to the portable `.mcp.json` (`mcpServers`) shape (documented in USAGE.md §IDE integration).
- Remaining human-call items carried from Sage v0.2: install `SAGE_0.2.0_x64-setup.exe`, live GUI pass, git commit of the Sage working tree.