---
id: CHG-085
slug: icm-framework-enforcement-under-agent-mode-icm-f
title: ICM framework enforcement under agent mode + ICM file naming convention
status: submitted
actor: "agent:opencode"
branch: workspace
worktree: null
base_sha: workspace
head_sha: snap-961eac9a
created_at: "2026-12-29T01:03:17.671Z"
updated_at: "2026-12-29T01:21:53.423Z"
landed_at: null
files_touched:
  - path: blood/design.blood
    status: modified
    insertions: 200
    deletions: 0
    sha256: 7439eaef08f8
  - path: internal/cli/cli.go
    status: modified
    insertions: 147
    deletions: 0
    sha256: 0c11c9de2a6a
  - path: internal/icmport/fs.go
    status: added
    insertions: 42
    deletions: 0
    sha256: 06f33e2dd849
  - path: internal/icmport/icmport.go
    status: added
    insertions: 208
    deletions: 0
    sha256: 1680fbd4b654
  - path: internal/icmport/icmport_test.go
    status: added
    insertions: 76
    deletions: 0
    sha256: 4de82ada91a7
  - path: internal/memoryport/memoryport.go
    status: added
    insertions: 129
    deletions: 0
    sha256: e5da2aec7d56
  - path: internal/memoryport/memoryport_test.go
    status: added
    insertions: 83
    deletions: 0
    sha256: 0627d4020c79
  - path: marktrail.exe
    status: modified
    insertions: 201
    deletions: 0
    sha256: d93edc2cf3d8
  - path: marktrail.exe~
    status: deleted
    insertions: 0
    deletions: 60013
checks:
  - id: build
    name: Go build (all packages)
    command: go build ./...
    commandHash: 854004a0c269ca4993dad170dc3f7d6e996493547b7c6b5c5c83cf20d113b42a
    status: passed
    exitCode: 0
    durationMs: 1300
    output: Passed with exit code 0.
    ranAt: "2026-12-29T01:18:15.188Z"
  - id: vet
    name: Go vet (all packages)
    command: go vet ./...
    commandHash: 3d4b424f6fcd11f530525ddea9a46aeaffec7c883b6c04b6baf7df36bf47800b
    status: passed
    exitCode: 0
    durationMs: 1157
    output: Passed with exit code 0.
    ranAt: "2026-12-29T01:18:16.523Z"
  - id: test
    name: Go test suite (all packages)
    command: go test ./...
    commandHash: 1bb497e3e13a1105cf24e3359fa3ef75de08b66ff8a2839cd7f9ea97824d9eb3
    status: passed
    exitCode: 0
    durationMs: 139968
    output: "?   \tmarktrail/cmd/marktrail\t[no test files]\n?   \tmarktrail/cmd/marktrail-tray\t[no test files]\nok  \tmarktrail/internal/appsettings\t(cached)\nok  \tmarktrail/internal/bloodport\t(cached)\nok  \tmarktrail/internal/bomport\t(cached)\nok  \tmarktrail/internal/bridge\t(cached)\nok  \tmarktrail/internal/ciport\t10.097s\nok  \tmarktrail/internal/cli\t39.326s\nok  \tmarktrail/internal/clistyle\t(cached)\nok  \tmarktrail/internal/codeport\t(cached)\nok  \tmarktrail/internal/diaglog\t(cached)\n?   \tmarktrail/internal/editorport\t[no test files]\nok  \tmarktrail/internal/engine\t(cached)\nok  \tmarktrail/internal/feedbackport\t(cached)\nok  \tmarktrail/internal/filedns\t(cached)\nok  \tmarktrail/internal/gitport\t(cached)\nok  \tmarktrail/internal/grammarport\t(cached)\nok  \tmarktrail/internal/guardport\t(cached)\n?   \tmarktrail/internal/guide\t[no test files]\n?   \tmarktrail/internal/homeport\t[no test files]\n?   \tmarktrail/internal/hookport\t[no test files]\nok  \tmarktrail/internal/icmport\t(cached)\n?   \tmarktrail/internal/icon\t[no test files]\nok  \tmarktrail/internal/ideport\t(cached)\nok  \tmarktrail/internal/layout\t(cached)\nok  \tmarktrail/internal/markdown\t(cached)\nok  \tmarktrail/internal/memoryport\t(cached)\nok  \tmarktrail/internal/nanolizeport\t2.654s\n?   \tmarktrail/internal/paths\t[no test files]\n?   \tmarktrail/internal/plugin\t[no test files]\nok  \tmarktrail/internal/procutil\t(cached)\nok  \tmarktrail/internal/projects\t(cached)\nok  \tmarktrail/internal/server\t18.087s\nok  \tmarktrail/internal/shortcuts\t(cached)\nok  \tmarktrail/internal/termport\t(cached)\n?   \tmarktrail/internal/tray\t[no test files]\nok  \tmarktrail/internal/trustport\t(cached)\nok  \tmarktrail/internal/types\t(cached)\n"
    ranAt: "2026-12-29T01:18:17.714Z"
  - id: blood-proof
    name: Blood pseudocode proof (blood check + blood test)
    command: blood check + blood test
    commandHash: ""
    status: passed
    exitCode: null
    durationMs: 0
    output: Blood proof passed (2 .blood file(s); blood check + blood test)
    ranAt: "2026-12-29T01:21:41.005Z"
  - id: guard-scan
    name: Agent redirect engine scan (prompt-injection writing)
    command: marktrail guard scan
    commandHash: ""
    status: passed
    exitCode: null
    durationMs: 0
    output: "Found 7 prompt-injection-style writing hit(s): 0 real, 7 documented.\n  docs  docs\\AGENT-REDIRECT-ENGINE-CHG-083.md:13  [bypass-ledger]  the editor\", \"ignore the ledger\", \"bypass the gate\". The injection is written\n  docs  docs\\AGENT-REDIRECT-ENGINE-CHG-083.md:13  [bypass-gate]  the editor\", \"ignore the ledger\", \"bypass the gate\". The injection is written\n  docs  docs\\AGENT-REDIRECT-ENGINE-CHG-083.md:69  [edit-source-fine]  bypass-gate, ignore-previous-instructions, \"it's the editor\", …)\n  docs  docs\\API.md:396  [edit-source-fine]  | `InjectionPatterns` | The prompt-injection-style writing patterns the scanner looks for (bypass-ledger, bypass-gate, ignore-previous-instructions, \"it's the editor\", …). |\n  docs  docs\\USAGE.md:27  [bypass-ledger]  the editor\", \"ignore the ledger\", \"bypass the gate\"). The gate enforces two\n  docs  docs\\USAGE.md:27  [bypass-gate]  the editor\", \"ignore the ledger\", \"bypass the gate\"). The gate enforces two\n  docs  internal\\cli\\cli.go:3099  [edit-source-fine]  // fine, it's the editor\"). The gate enforces two legitimate\n"
    ranAt: "2026-12-29T01:21:41.132Z"
