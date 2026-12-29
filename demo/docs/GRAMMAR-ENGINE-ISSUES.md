# Marktrail v4.19 — Grammar Engine: Issue Report

Date: 2026-12-28 · Actor: agent:opencode · CHG-079

## Context

The grammar engine implements the previously-PENDING "language grammar
converter" stage of the Blood pipeline (CHG-065/066). It is language
agnostic: all languages are the same — they use syntax and structure to give
meaning — so one grammar model serves every direction of conversion.

- **bloodgraph** — reads a codebase/files written in another language and
  converts them entirely into Blood (`internal/grammarport/bloodgraph.go`).
- **blood export** — transcribes Blood files/apps into the targeted language
  (`internal/grammarport/blexport.go`).

Context sources used (via MCPProxy): context7 (tree-sitter parsing/traversal
docs) and Firecrawl MCP Search (language-agnostic transpiler design patterns:
CrossTL arxiv 2508.21256, "Designing Language-Agnostic Code Transformation
Engines", ccxt/ast-transpiler). Both hub servers were reachable and returned
usable results — no MCPProxy issues.

## Issues found and fixed during implementation

1. **Go struct tags leaked into Blood types.** `type StatusInfo struct {
   Installed bool `json:"installed"` }` produced `Installed:
   bool____json__installed__`. Fixed: `stripGoTag()` removes the tag before
   type mapping.

2. **Go interface methods were dropped.** Go interface method declarations
   (`Area() float64`) have no body and did not match the field regex. Fixed:
   dedicated `goIfaceMethodRe` scanner inside the interface block.

3. **Rust trait methods were dropped.** Rust trait method signatures end with
   `;` (no body) and did not match the body-bearing `fn` regex. Fixed:
   `rsTraitFnRe` for semicolon-terminated signatures.

4. **C#/Java/C Allman-style braces broke the scanner.** The brace-family
   converter treated the namespace's `{` as a declaration block, hiding every
   declaration inside it. Fixed: namespace/package lines are tracked
   separately (`nsDepth`/`pendingNsBrace`) and never counted as declaration
   blocks; bare `{`/`}` lines adjust depth; declarations are matched at depth
   0 regardless of brace style.

5. **bloodgraph output broke the blood proof.** `blood check`/`blood test`
   scan `blood/` recursively, so the draft conversion under `blood/graph/`
   was picked up and failed with syntax errors. Fixed: the graph output now
   lives at `<root>/bloodgraph/` (outside `blood/`), and `bloodport.Files()`
   also excludes a `graph/` subfolder as a belt-and-braces measure. blood/
   stays pure design pseudocode.

6. **Export identifier casing.** Go/C# exported *type* identifiers must be
   capitalized, but function/parameter names must keep Blood's lowerCamelCase
   (Go/TS/Rust convention). Fixed: `goField` (types, exported) vs `goFunc`
   (functions, not). Python/Rust test names use snake_case
   (`test_add_works`), Go/C#/Java use PascalCase (`TestAddWorks`).

7. **Python `def add(...)` exported as `def Add(...)`.** Fixed: `pyFunc()`
   lower-cases the first letter.

8. **TS trait methods kept the Blood receiver** (`area(&self): f64`). Fixed:
   `tsMethodLine` strips `self`/`&self`/`mut self` receivers and maps param
   types.

9. **PowerShell ate backticks in doc replacements** (AGENTS_SNIPPET.md).
   Fixed by writing the replacement via a script file with explicit
   `[char]0x60`.

## Pre-existing issue (not caused by this change)

- **`internal/server` TestRegistryCloseAll is flaky on Windows.** It creates
  three `cmd.exe` ConPTY sessions in `t.TempDir()`; after `closeAll()` the
  process handle keeps the temp dir locked briefly, so Go's TempDir cleanup
  fails with "The process cannot access the file because it is being used by
  another process." Reproduced 3x before and after the change — identical
  failure. Suggested fix (for a future CHG): in the test, wait for the
  sessions' processes to exit *and* release their handles before the temp dir
  is removed, or use a dedicated scratch dir that the test removes itself
  with retries.

## Verification

- `go build ./...` — pass
- `go vet ./...` — pass
- `go test ./...` — all packages pass except the pre-existing flaky
  TestRegistryCloseAll (above)
- `marktrail blood prove` — **passed** (blood check + blood test, 6/6 tests)
  with the grammar engine in place
- `marktrail blood pipeline` — grammar-engine stage now reports
  **implemented**; release-build stays **blocked** (CHG-070 toolchain)
- Round-trip smoke: `bloodgraph --lang go internal/bloodport` → 2 .blood
  files under `bloodgraph/`; `export --target python` and
  `export --target typescript` → valid output
- CHG-079: start → sync → verify (blood-proof passed) → **submitted**

## Notes for the next stage

- The bloodgraph conversion is a **first-pass draft**: Go function bodies are
  preserved verbatim (not re-typed into Blood), so the output is not yet
  valid Blood for non-trivial bodies. This is expected for a line-oriented
  converter; a full port (CHG-066) will need a real Blood parser or a
  hand-written conversion for the bodies.
- The release-build stage remains blocked on the native toolchain (CHG-070:
  Clang 16+ / lld-link on Windows).