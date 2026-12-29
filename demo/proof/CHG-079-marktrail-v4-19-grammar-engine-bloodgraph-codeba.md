---
id: CHG-079
slug: marktrail-v4-19-grammar-engine-bloodgraph-codeba
title: "Marktrail v4.19: grammar engine — bloodgraph (codebase->Blood) + blood export (Blood->target language)"
status: submitted
actor: "agent:opencode"
branch: workspace
worktree: null
base_sha: workspace
head_sha: snap-138e2ad6
created_at: "2026-12-28T19:40:53.898Z"
updated_at: "2026-12-28T20:44:28.199Z"
landed_at: null
files_touched:
  - path: docs/AGENT_ONBOARDING.md
    status: modified
    insertions: 3
    deletions: 0
    sha256: c5cb4115f052
  - path: docs/API.md
    status: modified
    insertions: 67
    deletions: 0
    sha256: 0cd885befafb
  - path: docs/GRAMMAR-ENGINE-ISSUES.md
    status: added
    insertions: 104
    deletions: 0
    sha256: a0838ba9eac6
  - path: docs/USAGE.md
    status: modified
    insertions: 36
    deletions: 0
    sha256: cbe9346b3fe6
  - path: internal/bloodport/bloodport.go
    status: modified
    insertions: 20
    deletions: 0
    sha256: ea165eea7ec7
  - path: internal/bloodport/bloodport_test.go
    status: modified
    insertions: 4
    deletions: 0
    sha256: fc3929cdc84b
  - path: internal/ciport/ciport.go
    status: modified
    insertions: 1
    deletions: 0
    sha256: 76b2080d4d16
  - path: internal/cli/cli.go
    status: modified
    insertions: 102
    deletions: 0
    sha256: 7e1d793cd103
  - path: internal/grammarport/blexport.go
    status: added
    insertions: 1153
    deletions: 0
    sha256: 6dd55967f0c7
  - path: internal/grammarport/bloodgraph.go
    status: added
    insertions: 1403
    deletions: 0
    sha256: 7767bd9f68a7
  - path: internal/grammarport/grammarport.go
    status: added
    insertions: 332
    deletions: 0
    sha256: 02c7da37dc2f
  - path: internal/grammarport/grammarport_test.go
    status: added
    insertions: 614
    deletions: 0
    sha256: fd6880b63db9
  - path: internal/guide/guide.go
    status: modified
    insertions: 1
    deletions: 0
    sha256: 05ff935044e9
  - path: internal/layout/layout.go
    status: modified
    insertions: 3
    deletions: 0
    sha256: 5a25ee156c66
  - path: marktrail-tray.exe
    status: modified
    insertions: 644
    deletions: 0
    sha256: 4569a22cea55
  - path: marktrail.exe
    status: modified
    insertions: 1704
    deletions: 0
    sha256: b8c03b849ae9
checks:
  - id: build
    name: Go build (all packages)
    command: go build ./...
    commandHash: 854004a0c269ca4993dad170dc3f7d6e996493547b7c6b5c5c83cf20d113b42a
    status: passed
    exitCode: 0
    durationMs: 2206
    output: Passed with exit code 0.
    ranAt: "2026-12-28T20:38:57.819Z"
  - id: vet
    name: Go vet (all packages)
    command: go vet ./...
    commandHash: 3d4b424f6fcd11f530525ddea9a46aeaffec7c883b6c04b6baf7df36bf47800b
    status: passed
    exitCode: 0
    durationMs: 1518
    output: Passed with exit code 0.
    ranAt: "2026-12-28T20:39:00.060Z"
  - id: test
    name: Go test suite (all packages)
    command: go test ./...
    commandHash: 1bb497e3e13a1105cf24e3359fa3ef75de08b66ff8a2839cd7f9ea97824d9eb3
    status: passed
    exitCode: 0
    durationMs: 74307
    output: "?   \tmarktrail/cmd/marktrail\t[no test files]\n?   \tmarktrail/cmd/marktrail-tray\t[no test files]\nok  \tmarktrail/internal/appsettings\t(cached)\nok  \tmarktrail/internal/bloodport\t0.777s\nok  \tmarktrail/internal/bomport\t2.720s\nok  \tmarktrail/internal/bridge\t0.614s\nok  \tmarktrail/internal/ciport\t8.513s\nok  \tmarktrail/internal/cli\t45.086s\nok  \tmarktrail/internal/clistyle\t(cached)\nok  \tmarktrail/internal/codeport\t3.147s\nok  \tmarktrail/internal/diaglog\t(cached)\n?   \tmarktrail/internal/editorport\t[no test files]\nok  \tmarktrail/internal/engine\t19.468s\nok  \tmarktrail/internal/feedbackport\t1.547s\nok  \tmarktrail/internal/filedns\t(cached)\nok  \tmarktrail/internal/gitport\t1.361s\nok  \tmarktrail/internal/grammarport\t(cached)\n?   \tmarktrail/internal/guide\t[no test files]\n?   \tmarktrail/internal/homeport\t[no test files]\n?   \tmarktrail/internal/hookport\t[no test files]\n?   \tmarktrail/internal/icon\t[no test files]\nok  \tmarktrail/internal/ideport\t(cached)\nok  \tmarktrail/internal/layout\t(cached)\nok  \tmarktrail/internal/markdown\t(cached)\nok  \tmarktrail/internal/nanolizeport\t2.481s\n?   \tmarktrail/internal/paths\t[no test files]\n?   \tmarktrail/internal/plugin\t[no test files]\nok  \tmarktrail/internal/procutil\t(cached)\nok  \tmarktrail/internal/projects\t(cached)\nok  \tmarktrail/internal/server\t15.690s\nok  \tmarktrail/internal/shortcuts\t(cached)\nok  \tmarktrail/internal/termport\t8.013s\n?   \tmarktrail/internal/tray\t[no test files]\nok  \tmarktrail/internal/trustport\t0.809s\nok  \tmarktrail/internal/types\t(cached)\n"
    ranAt: "2026-12-28T20:39:01.612Z"
  - id: blood-proof
    name: Blood pseudocode proof (blood check + blood test)
    command: blood check + blood test
    commandHash: ""
    status: passed
    exitCode: null
    durationMs: 0
    output: Blood proof passed (2 .blood file(s); blood check + blood test)
    ranAt: "2026-12-28T20:41:18.499Z"
