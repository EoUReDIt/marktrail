# Demon Lucy Evaluation Report

**Date:** 2026-12-25
**Subject:** Evaluating [demon_lucy](https://github.com/vvindetta/demon_lucy) as an external package for Marktrail — turning plain text into actions, to offload project environment creation, folder-level isolation, test/review triggering, and a mini CI/CD.
**Constraint (hard):** No WSL, no Docker. Everything must run natively on Windows.

---

## TL;DR

- **Lucy runs natively on Windows** (Python + watchdog, no containers). Its `--workspace-init` and `dropdir` modules were tested live and work.
- **The best "way to set up lucy" is uv** — Marktrail already uses `uv tool install` for cgc/nanolize, and Lucy is a Python tool with a `requirements.txt`. Isolated venv, no global pollution, no pip needed.
- **The better language for a Marktrail-native "plain text → actions" feature is Go + fsnotify** — Marktrail is already Go, so the feature ships in the same single binary with no Python/uv runtime for beginners.
- **watchexec (Rust) is the verified native Windows alternative** for file-triggered commands (installed via Scoop, 2.9.1, tested working).
- **Lucy's `--cmd` module is dead code** (security-gated WIP, never wired into the module manager) — do not plan around it.

---

## 1. What Lucy is

demon_lucy is a modular "plain text → actions" daemon for notes/folders. Its model:

- **Flags inside note files** trigger actions when the file is watched or processed (`--cmd`, `--formatter-todo`, …).
- **Modules** do the work: `dropdir`, `formatter`, `renamer`, `linker`, `archive`, `status`, `git`, `new`, `workspace`, …
- **`dropdir`** is the mini-CI/CD primitive: drop a file into a folder → Lucy returns it to source and runs the folder's action modules on it.

It is **Linux/termux-first**: the daemon mode needs `opened` events (inotify-style) that Windows doesn't provide, but **oneshot mode works everywhere**, including Windows.

---

## 2. Setup verdict — use uv (matches Marktrail's existing model)

Lucy has **no `pyproject.toml`, is not on PyPI** — it is a git-clone + `requirements.txt` tool, exactly like Marktrail's other external tools.

Marktrail already installs its Python tools with uv (`uv tool install codegraphcontext`, `uv tool install nanolize`). The consistent, beginner-friendly setup for Lucy is:

```powershell
uv venv .venv
uv pip install --python .venv\Scripts\python.exe -r requirements.txt
```

**Verified live:** this installs all five deps (watchdog, pyfiglet, notify-py, PyYAML, markdown-it-py) into an isolated venv with no pip and no global pollution. (`uv venv` deliberately creates a venv without pip; `uv pip install --python <venv>` is the correct uv-native path.)

---

## 3. What was tested (all on native Windows, no WSL/Docker)

| Test | Result |
|---|---|
| **TEST 1 — `--workspace-init`** (project environment creation) | ✅ Works. Creates `.git`, `.lucy`, `.status`, `now.md`, `past.md`, `welcome.md`. |
| **TEST 2 — `--cmd` module** (run commands from a note) | ❌ Dead code. The module exists but is never imported by the module manager — security-gated WIP. Loading it logs `module_unknown`. |
| **TEST 3 — `dropdir`** (drop file → action) | ✅ Works on **moved** events. Files return to source before actions run; action modules then process the file. The CLI `--dropdir-action` flag is rejected in oneshot; the folder-local `init.md` (`--dropdir-init`) is the clean path. |
| **watchexec** (native Windows file→command) | ✅ Installed via Scoop 2.9.1, triggered a command on a `.md` change. No WSL/Docker. |

---

## 4. What we can offload to Lucy

| Marktrail need | Lucy capability | Verdict |
|---|---|---|
| **Project environment creation** | `--workspace-init` creates a notes workspace + git init | ✅ Proven — offload candidate |
| **Folder-level isolation (logical)** | `--sys-watch-paths`, `--sys-ignore-paths`, `dropdir` per-folder rules | ✅ Logical isolation works; future physical isolation is a separate design |
| **Trigger tests** | `--cmd` (dead code) — **not available** | ❌ Not via Lucy today. Use Marktrail's own verify, or a native watcher |
| **Trigger code review** | `--cmd` (dead code) — **not available** | ❌ Not via Lucy today |
| **Mini CI/CD** | `dropdir` (drop file → run actions) | ⚠️ Works for *note* actions (format, link, archive), not for arbitrary test/review commands |

**Honest conclusion:** Lucy is a great *notes-automation* engine and a proven *environment-creation* offload, but it is **not** a test/review/CI trigger today, because its command-execution module is intentionally disabled. The "mini CI/CD" idea maps to Lucy's `dropdir` only if the actions are Lucy modules (format/link/archive), not shell commands.

---

## 5. The better way: native in Marktrail (Go + fsnotify)

Context7 (via MCPProxy) confirms the two indexed, high-reputation options for a "watch files → run actions" engine:

- **fsnotify (Go)** — `/fsnotify/fsnotify`, cross-platform file notifications (Windows, Linux, macOS, BSD). **Marktrail is already Go**, so this ships in the same single binary: no Python, no uv, no runtime for beginners. This is the recommended path for a native "plain text → actions" feature.
- **watchexec (Rust)** — `/watchexec/watchexec`, standalone tool, native Windows via Scoop/Chocolatey. Verified installed and working. Best as an *external* file-triggered-command tool, but adds a dependency.

For a beginner-friendly Marktrail, **Go + fsnotify wins**: one binary, no extra install, and the "actions" can be Marktrail's own commands (`verify`, `review`, `sync`) instead of shell strings.

---

## 6. Recommended integration plan

1. **Short term (external package):** add demon_lucy to the BOM external-tools registry (`internal/bomport`), install via `uv venv` + `uv pip install`, and use it for `--workspace-init` (project environment creation) and `dropdir` note-automation. Keep the `--cmd`/test/review ideas out — they're not wired.
2. **Medium term (native feature):** build the "plain text → actions" engine in Marktrail with **Go + fsnotify**, exposing actions as Marktrail commands (`verify`, `review`, `sync`). This removes the Python/uv runtime entirely for beginners and gives a real mini CI/CD (file change → verify → review gate).
3. **Alternative (external tool):** if a file-triggered-command runner is wanted without writing code, **watchexec** (Scoop) is the verified native Windows choice.

---

## 7. Notes

- Context7 does **not** index demon_lucy (closest matches are an unrelated "LUCY" chatbot and OpenWrt's "LuCI"), so the repo's README/CHEATSHEET is the source of truth for Lucy's behavior.
- Lucy's daemon mode is unsupported on Windows (no `opened` events); oneshot mode is the Windows path.
- The `.lucy-sandbox/` directory in the Marktrail repo holds the cloned Lucy + test notes; it is scratch space, not shipped code.