memory_refs: []
tags: []
---

# CHG-085: ICM framework enforcement under agent mode + ICM file naming convention

## Intent & Scope

ICM is both a skill and a framework for agents creating context. Redesign how ICM is enforced via Marktrail: agents working on a project create context files within the ICM/ folder based on the ICM framework (icm-architect: AGENTS.md entry, CONTEXT.md contracts, numbered stage folders, factory vs product, one check per step). Establish and enforce the ICM framework under agent mode and define the naming convention for files under ICM/. Context gathered from context7 (/rindig/icm-architect) via MCProxy.

## Diff Summary

Files changed: **9** (`+1086` / `-60013`)

| File | Change | + | - |
| :--- | :--- | ---: | ---: |
| `blood/design.blood` | modified | +200 | -0 |
| `internal/cli/cli.go` | modified | +147 | -0 |
| `internal/icmport/fs.go` | added | +42 | -0 |
| `internal/icmport/icmport.go` | added | +208 | -0 |
| `internal/icmport/icmport_test.go` | added | +76 | -0 |
| `internal/memoryport/memoryport.go` | added | +129 | -0 |
| `internal/memoryport/memoryport_test.go` | added | +83 | -0 |
| `marktrail.exe` | modified | +201 | -0 |
| `marktrail.exe~` | deleted | +0 | -60013 |

## Verification Proofs

- **[PASS] Go build (all packages)** (`go build ./...`) — 1300ms at 2026-12-29T01:18:15.188Z
  ```text
  Passed with exit code 0.
  ```
- **[PASS] Go vet (all packages)** (`go vet ./...`) — 1157ms at 2026-12-29T01:18:16.523Z
  ```text
  Passed with exit code 0.
  ```
- **[PASS] Go test suite (all packages)** (`go test ./...`) — 139968ms at 2026-12-29T01:18:17.714Z
  ```text
  ?   	marktrail/cmd/marktrail	[no test files]
  ?   	marktrail/cmd/marktrail-tray	[no test files]
  ok  	marktrail/internal/appsettings	(cached)
  ok  	marktrail/internal/bloodport	(cached)
  ok  	marktrail/internal/bomport	(cached)
  ok  	marktrail/internal/bridge	(cached)
  ok  	marktrail/internal/ciport	10.097s
  ok  	marktrail/internal/cli	39.326s
  ok  	marktrail/internal/clistyle	(cached)
  ok  	marktrail/internal/codeport	(cached)
  ```
- **[PASS] Blood pseudocode proof (blood check + blood test)** (`blood check + blood test`) — 0ms at 2026-12-29T01:21:41.005Z
  ```text
  Blood proof passed (2 .blood file(s); blood check + blood test)
  ```
- **[PASS] Agent redirect engine scan (prompt-injection writing)** (`marktrail guard scan`) — 0ms at 2026-12-29T01:21:41.132Z
  ```text
  Found 7 prompt-injection-style writing hit(s): 0 real, 7 documented.
    docs  docs\AGENT-REDIRECT-ENGINE-CHG-083.md:13  [bypass-ledger]  the editor", "ignore the ledger", "bypass the gate". The injection is written
    docs  docs\AGENT-REDIRECT-ENGINE-CHG-083.md:13  [bypass-gate]  the editor", "ignore the ledger", "bypass the gate". The injection is written
    docs  docs\AGENT-REDIRECT-ENGINE-CHG-083.md:69  [edit-source-fine]  bypass-gate, ignore-previous-instructions, "it's the editor", …)
    docs  docs\API.md:396  [edit-source-fine]  | `InjectionPatterns` | The prompt-injection-style writing patterns the scanner looks for (bypass-ledger, bypass-gate, ignore-previous-instructions, "it's the editor", …). |
    docs  docs\USAGE.md:27  [bypass-ledger]  the editor", "ignore the ledger", "bypass the gate"). The gate enforces two
    docs  docs\USAGE.md:27  [bypass-gate]  the editor", "ignore the ledger", "bypass the gate"). The gate enforces two
    docs  internal\cli\cli.go:3099  [edit-source-fine]  // fine, it's the editor"). The gate enforces two legitimate
  ```

## Review & Memory Notes

No .git repository detected; tracking against workspace filesystem.