memory_refs: []
tags: []
---

# CHG-079: Marktrail v4.19: grammar engine — bloodgraph (codebase->Blood) + blood export (Blood->target language)

## Intent & Scope

Implement the pending language grammar converter stage as the grammar engine: bloodgraph reads a codebase/files written in another language and converts them entirely into Blood; blood export transcribes Blood files or apps into the target language. All languages are the same in that they use syntax and structure to give meaning.

## Diff Summary

Files changed: **16** (`+6191` / `-0`)

| File | Change | + | - |
| :--- | :--- | ---: | ---: |
| `docs/AGENT_ONBOARDING.md` | modified | +3 | -0 |
| `docs/API.md` | modified | +67 | -0 |
| `docs/GRAMMAR-ENGINE-ISSUES.md` | added | +104 | -0 |
| `docs/USAGE.md` | modified | +36 | -0 |
| `internal/bloodport/bloodport.go` | modified | +20 | -0 |
| `internal/bloodport/bloodport_test.go` | modified | +4 | -0 |
| `internal/ciport/ciport.go` | modified | +1 | -0 |
| `internal/cli/cli.go` | modified | +102 | -0 |
| `internal/grammarport/blexport.go` | added | +1153 | -0 |
| `internal/grammarport/bloodgraph.go` | added | +1403 | -0 |
| `internal/grammarport/grammarport.go` | added | +332 | -0 |
| `internal/grammarport/grammarport_test.go` | added | +614 | -0 |
| `internal/guide/guide.go` | modified | +1 | -0 |
| `internal/layout/layout.go` | modified | +3 | -0 |
| `marktrail-tray.exe` | modified | +644 | -0 |
| `marktrail.exe` | modified | +1704 | -0 |

## Verification Proofs

- **[PASS] Go build (all packages)** (`go build ./...`) — 2206ms at 2026-12-28T20:38:57.819Z
  ```text
  Passed with exit code 0.
  ```
- **[PASS] Go vet (all packages)** (`go vet ./...`) — 1518ms at 2026-12-28T20:39:00.060Z
  ```text
  Passed with exit code 0.
  ```
- **[PASS] Go test suite (all packages)** (`go test ./...`) — 74307ms at 2026-12-28T20:39:01.612Z
  ```text
  ?   	marktrail/cmd/marktrail	[no test files]
  ?   	marktrail/cmd/marktrail-tray	[no test files]
  ok  	marktrail/internal/appsettings	(cached)
  ok  	marktrail/internal/bloodport	0.777s
  ok  	marktrail/internal/bomport	2.720s
  ok  	marktrail/internal/bridge	0.614s
  ok  	marktrail/internal/ciport	8.513s
  ok  	marktrail/internal/cli	45.086s
  ok  	marktrail/internal/clistyle	(cached)
  ok  	marktrail/internal/codeport	3.147s
  ```
- **[PASS] Blood pseudocode proof (blood check + blood test)** (`blood check + blood test`) — 0ms at 2026-12-28T20:41:18.499Z
  ```text
  Blood proof passed (2 .blood file(s); blood check + blood test)
  ```

## Review & Memory Notes

No .git repository detected; tracking against workspace filesystem.
