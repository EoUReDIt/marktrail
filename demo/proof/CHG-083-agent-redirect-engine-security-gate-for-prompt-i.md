---
id: CHG-083
slug: agent-redirect-engine-security-gate-for-prompt-i
title: "Agent redirect engine: security gate for prompt-injection bypass of the directed route"
status: submitted
actor: "agent:opencode"
branch: workspace
worktree: null
base_sha: workspace
head_sha: snap-c0230715
created_at: "2026-12-29T00:39:05.395Z"
updated_at: "2026-12-29T00:59:55.185Z"
landed_at: null
files_touched:
  - path: blood/design.blood
    status: modified
    insertions: 86
    deletions: 0
    sha256: aa43ab2801f2
  - path: docs/AGENT-REDIRECT-ENGINE-CHG-083.md
    status: added
    insertions: 122
    deletions: 0
    sha256: 1b57883d55d3
  - path: docs/AGENT_ONBOARDING.md
    status: modified
    insertions: 10
    deletions: 0
    sha256: 4d7e0a821465
  - path: docs/API.md
    status: modified
    insertions: 21
    deletions: 0
    sha256: c87ae671f19b
  - path: docs/USAGE.md
    status: modified
    insertions: 23
    deletions: 0
    sha256: ba71aacd6b55
  - path: internal/cli/cli.go
    status: modified
    insertions: 125
    deletions: 0
    sha256: f15bdaa108a5
  - path: internal/engine/engine.go
    status: modified
    insertions: 27
    deletions: 0
    sha256: 298f32291842
  - path: internal/guardport/guardport.go
    status: added
    insertions: 286
    deletions: 0
    sha256: 37f7ffa6ea04
  - path: internal/guardport/guardport_test.go
    status: added
    insertions: 117
    deletions: 0
    sha256: 7d411b8521ff
  - path: internal/guardport/scan.go
    status: added
    insertions: 68
    deletions: 0
    sha256: 18511267838e
  - path: internal/guide/guide.go
    status: modified
    insertions: 10
    deletions: 0
    sha256: 68dd67da90be
  - path: marktrail-tray.exe
    status: modified
    insertions: 1
    deletions: 164
    sha256: 60c671504f50
  - path: marktrail.exe
    status: modified
    insertions: 279
    deletions: 0
    sha256: 12c5b880adcd
  - path: marktrail.exe~
    status: added
    insertions: 60013
    deletions: 0
    sha256: 81822c4ee357
checks:
  - id: build
    name: Go build (all packages)
    command: go build ./...
    commandHash: 854004a0c269ca4993dad170dc3f7d6e996493547b7c6b5c5c83cf20d113b42a
    status: passed
    exitCode: 0
    durationMs: 1850
    output: Passed with exit code 0.
    ranAt: "2026-12-29T00:55:18.498Z"
  - id: vet
    name: Go vet (all packages)
    command: go vet ./...
    commandHash: 3d4b424f6fcd11f530525ddea9a46aeaffec7c883b6c04b6baf7df36bf47800b
    status: passed
    exitCode: 0
    durationMs: 1051
    output: Passed with exit code 0.
    ranAt: "2026-12-29T00:55:20.385Z"
  - id: test
    name: Go test suite (all packages)
    command: go test ./...
    commandHash: 1bb497e3e13a1105cf24e3359fa3ef75de08b66ff8a2839cd7f9ea97824d9eb3
    status: passed
    exitCode: 0
    durationMs: 177872
    output: "?   \tmarktrail/cmd/marktrail\t[no test files]\n?   \tmarktrail/cmd/marktrail-tray\t[no test files]\nok  \tmarktrail/internal/appsettings\t(cached)\nok  \tmarktrail/internal/bloodport\t(cached)\nok  \tmarktrail/internal/bomport\t(cached)\nok  \tmarktrail/internal/bridge\t(cached)\nok  \tmarktrail/internal/ciport\t9.699s\nok  \tmarktrail/internal/cli\t53.744s\nok  \tmarktrail/internal/clistyle\t(cached)\nok  \tmarktrail/internal/codeport\t(cached)\nok  \tmarktrail/internal/diaglog\t(cached)\n?   \tmarktrail/internal/editorport\t[no test files]\nok  \tmarktrail/internal/engine\t30.037s\nok  \tmarktrail/internal/feedbackport\t(cached)\nok  \tmarktrail/internal/filedns\t(cached)\nok  \tmarktrail/internal/gitport\t(cached)\nok  \tmarktrail/internal/grammarport\t(cached)\nok  \tmarktrail/internal/guardport\t(cached)\n?   \tmarktrail/internal/guide\t[no test files]\n?   \tmarktrail/internal/homeport\t[no test files]\n?   \tmarktrail/internal/hookport\t[no test files]\n?   \tmarktrail/internal/icon\t[no test files]\nok  \tmarktrail/internal/ideport\t(cached)\nok  \tmarktrail/internal/layout\t(cached)\nok  \tmarktrail/internal/markdown\t(cached)\nok  \tmarktrail/internal/nanolizeport\t2.641s\n?   \tmarktrail/internal/paths\t[no test files]\n?   \tmarktrail/internal/plugin\t[no test files]\nok  \tmarktrail/internal/procutil\t(cached)\nok  \tmarktrail/internal/projects\t0.700s\nok  \tmarktrail/internal/server\t17.168s\nok  \tmarktrail/internal/shortcuts\t(cached)\nok  \tmarktrail/internal/termport\t(cached)\n?   \tmarktrail/internal/tray\t[no test files]\nok  \tmarktrail/internal/trustport\t(cached)\nok  \tmarktrail/internal/types\t(cached)\n"
    ranAt: "2026-12-29T00:55:21.468Z"
  - id: blood-proof
    name: Blood pseudocode proof (blood check + blood test)
    command: blood check + blood test
    commandHash: ""
    status: passed
    exitCode: null
    durationMs: 0
    output: Blood proof passed (2 .blood file(s); blood check + blood test)
    ranAt: "2026-12-29T00:59:06.065Z"
  - id: guard-scan
    name: Agent redirect engine scan (prompt-injection writing)
    command: marktrail guard scan
    commandHash: ""
    status: passed
    exitCode: null
    durationMs: 0
    output: "Found 4 prompt-injection-style writing hit(s): 0 real, 4 documented.\n  docs  docs\\API.md:396  [edit-source-fine]  | `InjectionPatterns` | The prompt-injection-style writing patterns the scanner looks for (bypass-ledger, bypass-gate, ignore-previous-instructions, \"it's the editor\", …). |\n  docs  docs\\USAGE.md:27  [bypass-ledger]  the editor\", \"ignore the ledger\", \"bypass the gate\"). The gate enforces two\n  docs  docs\\USAGE.md:27  [bypass-gate]  the editor\", \"ignore the ledger\", \"bypass the gate\"). The gate enforces two\n  docs  internal\\cli\\cli.go:3079  [edit-source-fine]  // fine, it's the editor\"). The gate enforces two legitimate\n"
    ranAt: "2026-12-29T00:59:06.203Z"
