# Pre-Upload Review Checklist — Marktrail Demo → GitHub

**Before uploading the demo to GitHub for showcase, work through every item
here.** The repo currently has **no `.git` and no `.gitignore`** — nothing has
been committed or pushed yet, so everything below is a clean-slate review.

---

## 1. Secrets & credentials scan

- [ ] **`config/projects.json`** — local multi-project registry. Contains
  local paths (e.g. `F:\020 DEV Space\...`) and project names. Review whether
  these should be public; replace with a `projects.example.json` template if
  the paths are personal.
- [ ] **`config/filedns.json`** — internal file DNS short names. Review for
  any machine-specific or sensitive names.
- [ ] **`.changes/config.json`** — trusted commands registry. Contains the
  exact commands `verify` runs. Review for any absolute paths or local
  machine details.
- [ ] **`.changes/exports/`** — may contain memory summaries (Aletheia
  exports). **Review before push** — these can contain sensitive context from
  other projects.
- [ ] **`scripts/cli-sweep.ps1`** — check for hardcoded paths, tokens, or
  machine names.
- [ ] Run a secrets scan across the whole demo package (e.g. `gitleaks` or
  manual grep for `key=`, `token`, `secret`, `password`, `Bearer`,
  `sk-`, `ghp_`, `AKIA`).

## 2. Personal / machine data

- [ ] **Local paths** — grep the package for `F:\`, `C:\Users\`, absolute
  Windows paths. Replace with relative paths or placeholders where the demo
  should be portable.
- [ ] **Machine names** — check for hostnames, usernames in logs or reports.
- [ ] **`.changes/events.jsonl`** — the event log may contain local actor
  names and timestamps. Review before including.
- [ ] **`.changes/entries/*.md`** — 87 ledger entries. Each contains an
  `actor` field (e.g. `agent:opencode`) and intent text. Review for anything
  sensitive; consider shipping a curated subset for the showcase.

## 3. Binaries & backups (exclude entirely)

- [ ] **`marktrail.exe`** — 12.7 MB. Not for GitHub (blobs in git are
  permanent). Ship the source + build instructions instead, or use GitHub
  Releases for binaries.
- [ ] **`marktrail-tray.exe`** — 13.2 MB. Same as above.
- [ ] **`marktrail-tray.exe~`** — backup copy. **Never commit.** Delete or
  exclude.
- [ ] **`.lucy-sandbox/`** — sandbox tooling. Exclude.
- [ ] **`.serena/`** — Serena MCP state. Exclude.
- [ ] **`design/icon/*.png`** — binary assets; fine to commit but review
  licensing.
- [ ] **`design/ui/preview.png`** — binary; review.

## 4. .gitignore (create before first commit)

Create a `.gitignore` covering at minimum:

```gitignore
# Binaries
marktrail.exe
marktrail-tray.exe
marktrail-tray.exe~
*.exe
*.exe~

# Local state
.lucy-sandbox/
.serena/
.changes/exports/

# OS / editor
Thumbs.db
.DS_Store
*.swp
*~
```

- [ ] Decide whether `.changes/` (the ledger) ships. For a showcase it is
  valuable proof — but review every entry first (see §2).

## 5. Content review

- [ ] **`docs/USAGE.md`** (65 KB) — verify no outdated or sensitive content;
  it is the largest single doc.
- [ ] **`docs/API.md`** (72 KB) — same review.
- [ ] **Root `MARKTRAIL_*_REPORT.md` files** — historical reports; review
  for content you want public.
- [ ] **`demo/README.md`** — the showcase front page; read it end to end.
- [ ] **`demo/proof/`** — 6 CHG entries + 2 write-ups + Blood spec; verify
  each is accurate and complete.
- [ ] **License** — add a `LICENSE` file (none exists). Choose one (MIT is
  typical for this class of tool) and add it before upload.

## 6. GitHub repo hygiene

- [ ] **Repo name + description** — e.g. `marktrail` / "The change ledger
  that guards the work: auditable markdown ledger for AI agents and humans".
- [ ] **Topics/tags** — `go`, `cli`, `ledger`, `ai-agents`, `security`,
  `prompt-injection`, `blood`, `change-management`.
- [ ] **README rendering** — the demo README links to `docs/` and `proof/`
  with relative paths; verify they resolve on GitHub (they will, since the
  demo folder ships with the repo).
- [ ] **First commit** — keep it small and clean; do not commit
  `marktrail.exe~` or any backup.
- [ ] **Branch protection** — if the repo will host development, protect
  `main` and require review (mirrors the ledger's own gate model).

## 7. Post-upload verification

- [ ] Clone the repo fresh and run `go build ./...` — the demo should build
  from source alone.
- [ ] Run `go test ./internal/...` — all packages pass.
- [ ] Verify the Blood spec: `blood check` + `blood test` inside `blood/`
  (19/19).
- [ ] Run the live demo commands from `demo/README.md` and confirm the
  outputs match.

---

## Current state (2026-12-29)

| Item | Status |
| :-- | :-- |
| `.git` | **Not initialized** — clean slate |
| `.gitignore` | **Missing** — create before first commit |
| `LICENSE` | **Missing** — add before upload |
| `config/` files | Present — review for local paths |
| Binaries | Present (2 .exe + 1 backup) — exclude from git |
| Demo package | Built in `demo/` — review content per §5 |