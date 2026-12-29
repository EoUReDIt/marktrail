---
id: CHG-081
slug: gate-revision-hard-gate-between-for-review-and-a
title: "Gate revision: hard gate between For Review and Approved; agent soft gates from in-progress until approved/landed"
status: submitted
actor: "agent:opencode"
branch: workspace
worktree: null
base_sha: workspace
head_sha: snap-79a6c4c4
created_at: "2026-12-29T00:19:25.193Z"
updated_at: "2026-12-29T00:35:45.302Z"
landed_at: null
files_touched:
  - path: blood/design.blood
    status: modified
    insertions: 121
    deletions: 0
    sha256: 1ca339d912d2
  - path: docs/AGENT_ONBOARDING.md
    status: modified
    insertions: 9
    deletions: 0
    sha256: d395b9e876e8
  - path: docs/API.md
    status: modified
    insertions: 14
    deletions: 0
    sha256: 3ed9331ffa64
  - path: docs/BOM.md
    status: modified
    insertions: 4
    deletions: 0
    sha256: 7517b48a3ae5
  - path: docs/GATE-REVISION-CHG-081.md
    status: added
    insertions: 98
    deletions: 0
    sha256: 8f463a8498f1
  - path: docs/USAGE.md
    status: modified
    insertions: 17
    deletions: 0
    sha256: dd01ed0f62cd
  - path: internal/cli/cli.go
    status: modified
    insertions: 34
    deletions: 0
    sha256: 6e6b6fd4363a
  - path: internal/engine/engine.go
    status: modified
    insertions: 67
    deletions: 0
    sha256: 7e86821cd945
  - path: internal/engine/engine_test.go
    status: modified
    insertions: 77
    deletions: 0
    sha256: 538c0646bed2
  - path: internal/guide/guide.go
    status: modified
    insertions: 20
    deletions: 0
    sha256: cc9d46cd35e7
  - path: marktrail-tray.exe
    status: modified
    insertions: 1
    deletions: 352
    sha256: 2cf1a8bc699a
  - path: marktrail.exe
    status: modified
    insertions: 143
    deletions: 0
    sha256: 1c259e969743
checks:
  - id: build
    name: Go build (all packages)
    command: go build ./...
    commandHash: 854004a0c269ca4993dad170dc3f7d6e996493547b7c6b5c5c83cf20d113b42a
    status: passed
    exitCode: 0
    durationMs: 1744
    output: Passed with exit code 0.
    ranAt: "2026-12-29T00:31:24.711Z"
  - id: vet
    name: Go vet (all packages)
    command: go vet ./...
    commandHash: 3d4b424f6fcd11f530525ddea9a46aeaffec7c883b6c04b6baf7df36bf47800b
    status: passed
    exitCode: 0
    durationMs: 1017
    output: Passed with exit code 0.
    ranAt: "2026-12-29T00:31:26.493Z"
  - id: test
    name: Go test suite (all packages)
    command: go test ./...
    commandHash: 1bb497e3e13a1105cf24e3359fa3ef75de08b66ff8a2839cd7f9ea97824d9eb3
    status: passed
    exitCode: 0
    durationMs: 141727
    output: "?   \tmarktrail/cmd/marktrail\t[no test files]\n?   \tmarktrail/cmd/marktrail-tray\t[no test files]\nok  \tmarktrail/internal/appsettings\t(cached)\nok  \tmarktrail/internal/bloodport\t1.125s\nok  \tmarktrail/internal/bomport\t2.453s\nok  \tmarktrail/internal/bridge\t0.603s\nok  \tmarktrail/internal/ciport\t9.554s\nok  \tmarktrail/internal/cli\t43.950s\nok  \tmarktrail/internal/clistyle\t(cached)\nok  \tmarktrail/internal/codeport\t3.270s\nok  \tmarktrail/internal/diaglog\t(cached)\n?   \tmarktrail/internal/editorport\t[no test files]\nok  \tmarktrail/internal/engine\t21.214s\nok  \tmarktrail/internal/feedbackport\t1.868s\nok  \tmarktrail/internal/filedns\t(cached)\nok  \tmarktrail/internal/gitport\t1.195s\nok  \tmarktrail/internal/grammarport\t(cached)\n?   \tmarktrail/internal/guide\t[no test files]\n?   \tmarktrail/internal/homeport\t[no test files]\n?   \tmarktrail/internal/hookport\t[no test files]\n?   \tmarktrail/internal/icon\t[no test files]\nok  \tmarktrail/internal/ideport\t(cached)\nok  \tmarktrail/internal/layout\t(cached)\nok  \tmarktrail/internal/markdown\t(cached)\nok  \tmarktrail/internal/nanolizeport\t3.182s\n?   \tmarktrail/internal/paths\t[no test files]\n?   \tmarktrail/internal/plugin\t[no test files]\nok  \tmarktrail/internal/procutil\t(cached)\nok  \tmarktrail/internal/projects\t(cached)\nok  \tmarktrail/internal/server\t18.623s\nok  \tmarktrail/internal/shortcuts\t(cached)\nok  \tmarktrail/internal/termport\t7.420s\n?   \tmarktrail/internal/tray\t[no test files]\nok  \tmarktrail/internal/trustport\t0.789s\nok  \tmarktrail/internal/types\t(cached)\n"
    ranAt: "2026-12-29T00:31:27.546Z"
  - id: blood-proof
    name: Blood pseudocode proof (blood check + blood test)
    command: blood check + blood test
    commandHash: ""
    status: passed
    exitCode: null
    durationMs: 0
    output: Blood proof passed (2 .blood file(s); blood check + blood test)
    ranAt: "2026-12-29T00:34:52.571Z"
