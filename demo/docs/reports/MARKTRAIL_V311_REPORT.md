# Marktrail v3.1.1 — report

**Date:** 2026-12-21 · **Scope:** the v3.1.1 documentation feature — built-in git-mirror learning guide for students/beginners, agent onboarding context on first connect, and the docs that ship with the binary. Verified against the rebuilt binary (`marktrail.exe` 3.1.1), a scratch test ledger, and the TS reference snippet.

## 1. What shipped (v3.1.1)

### 1.1 Built-in documentation (`marktrail guide`)

Marktrail is meant for students and beginners: every operation mirrors a
git operation, so using the tool eases the user into git/GitHub while
developing solo-developer skills. v3.1.1 makes that documentation part of
the product:

- **`marktrail guide`** — prints the git-mirror learning guide: the
  one-sentence model (a change entry = a unit of work), the full
  command ↔ git mirror table (`start` ≈ `git checkout -b`, `sync` ≈
  `git add -A && git status`, `verify` ≈ run tests/CI, `submit` ≈
  `git push`/PR, `land` ≈ merge, `show` ≈ `git log -p -1`, `list` ≈
  `git log --oneline`, `repair` ≈ `git fsck`, `trust` ≈ configuring CI,
  `hooks install` ≈ `.git/hooks/`, `map` ≈ aggregate `git log --stat`),
  the workflow step by step, the status ladder, the guardrails and why
  they exist, and how to graduate to git — or stay on Marktrail, which is
  a complete beginner-friendly subset, not a stepping stone.
- **`marktrail guide agent`** — prints the onboarding context an AI agent
  receives on first connect: what Marktrail is, the working loop
  (start → edit → sync → verify → submit, stop before land), the
  guardrails to respect, housekeeping commands, `--json` scripting, and
  where the deep knowledge lives.
- **`marktrail guide --json`** — structured output
  (`{"kind": "git-mirror"|"agent", "markdown": "..."}`); an unknown topic
  is refused with the available topics listed.
- **`AGENTS_SNIPPET.md`** (written by `init`, carried in the ledger
  snapshot) now contains the full agent onboarding guide plus a
  project-specific footer — this is the context agents get when they first
  connect to a Marktrail project.
- The help banner (`marktrail help`) now points at `guide` /
  `guide agent` and states the beginner-friendly framing.

### 1.2 Documentation files

- `docs/GIT_MIRROR.md` — the learning guide (students/beginners).
- `docs/AGENT_ONBOARDING.md` — the agent onboarding context.
- `docs/USAGE.md` — updated: v3.1.1 header, `guide` row in the command
  table, a dedicated `guide` section, version line, and the
  byte-compatibility note about the snippet.
- `internal/guide/guide.go` — the two documents as raw-string constants
  compiled into the binary (no `go:embed`, keeps the dependency surface
  small), plus `AgentSnippetMarkdown(projectName)` which renders the
  onboarding guide + project footer. The `docs/` files and the constants
  are kept in sync by hand (documented in the package comment).

### 1.3 Version

`MarktrailVersion` bumped `3.1.0` → `3.1.1`; `version` prints
`marktrail 3.1.1 (Markline v1-compatible)`. The `initialized` event stamp
now reads `(v3.1.1)`.

## 2. Compatibility decisions

- **Entry format, `config.json`, `events.jsonl` schemas: unchanged.** The
  ledger remains byte-compatible with the TS Markline v1 CLI.
- **`AGENTS_SNIPPET.md` intentionally diverges** from the TS snippet: the
  TS CLI writes a 27-line snippet; Marktrail v3.1.1 writes the full agent
  guide (138 lines). This is the feature ("agents first connect → get
  this documentation context"), not a regression. The TS snippet renderer
  is preserved verbatim in `markdown.RenderAgentsSnippetMarkdown`
  (marked deprecated, unused by Marktrail) and **verified byte-identical**
  to the TS output (`diff` against
  `Markline/02_inbox/markline_extracted/.changes/AGENTS_SNIPPET.md` →
  exit 0). If byte-compatibility of the snippet is ever required again,
  the old renderer is one call away.
- Guardrails untouched: `humanOnlyLand`, human-only trust, SHA-256 command
  hashing, shell-operator prohibition, ledger lock.

## 3. Verification

- **Build:** `go build ./...` and `go vet ./...` clean; `marktrail.exe`
  rebuilt as 3.1.1; `version` prints 3.1.1.
- **guide command:** `guide` prints the mirror guide (table + workflow);
  `guide agent` prints the onboarding guide; `guide bogus` → `Error:
  unknown guide topic "bogus" (available: agent)` with exit 1 and the
  usage hint; `guide --json` / `guide agent --json` return the structured
  objects.
- **Scratch ledger** (`%TEMP%\opencode\mt311-test`): `init` writes the new
  138-line `AGENTS_SNIPPET.md` (guide + "Generated for **v3.1.1 Test**"
  footer); full lifecycle `start → sync → submit → land(agent) blocked →
  land(human) ok` works; `repair` healthy; `list`/`show` correct; entry
  frontmatter unchanged (no doc content leaks into entries).
- **Byte-compatibility:** `show CHG-002` output is byte-identical to the
  entry file (SHA-256 match after LF-normalized write); `config.json`
  schema unchanged; the preserved TS snippet renderer reproduces the TS
  reference byte-for-byte (diff exit 0).
- **Help banner:** v3.1.1 header, `guide` line, v3.1.1 + v3.1 notes.

## 4. Known gaps / next steps

- The `docs/` markdown files and the compiled constants are duplicated by
  design (binary self-containment); if they ever drift, `guide` output is
  the source of truth. A sync-check test could be added later.
- Existing ledgers keep their old `AGENTS_SNIPPET.md` until the next
  `init`/snapshot regeneration; nothing breaks (the snippet is
  informational).
- Carried from v3.1: the VS Code integration plan (serena into VS Code via
  marktrail + serena) is the next work item; Sage v0.2 human-call items
  (installer, GUI pass, git commit) unchanged.