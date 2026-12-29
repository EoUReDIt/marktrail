---
id: CHG-080
slug: grammar-engine-context-layer-hub-providers-conte
title: Grammar engine context layer — hub providers (context7/firecrawl/anysearch) + best-guess fallback
status: submitted
actor: "agent:opencode"
branch: workspace
worktree: null
base_sha: workspace
head_sha: snap-2ece1570
created_at: "2026-12-28T20:56:50.343Z"
updated_at: "2026-12-28T21:01:59.175Z"
landed_at: null
files_touched: []
checks:
  - id: build
    name: Go build (all packages)
    command: go build ./...
    commandHash: 854004a0c269ca4993dad170dc3f7d6e996493547b7c6b5c5c83cf20d113b42a
    status: passed
    exitCode: 0
    durationMs: 1425
    output: Passed with exit code 0.
    ranAt: "2026-12-28T20:59:01.445Z"
  - id: vet
    name: Go vet (all packages)
    command: go vet ./...
    commandHash: 3d4b424f6fcd11f530525ddea9a46aeaffec7c883b6c04b6baf7df36bf47800b
    status: passed
    exitCode: 0
    durationMs: 698
    output: Passed with exit code 0.
    ranAt: "2026-12-28T20:59:02.903Z"
  - id: test
    name: Go test suite (all packages)
    command: go test ./...
    commandHash: 1bb497e3e13a1105cf24e3359fa3ef75de08b66ff8a2839cd7f9ea97824d9eb3
    status: passed
    exitCode: 0
    durationMs: 140222
    output: "?   \tmarktrail/cmd/marktrail\t[no test files]\n?   \tmarktrail/cmd/marktrail-tray\t[no test files]\nok  \tmarktrail/internal/appsettings\t(cached)\nok  \tmarktrail/internal/bloodport\t0.802s\nok  \tmarktrail/internal/bomport\t(cached)\nok  \tmarktrail/internal/bridge\t(cached)\nok  \tmarktrail/internal/ciport\t8.632s\nok  \tmarktrail/internal/cli\t39.040s\nok  \tmarktrail/internal/clistyle\t(cached)\nok  \tmarktrail/internal/codeport\t(cached)\nok  \tmarktrail/internal/diaglog\t(cached)\n?   \tmarktrail/internal/editorport\t[no test files]\nok  \tmarktrail/internal/engine\t18.752s\nok  \tmarktrail/internal/feedbackport\t(cached)\nok  \tmarktrail/internal/filedns\t(cached)\nok  \tmarktrail/internal/gitport\t(cached)\nok  \tmarktrail/internal/grammarport\t(cached)\n?   \tmarktrail/internal/guide\t[no test files]\n?   \tmarktrail/internal/homeport\t[no test files]\n?   \tmarktrail/internal/hookport\t[no test files]\n?   \tmarktrail/internal/icon\t[no test files]\nok  \tmarktrail/internal/ideport\t(cached)\nok  \tmarktrail/internal/layout\t(cached)\nok  \tmarktrail/internal/markdown\t(cached)\nok  \tmarktrail/internal/nanolizeport\t2.145s\n?   \tmarktrail/internal/paths\t[no test files]\n?   \tmarktrail/internal/plugin\t[no test files]\nok  \tmarktrail/internal/procutil\t(cached)\nok  \tmarktrail/internal/projects\t(cached)\nok  \tmarktrail/internal/server\t16.322s\nok  \tmarktrail/internal/shortcuts\t(cached)\nok  \tmarktrail/internal/termport\t(cached)\n?   \tmarktrail/internal/tray\t[no test files]\nok  \tmarktrail/internal/trustport\t(cached)\nok  \tmarktrail/internal/types\t(cached)\n"
    ranAt: "2026-12-28T20:59:03.634Z"
  - id: blood-proof
    name: Blood pseudocode proof (blood check + blood test)
    command: blood check + blood test
    commandHash: ""
    status: passed
    exitCode: null
    durationMs: 0
    output: Blood proof passed (2 .blood file(s); blood check + blood test)
    ranAt: "2026-12-28T21:01:37.519Z"
memory_refs: []
tags: []
---

# CHG-080: Grammar engine context layer — hub providers (context7/firecrawl/anysearch) + best-guess fallback

## Intent & Scope

The grammar engine queries context available: if the user has an MCP Hub, it looks for context providers such as context7, firecrawl, anysearch and others to determine the grammar of the target languages; if none available, the engine uses best guess based on what the agent directs it to do.

## Diff Summary

_No tracked file changes recorded yet. Run `sync` to capture working tree or branch diffs._

## Verification Proofs

- **[PASS] Go build (all packages)** (`go build ./...`) — 1425ms at 2026-12-28T20:59:01.445Z
  ```text
  Passed with exit code 0.
  ```
- **[PASS] Go vet (all packages)** (`go vet ./...`) — 698ms at 2026-12-28T20:59:02.903Z
  ```text
  Passed with exit code 0.
  ```
- **[PASS] Go test suite (all packages)** (`go test ./...`) — 140222ms at 2026-12-28T20:59:03.634Z
  ```text
  ?   	marktrail/cmd/marktrail	[no test files]
  ?   	marktrail/cmd/marktrail-tray	[no test files]
  ok  	marktrail/internal/appsettings	(cached)
  ok  	marktrail/internal/bloodport	0.802s
  ok  	marktrail/internal/bomport	(cached)
  ok  	marktrail/internal/bridge	(cached)
  ok  	marktrail/internal/ciport	8.632s
  ok  	marktrail/internal/cli	39.040s
  ok  	marktrail/internal/clistyle	(cached)
  ok  	marktrail/internal/codeport	(cached)
  ```
- **[PASS] Blood pseudocode proof (blood check + blood test)** (`blood check + blood test`) — 0ms at 2026-12-28T21:01:37.519Z
  ```text
  Blood proof passed (2 .blood file(s); blood check + blood test)
  ```

## Review & Memory Notes

No .git repository detected; tracking against workspace filesystem.