memory_refs: []
tags: []
---

# CHG-081: Gate revision: hard gate between For Review and Approved; agent soft gates from in-progress until approved/landed

## Intent & Scope

Move the hard gate down between For Review (submitted) and Approved (landed); in the agent CLI add soft gates from in-progress until approved/landed, each directing the agent to check their work on that section before moving forward. Revise blood/design.blood first, prove with blood check + blood test, implement in engine/cli/guide, rebuild live binaries.

## Diff Summary

Files changed: **12** (`+605` / `-352`)

| File | Change | + | - |
| :--- | :--- | ---: | ---: |
| `blood/design.blood` | modified | +121 | -0 |
| `docs/AGENT_ONBOARDING.md` | modified | +9 | -0 |
| `docs/API.md` | modified | +14 | -0 |
| `docs/BOM.md` | modified | +4 | -0 |
| `docs/GATE-REVISION-CHG-081.md` | added | +98 | -0 |
| `docs/USAGE.md` | modified | +17 | -0 |
| `internal/cli/cli.go` | modified | +34 | -0 |
| `internal/engine/engine.go` | modified | +67 | -0 |
| `internal/engine/engine_test.go` | modified | +77 | -0 |
| `internal/guide/guide.go` | modified | +20 | -0 |
| `marktrail-tray.exe` | modified | +1 | -352 |
| `marktrail.exe` | modified | +143 | -0 |

## Verification Proofs

- **[PASS] Go build (all packages)** (`go build ./...`) — 1744ms at 2026-12-29T00:31:24.711Z
  ```text
  Passed with exit code 0.
  ```
- **[PASS] Go vet (all packages)** (`go vet ./...`) — 1017ms at 2026-12-29T00:31:26.493Z
  ```text
  Passed with exit code 0.
  ```
- **[PASS] Go test suite (all packages)** (`go test ./...`) — 141727ms at 2026-12-29T00:31:27.546Z
  ```text
  ?   	marktrail/cmd/marktrail	[no test files]
  ?   	marktrail/cmd/marktrail-tray	[no test files]
  ok  	marktrail/internal/appsettings	(cached)
  ok  	marktrail/internal/bloodport	1.125s
  ok  	marktrail/internal/bomport	2.453s
  ok  	marktrail/internal/bridge	0.603s
  ok  	marktrail/internal/ciport	9.554s
  ok  	marktrail/internal/cli	43.950s
  ok  	marktrail/internal/clistyle	(cached)
  ok  	marktrail/internal/codeport	3.270s
  ```
- **[PASS] Blood pseudocode proof (blood check + blood test)** (`blood check + blood test`) — 0ms at 2026-12-29T00:34:52.571Z
  ```text
  Blood proof passed (2 .blood file(s); blood check + blood test)
  ```

## Review & Memory Notes

No .git repository detected; tracking against workspace filesystem.
