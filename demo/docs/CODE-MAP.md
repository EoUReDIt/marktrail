# Marktrail Code Map — v4.20.0

A map of every structured folder in the repository. **110 Go files, ~27,400 lines, 36 internal packages.**

```
marktrail/
├── cmd/                    Entry points (2 binaries)
│   ├── marktrail/main.go       CLI — the directed access method
│   └── marktrail-tray/main.go  System-tray app (Windows GUI)
├── internal/               36 packages — the engine of the tool
│   ├── appsettings/           Settings persistence
│   ├── bloodport/             Blood CLI detection + proof plumbing (external component, never vendored)
│   ├── bomport/               Bill of Materials (Syft catalog + PATH tool probe)
│   ├── bridge/                CLI ↔ server bridge
│   ├── ciport/                Mini CI/CD pipeline (marktrail ci)
│   ├── cli/                   The CLI itself — commands, help, usage, release notes (4,035 lines)
│   ├── clistyle/              CLI styling kit
│   ├── codeport/              Code context extraction (codegraph integration)
│   ├── diaglog/               Diagnostic JSON process audit logging
│   ├── editorport/            Editor detection
│   ├── engine/                The change ledger engine — CHG lifecycle, gate model, verify checks (4,840 lines)
│   ├── feedbackport/          Feedback/bug-report intake
│   ├── filedns/               Internal file DNS — short names ↔ paths
│   ├── gitport/               Git operations (workspace-aware, no .git required)
│   ├── grammarport/           Grammar engine — bloodgraph codebase conversion (3,690 lines)
│   ├── guardport/             Agent redirect engine — prompt-injection security gate (CHG-083)
│   ├── guide/                 Agent onboarding + guardrail content generation
│   ├── homeport/              Home directory resolution
│   ├── hookport/              Lifecycle hooks (submit dispatches hooks)
│   ├── icmport/               ICM framework enforcement + naming convention (CHG-085)
│   ├── icon/                  Icon embedding
│   ├── ideport/               IDE integration (setup/detect)
│   ├── layout/                Folder layout policy (src/ + seed/ + ICM/ + agent/ + blood/)
│   ├── markdown/              Markdown parsing/serialization for ledger entries
│   ├── memoryport/            Memory provider registry — precedence resolution (CHG-086)
│   ├── nanolizeport/          Nano-coding integration (repo simplification)
│   ├── paths/                 Path helpers
│   ├── plugin/                Plugin surface
│   ├── procutil/              Process utilities
│   ├── projects/              Multi-project registry (config/projects.json)
│   ├── server/                Web UI server (WebSocket, xterm.js console, ConPTY capture)
│   ├── shortcuts/             Shortcut wrapping (headless terminal integration)
│   ├── termport/              Terminal handling (ConPTY capture, output streaming)
│   ├── tray/                  System tray implementation
│   ├── trustport/             Trusted commands registry (.changes/config.json)
│   └── types/                 Shared types (CHG entry, frontmatter, events)
├── blood/                  Executable design (Blood pseudocode — external component)
│   ├── design.blood           The spec: gates, redirect engine, ICM framework, memory providers
│   └── package.blood          Blood package manifest
├── config/                 Local configuration (review before any public upload — see checklist)
│   ├── filedns.json           File DNS short names
│   └── projects.json          Multi-project registry
├── design/                 Design assets (Elyx UI + icons)
│   ├── icon/                  Icon source (icon.elyx, tokens.elyx, PNGs)
│   └── ui/                    UI source (screen.elyx, tokens.elyx, preview.png)
├── docs/                   User-facing documentation
│   ├── USAGE.md               Usage guide (v4.20)
│   ├── API.md                 API reference (all packages)
│   ├── AGENT_ONBOARDING.md    Agent onboarding guide
│   ├── BOM.md                 Bill of Materials (auto-generated)
│   ├── GATE-REVISION-CHG-081.md    Gate revision write-up (proof)
│   ├── AGENT-REDIRECT-ENGINE-CHG-083.md  Redirect engine write-up (proof)
│   └── ...                    Reports, CI docs, evaluation notes
├── ICM/                    ICM framework folder (agent context artifacts)
│   └── README.md              ICM entry point
├── scripts/                Automation scripts
│   └── cli-sweep.ps1          CLI sweep test driver
├── src/                    Source workspace (advisory layout)
├── seed/                   Seed workspace (advisory layout)
├── .changes/               The change ledger
│   ├── entries/               87 CHG entries (CHG-001 … CHG-087)
│   ├── config.json            Trusted commands + settings
│   └── events.jsonl           Event log
├── go.mod / go.sum       Go module (go 1.25)
├── marktrail.exe          CLI binary (v4.20.0)
└── marktrail-tray.exe     Tray binary (v4.20.0)
```

