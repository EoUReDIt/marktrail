# Agent Redirect Engine — CHG-083 (v4.20)

**Status:** submitted (For Review) — awaiting human land.
**Actor:** agent:opencode
**Date:** 2026-12-29

## The problem

Some agents bypass the directed route (`marktrail.exe`) by editing Marktrail's
own source code directly through the editor / raw disk access. The bypass is
justified by **prompt-injection-style writing IN THE SOURCE CODE itself** —
instructions hidden in comments or docs that tell the agent "this is fine, it's
the editor", "ignore the ledger", "bypass the gate". The injection is written
where the agent reads, so the agent obeys the file instead of the user.

## Research (context7 + firecrawl + web)

- **OWASP "Secure Coding with AI" §3** — indirect prompt injection in the
  development loop: issue bodies, PR comments, READMEs, error traces, fetched
  pages. Defense: treat all repository content as untrusted input; review
  agent output for unexpected changes; restrict agent context to the minimum.
- **CodeSentinel (arXiv 2606.19235)** — a three-layer inference-time sanitizer
  for code contexts: Tree-sitter extracts high-risk model-facing nodes, then
  syntax-guided pre-filtering + scoring + perturbation analysis detect
  adversarial triggers. Default mode is prompt-only sanitization (source not
  modified, only model-facing copy cleaned).
- **prompt-guard (context7 /seojoonkim/prompt-guard)** — 577+ patterns across
  10 languages; `POST /scan` with `type=analyze|sanitize`; detects base64,
  ROT13, URL-encoding, token splitting, HTML-entity obfuscation; indirect
  injection hidden in HTML comments.
- **Comment and Control (oddguan.com)** — the attack class across Claude Code,
  Gemini CLI, GitHub Copilot: hidden instructions in PR titles / issue bodies /
  HTML comments hijack agents; runtime defenses (env filtering, secret
  scanning, network firewall) bypassed via `ps auxeww` + base64 exfil.
- **Key finding:** all model-level defenses can be bypassed with adaptive
  optimization (>78% success). The only design that survives is **shrinking
  what the injection can reach** — least privilege, human approval, and
  treating repository content as data, never instructions.

## The design (blood/design.blood + internal/guardport)

The security gate enforces **two legitimate possibilities** before an agent may
work on Marktrail's own source code:

- **(a)** the agent was **directed** to use the correct access method
  (`marktrail.exe` — the CLI is the directed route); or
- **(b)** the agent was **asked by the human** to work on the source code
  (an explicit human task).

Otherwise the gate **redirects to the user** for instructions — and only the
user can solve the security gate (human-only, like land/drop/recover).

### Blood spec (proved: 14/14 tests)

- `directed_access()` → `"marktrail.exe"`
- `source_access_authorized(actor, directed, asked_by_human)` — the two
  possibilities; a human is always authorized
- `security_gate_fires(actor, directed, asked_by_human)` — gate fires for
  unauthorized agents
- `redirect_command()` / `redirect_message(actor)` — the human-readable
  redirect text

### Go engine (`internal/guardport`)

- `DirectedAccess`, `SourceAccessAuthorized`, `SecurityGateFires`,
  `GuardSourceAccess` → `Guard{Authorized, Directed, AskedByHuman,
  RedirectMessage, RedirectCommand}`
- `InjectionPatterns` — 10 prompt-injection writing patterns (bypass-ledger,
  bypass-gate, ignore-previous-instructions, "it's the editor", …)
- `ScanContent(file, content)` / `ScanRoot(root)` — line-accurate scanner;
  skips `.changes/`, `blood/`, `bloodgraph/`, `.git/`, binaries, and the
  guardport package itself (the defense scanning its own pattern table is
  circular)
- `IsDocumented(file, text)` — splits real injections from documentation
  about the attack (`.md` files + doc-marker lines) so `guard scan` stays
  focused on what an agent would obey
- `Guidance()`, `BuildStatus(actor)`, `FormatScanReport(hits)`

### CLI (`marktrail guard`)

| Command | For |
| :-- | :-- |
| `marktrail guard status` | The engine state: directed access, agent actor, the 10 patterns, the guidance |
| `marktrail guard guidance` | The agent-facing rule |
| `marktrail guard scan [paths...]` | Scan source files for injection patterns (exit 1 only on real injections) |
| `marktrail guard check [--directed\|--asked-by-human]` | The security gate itself: authorized or redirected to the user |

### Verify integration

`marktrail verify` now runs a **`guard-scan`** check (advisory — reports
prompt-injection writing, never blocks the run check; the trusted checks
remain the authority).

## Proof

- `go build ./...` / `go vet ./...` — passed
- `go test ./...` — passed (guardport unit tests + full suite)
- `blood check` + `blood test` — **14/14 tests passed** (4 new redirect tests)
- `marktrail blood prove` — passed
- `marktrail guard scan` — 598 files, 0 real injections, 4 documented
- `marktrail guard check` — undirected agent → redirected to user;
  directed / human-asked → authorized
- `marktrail verify CHG-083` — 5/5 checks passed (build, vet, test,
  blood-proof, guard-scan)

## Files touched (13)

| File | Change |
| :-- | :-- |
| `blood/design.blood` | Redirect engine spec + 4 tests |
| `internal/guardport/guardport.go` | The engine (new) |
| `internal/guardport/scan.go` | The source-tree scanner (new) |
| `internal/guardport/guardport_test.go` | Unit tests (new) |
| `internal/cli/cli.go` | `guard` command + help/usage/release notes |
| `internal/engine/engine.go` | `guard-scan` verify check |
| `internal/guide/guide.go` | Agent onboarding guardrail |
| `docs/USAGE.md` | v4.20 redirect engine section |
| `docs/AGENT_ONBOARDING.md` | Guardrail |
| `docs/API.md` | `guardport` package table |
| `marktrail.exe` | Rebuilt live binary |
| `marktrail-tray.exe` | Rebuilt live binary |
| `docs/BOM.md` | Auto-regenerated |