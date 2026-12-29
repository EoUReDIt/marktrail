# Gate Revision — CHG-081 (v4.20)

**Status:** submitted (For Review) — awaiting human land.
**Actor:** agent:opencode
**Date:** 2026-12-29

## What changed

The gate model was revised in two layers, mirroring the user's direction:

### 1. Hard gate — moved down between For Review and Approved

The only **hard** gate now sits on the `submitted → landed` edge
(**For Review → Approved**). Only a human may cross it (`humanOnlyLand`,
enforced in `internal/engine/engine.go` `LandChange`). Previously the
guardrail was described at the `Checked → Submitted` step; the revision
moves the boundary down one step so review and landing share the same
edge. The refusal message now names the gate:

> guardrail blocked landing: humanOnlyLand is enabled — the hard gate sits
> between For Review and Approved. Only the human developer can land changes

The CLI `land` case adds an explicit agent-facing refusal:

> HARD GATE: the hard gate sits between For Review and Approved — only the
> human developer may land. Ask the human to run: marktrail review <ID>
> --actor human

### 2. Soft gates — agent CLI, in-progress until approved/landed

From **In Progress** (active/verified) until **Approved** (landed), every
agent step prints a directive telling the agent to **check its work on that
section before moving forward**:

| Step | Section checked |
| :-- | :-- |
| `start` / `sync` | intent & scope |
| `verify` | diff summary + verification proofs |
| `submit` | review notes (waiting for the human hard gate) |

Soft gates never block — they direct. Humans get no directive.

### Files touched (11)

| File | Change |
| :-- | :-- |
| `blood/design.blood` | Gate model spec: `gate_label`, `hard_gate_passed`, `soft_gate_directive`, `soft_gate_active`, `can_hard_transition`; 4 new tests (11 total, all pass) |
| `internal/engine/engine.go` | `HardGateFrom`/`HardGateTo`, `SoftGateDirectives`, `SoftGateActive`, `SoftGateDirective`, `HardGatePassed`; `LandChange` refusal names the hard gate; `MarktrailVersion` → 4.20.0 |
| `internal/engine/engine_test.go` | 4 new gate tests (soft-gate active, directive names section, hard-gate human-only-from-submitted, refusal names hard gate) |
| `internal/cli/cli.go` | Soft-gate directives at `start`/`sync`/`verify`/`submit`; hard-gate refusal at `land`; help/usage updated |
| `internal/guide/guide.go` | Agent onboarding + guardrails sections describe the two-layer gate model |
| `docs/USAGE.md` | v4.20 additions + guardrails section |
| `docs/AGENT_ONBOARDING.md` | Step 6 + guardrails updated |
| `docs/API.md` | New "Gate model (v4.20, CHG-081)" table; LandChange row |
| `docs/BOM.md` | Auto-regenerated for 4.20.0 |
| `marktrail.exe` | Rebuilt live binary (v4.20.0) |
| `marktrail-tray.exe` | Rebuilt live binary |

## Proof

- `go build ./...` — passed
- `go vet ./...` — passed
- `go test ./...` — passed (all packages; the only failure in the pre-change
  run was the known flaky `internal/server` TestRegistryCloseAll ConPTY
  cleanup race, unrelated to this change)
- `blood check` + `blood test` — **11/11 tests passed** (4 new gate tests)
- `marktrail blood prove` — passed (via Marktrail's proof path)
- Smoke test: agent `land` refused with hard-gate message; agent `sync`
  prints the soft-gate directive; `version` → 4.20.0

## Bottleneck resolution

The bottleneck was 27 CHGs stuck in **submitted** (For Review) awaiting
human land. The gate revision makes the boundary explicit and the CLI
guides agents through it:

1. Agents prepare (start → sync → verify → submit) with soft-gate
   self-checks at each step.
2. The entry lands in **For Review**.
3. The **hard gate** (For Review → Approved) is the only step an agent
   cannot take — the CLI tells the agent to ask the human.

The pending queue (26 entries, all `submitted`, all awaiting human review —
plus CHG-081 itself = 27 in For Review):

CHG-081, CHG-080, CHG-079, CHG-078, CHG-077, CHG-076, CHG-074, CHG-071,
CHG-069, CHG-075, CHG-073, CHG-072, CHG-070, CHG-057, CHG-062, CHG-064,
CHG-063, CHG-061, CHG-060, CHG-059, CHG-058, CHG-045, CHG-049, CHG-044,
CHG-043, CHG-042.

To land them, the human runs (per entry):

```
marktrail --root "F:\020 DEV Space\Marktrail" review CHG-081 --actor human
```

or simply `marktrail review <ID> --actor human` (runs trusted checks, then
lands — the hard gate).