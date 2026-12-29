# Learning git through Marktrail

Marktrail is a **change ledger** ΓÇö a beginner-friendly way to track what
changed in your project, why it changed, and whether it was verified. Every
Marktrail command mirrors a git operation you will meet later, so using
Marktrail is practice for the professional workflow. You can stay on
Marktrail forever (it is a complete, simplified tool) or graduate to git and
GitHub with the same mental model already in place.

## The one-sentence model

> A **change entry** (`CHG-###`) is a unit of work. You open it before you
> edit, record what you touched, prove it works, submit it for review, and
> land it when a human approves. The entry is the permanent record of the
> unit of work.

## Command Γåö git mirror table

| Marktrail | Git equivalent | What it does |
| :-- | :-- | :-- |
| `init` | `git init` | Creates the ledger (`.changes/`). Optional `--git` also runs `git init`. |
| `start --title ...` | `git checkout -b chg/CHG-002-fix` | Opens a unit of work: a new entry + (optionally, `--worktree`) an isolated branch/worktree. |
| edit files | edit files | Same as always ΓÇö Marktrail never blocks you from editing. |
| `sync CHG-002` | `git add -A && git status` | Re-reads the working tree and records which files changed, +/ΓêÆ lines, and a per-file hash. |
| `verify CHG-002` | running tests / CI locally | Executes human-trusted commands (lint, tests, build) and stores pass/fail proofs in the entry. |
| `submit CHG-002` | `git push` / open a PR | Marks the work "ready for review" and dispatches lifecycle hooks. |
| `land CHG-002 --actor human` | `git merge` / squash-merge | Finalizes the change (human-only by default) and records the folder breakdown. |
| `reopen CHG-002` | revert + redo | Moves a landed/submitted entry back to active work. |
| `show CHG-002` | `git log -p -1` | Prints the full entry: intent, diff summary, proofs, notes. |
| `list` | `git log --oneline` | Lists entries with status, actor and file count. |
| `repair [--fix]` | `git fsck` | Detects (and safely fixes) broken ledger linkages. |
| `trust <check>` | configuring CI | Lets a human approve which commands marktrail may run unattended. |
| `hooks install` | `.git/hooks/` scripts | Installs post-commit / prepare-commit-msg hooks that keep the ledger in sync with real commits. |
| `map` | `git log --stat --name-only` (aggregate) | Regenerates `.changes/MAP.md`: which file last changed in which entry. |
| `ignore status / test / add` | `.gitignore` management | Shows which ignore files exist, which paths they exclude (via `git check-ignore`), and appends patterns to `.gitignore`. |
| `recent [N] [--actor X]` | `git log --author=...` | The newest ledger events with their actor ΓÇö see what the human and the agents did last. |
| `projects add --scaffold` | folder convention | Creates the recommended layout: `src/` (all project files) + `seed/` (inspiration) + `ICM/` (agent-context workspace, the Interpretable Context Methodology) + `agent/` (agent working notes) + `blood/` (Blood pseudocode, proved via `blood check` + `blood test` in the run check); the top level stays for version managers and helpers. |

## The workflow, step by step

1. **`start`** ΓÇö describe *why* (`--intent`), not just what. This is your
   future commit message and PR description.
2. **Edit** your files. Do not hand-edit anything inside `.changes/`.
3. **`sync`** ΓÇö snapshot the diff into the entry. Run it whenever you want
   the record current; it is cheap and safe to re-run.
4. **`verify`** ΓÇö prove the change works. Only commands the human trusted
   (`marktrail trust <check-id>`) run; their SHA-256 hashes are recorded, so
   a command edited after trust is rejected.
5. **`submit`** ΓÇö hand it to the reviewer (the human). Hooks can export the
   entry to Obsidian/Aletheia at this point.
6. **`land`** ΓÇö the human approves. The entry gets a folder breakdown of
   everything the change touched, and the work is closed.

If something goes wrong: `repair` fixes ledger damage, `reopen` reopens
finished work, and `show` tells you exactly what the ledger believes.

## Statuses

`active` ΓåÆ `verified` ΓåÆ `submitted` ΓåÆ `landed`

In plain words (the web UI and help use these): **In Progress** ΓåÆ
**Checked** ΓåÆ **For Review** ΓåÆ **Approved**. The on-disk values stay
Markline-compatible so the TS CLI reads the same ledger.

Each status answers a question a reviewer will ask: did you record the
change (`sync`)? did you prove it (`verify`)? is it ready (`submit`)? did a
human approve it (`land`)?

## Guardrails (and why they exist)

- **`humanOnlyLand`** ΓÇö only a human lands changes. Automation prepares;
  the human decides. This mirrors "a PR needs a reviewer".
- **Trust is human-only** ΓÇö commands run unattended only after a human
  approved them, and the approval is tied to the exact command text
  (SHA-256). Editing the command invalidates the trust.
- **No shell operators** in trusted commands ΓÇö `; | & ` $ < > ( )` are
  rejected, so a trusted command cannot smuggle in a second command.

## Graduating to git (or not)

Marktrail's `.changes/` layout is plain markdown + JSON ΓÇö readable by
humans, scripts and AI agents, and byte-compatible with the Markline TS
CLI. When you are ready:

- Every entry already contains the diff stats a `git log` would show.
- `hooks install` bridges the two worlds: real git commits update the
  ledger automatically.
- `migrate` imports legacy `.markline/` stubs into `.changes/`.

You can keep using Marktrail alone forever ΓÇö it is a deliberate,
beginner-friendly subset, not a stepping stone you must leave.