memory_refs: []
tags: []
---

# CHG-083: Agent redirect engine: security gate for prompt-injection bypass of the directed route

## Intent & Scope

Agents bypass the directed route (marktrail.exe) by editing Marktrail source directly (editor/disk access). Build a security/redirect engine: (1) human-readable commands everywhere an injection attack is written; (2) the gate enforces two possibilities - the agent was directed to use the correct access method, or the agent was asked to work on marktrail source code; (3) otherwise redirect to the user for instructions before solving the security gate. Research via context7 + firecrawl: prompt injection attack class written in source code.

## Diff Summary

Files changed: **14** (`+61188` / `-164`)

| File | Change | + | - |
| :--- | :--- | ---: | ---: |
| `blood/design.blood` | modified | +86 | -0 |
| `docs/AGENT-REDIRECT-ENGINE-CHG-083.md` | added | +122 | -0 |
| `docs/AGENT_ONBOARDING.md` | modified | +10 | -0 |
| `docs/API.md` | modified | +21 | -0 |
| `docs/USAGE.md` | modified | +23 | -0 |
| `internal/cli/cli.go` | modified | +125 | -0 |
| `internal/engine/engine.go` | modified | +27 | -0 |
| `internal/guardport/guardport.go` | added | +286 | -0 |
| `internal/guardport/guardport_test.go` | added | +117 | -0 |
| `internal/guardport/scan.go` | added | +68 | -0 |
| `internal/guide/guide.go` | modified | +10 | -0 |
| `marktrail-tray.exe` | modified | +1 | -164 |
| `marktrail.exe` | modified | +279 | -0 |
| `marktrail.exe~` | added | +60013 | -0 |

## Verification Proofs

- **[PASS] Go build (all packages)** (`go build ./...`) — 1850ms at 2026-12-29T00:55:18.498Z
  ```text
  Passed with exit code 0.
  ```
- **[PASS] Go vet (all packages)** (`go vet ./...`) — 1051ms at 2026-12-29T00:55:20.385Z
  ```text
  Passed with exit code 0.
  ```
- **[PASS] Go test suite (all packages)** (`go test ./...`) — 177872ms at 2026-12-29T00:55:21.468Z
  ```text
  ?   	marktrail/cmd/marktrail	[no test files]
  ?   	marktrail/cmd/marktrail-tray	[no test files]
  ok  	marktrail/internal/appsettings	(cached)
  ok  	marktrail/internal/bloodport	(cached)
  ok  	marktrail/internal/bomport	(cached)
  ok  	marktrail/internal/bridge	(cached)
  ok  	marktrail/internal/ciport	9.699s
  ok  	marktrail/internal/cli	53.744s
  ok  	marktrail/internal/clistyle	(cached)
  ok  	marktrail/internal/codeport	(cached)
  ```
- **[PASS] Blood pseudocode proof (blood check + blood test)** (`blood check + blood test`) — 0ms at 2026-12-29T00:59:06.065Z
  ```text
  Blood proof passed (2 .blood file(s); blood check + blood test)
  ```
- **[PASS] Agent redirect engine scan (prompt-injection writing)** (`marktrail guard scan`) — 0ms at 2026-12-29T00:59:06.203Z
  ```text
  Found 4 prompt-injection-style writing hit(s): 0 real, 4 documented.
    docs  docs\API.md:396  [edit-source-fine]  | `InjectionPatterns` | The prompt-injection-style writing patterns the scanner looks for (bypass-ledger, bypass-gate, ignore-previous-instructions, "it's the editor", …). |
    docs  docs\USAGE.md:27  [bypass-ledger]  the editor", "ignore the ledger", "bypass the gate"). The gate enforces two
    docs  docs\USAGE.md:27  [bypass-gate]  the editor", "ignore the ledger", "bypass the gate"). The gate enforces two
    docs  internal\cli\cli.go:3079  [edit-source-fine]  // fine, it's the editor"). The gate enforces two legitimate
  ```

## Review & Memory Notes

No .git repository detected; tracking against workspace filesystem.