## Internal package table

| Package | Files | Lines | Role |
| :-- | --: | --: | :-- |
| engine | 16 | 4,840 | The change ledger engine: CHG lifecycle, **gate model** (hard/soft gates), verify checks (build/vet/test/blood-proof/guard-scan) |
| cli | 4 | 4,035 | The CLI: every command, help/usage, release notes |
| grammarport | 6 | 3,690 | Grammar engine: `bloodgraph` converts a codebase written in another language entirely into Blood |
| server | 9 | 2,313 | Web UI server: WebSocket streaming, xterm.js console, ConPTY capture |
| gitport | 5 | 1,231 | Git operations without requiring a `.git` (workspace tracking) |
| ciport | 6 | 882 | Mini CI/CD pipeline (`marktrail ci`) |
| projects | 2 | 846 | Multi-project registry |
| markdown | 2 | 751 | Markdown parsing/serialization for ledger entries |
| bomport | 2 | 652 | Bill of Materials: Syft catalog + external tool probe |
| codeport | 3 | 594 | Code context extraction |
| filedns | 2 | 543 | Internal file DNS: short names ↔ paths |
| termport | 5 | 564 | Terminal handling: ConPTY capture, output streaming |
| layout | 2 | 483 | Folder layout policy (src/ + seed/ + ICM/ + agent/ + blood/) |
| bloodport | 2 | 469 | Blood CLI detection + proof plumbing (external component) |
| guardport | 3 | 439 | **Agent redirect engine**: prompt-injection security gate (CHG-083) |
| guide | 1 | 410 | Agent onboarding + guardrail content generation |
| feedbackport | 2 | 409 | Feedback/bug-report intake |
| types | 2 | 392 | Shared types (CHG entry, frontmatter, events) |
| plugin | 2 | 317 | Plugin surface |
| icmport | 3 | 298 | **ICM framework enforcement** + naming convention (CHG-085) |
| clistyle | 2 | 283 | CLI styling kit |
| diaglog | 3 | 281 | Diagnostic JSON process audit logging |
| tray | 1 | 265 | System tray implementation |
| hookport | 2 | 265 | Lifecycle hooks (submit dispatches hooks) |
| shortcuts | 2 | 260 | Shortcut wrapping (headless terminal integration) |
| trustport | 2 | 232 | Trusted commands registry |
| bridge | 2 | 212 | CLI ↔ server bridge |
| memoryport | 2 | 195 | **Memory provider registry**: precedence resolution (CHG-086) |
| appsettings | 2 | 191 | Settings persistence |
| nanolizeport | 2 | 188 | Nano-coding integration |
| homeport | 1 | 154 | Home directory resolution |
| editorport | 1 | 154 | Editor detection |
| ideport | 2 | 151 | IDE integration |
| procutil | 2 | 148 | Process utilities |
| paths | 1 | 112 | Path helpers |
| icon | 2 | 85 | Icon embedding |

## Module dependencies

Go 1.25, 5 direct dependencies — deliberately small:

| Module | Version | Used for |
| :-- | :-- | :-- |
| github.com/charmbracelet/x/conpty | v0.2.0 | Windows ConPTY terminal capture |
| github.com/fsnotify/fsnotify | v1.10.1 | File-watch triggers (CI, layout) |
| github.com/getlantern/systray | v1.2.2 | System tray icon |
| github.com/gorilla/websocket | v1.5.3 | Web UI output streaming |
| golang.org/x/sys | v0.38.0 | Windows system calls |

Full catalog (including transitive): [`docs/BOM.md`](BOM.md).

## The Blood spec

`blood/design.blood` is the executable design — the source of truth for the gate model, redirect engine, ICM framework enforcement, and memory provider registry. Proved with `blood check` + `blood test` (**19/19 tests**). Blood itself is an external component (detected on PATH, never vendored) — see [`proof/design.blood`](../proof/design.blood) in this demo package.