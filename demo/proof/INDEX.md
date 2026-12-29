# Proof Index — Marktrail Demo

The change ledger is the proof. Every unit of work is a `CHG-###` entry with a
YAML frontmatter block, a diff summary, verification proofs, and review notes.
This index points at the entries shipped in this demo package.

## How to read a CHG entry

```yaml
---
id: CHG-083
slug: agent-redirect-engine-security-gate-for-prompt-i
title: "Agent redirect engine: security gate for prompt-injection bypass of the directed route"
status: submitted          # For Review — awaiting human land
actor: "agent:opencode"
branch: workspace
base_sha: workspace
head_sha: snap-5358c522
created_at: "2026-12-29T..."
updated_at: "2026-12-29T..."
files_touched: [...]       # file-level diff, +/− lines
checks: [...]              # verification proofs (build/vet/test/blood-proof/guard-scan)
---
## Intent & Scope          — why this change is needed
## Diff Summary            — what changed
## Verification Proofs     — the trusted commands that ran + their results
## Review & Memory Notes
```

## Shipped proof entries

| File | CHG | Status | What it proves |
| :-- | :-- | :-- | :-- |
| `CHG-079-*.md` | CHG-079 | submitted | Grammar engine — `bloodgraph` converts a codebase written in another language entirely into Blood |
| `CHG-080-*.md` | CHG-080 | submitted | Grammar engine context layer — hub providers (context7/firecrawl/anysearch) with best-guess fallback |
| `CHG-081-*.md` | CHG-081 | submitted | Gate revision — hard gate between For Review and Approved; agent soft gates until approved/landed |
| `CHG-083-*.md` | CHG-083 | submitted | Agent redirect engine — prompt-injection security gate for the directed route |
| `CHG-085-*.md` | CHG-085 | submitted | ICM framework enforcement under agent mode + ICM file naming convention |
| `CHG-086-*.md` | CHG-086 | submitted | Memory provider registry (aletheia main, obsidian fallback, notion cloud, icm replaces agentmemory) |

## Write-ups

| File | What it is |
| :-- | :-- |
| `GATE-REVISION-CHG-081.md` | Full write-up of the gate revision: the hard gate move, soft-gate directives, files touched, proof |
| `AGENT-REDIRECT-ENGINE-CHG-083.md` | Full write-up of the redirect engine: the attack, the research (OWASP/CodeSentinel/prompt-guard), the design, the proof |

## The executable design

| File | What it is |
| :-- | :-- |
| `design.blood` | The Blood spec: gates, redirect engine, ICM framework, memory providers — **19/19 tests passing** |
| `package.blood` | The Blood package manifest |

## The full ledger

The complete ledger lives at `.changes/entries/` in the source repo —
**87 entries (CHG-001 … CHG-087)**, spanning v3.2 through v4.20.0. The
ledger is the project's history: every feature, fix, and evaluation is a
recorded, reviewable unit of work.