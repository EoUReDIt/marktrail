# Marktrail — Bill of Materials

_Generated automatically by Marktrail 4.20.0 — do not edit by hand._

This report tracks the project's dependencies in two layers:

1. **Go module dependencies** — what the compiled binaries actually contain (cataloged by Syft).
2. **External tool libraries** — the optional command-line tools Marktrail integrates with (probed on PATH).

## 1. Go module dependencies

Compiled with **go1.27.5**. 16 unique component(s):

| Component | Version | License | PURL |
| :-- | :-- | :-- | :-- |
| `github.com/charmbracelet/x/conpty` | v0.2.0 | MIT | pkg:golang/github.com/charmbracelet/x/conpty@v0.2.0 |
| `github.com/davecgh/go-spew` | v1.1.0 | ISC | pkg:golang/github.com/davecgh/go-spew@v1.1.0 |
| `github.com/fsnotify/fsnotify` | v1.10.1 | BSD-3-Clause | pkg:golang/github.com/fsnotify/fsnotify@v1.10.1 |
| `github.com/getlantern/context` | v0.0.0-20190109183933-c447772a6520 | Apache-2.0 | pkg:golang/github.com/getlantern/context@v0.0.0-20190109183933-c447772a6520 |
| `github.com/getlantern/errors` | v0.0.0-20190325191628-abdb3e3e36f7 | Apache-2.0 | pkg:golang/github.com/getlantern/errors@v0.0.0-20190325191628-abdb3e3e36f7 |
| `github.com/getlantern/golog` | v0.0.0-20190830074920-4ef2e798c2d7 | Apache-2.0 | pkg:golang/github.com/getlantern/golog@v0.0.0-20190830074920-4ef2e798c2d7 |
| `github.com/getlantern/hex` | v0.0.0-20190417191902-c6586a6fe0b7 | BSD-3-Clause | pkg:golang/github.com/getlantern/hex@v0.0.0-20190417191902-c6586a6fe0b7 |
| `github.com/getlantern/hidden` | v0.0.0-20190325191715-f02dbb02be55 | Apache-2.0 | pkg:golang/github.com/getlantern/hidden@v0.0.0-20190325191715-f02dbb02be55 |
| `github.com/getlantern/ops` | v0.0.0-20190325191751-d70cb0d6f85f | Apache-2.0 | pkg:golang/github.com/getlantern/ops@v0.0.0-20190325191751-d70cb0d6f85f |
| `github.com/getlantern/systray` | v1.2.2 | Apache-2.0 | pkg:golang/github.com/getlantern/systray@v1.2.2 |
| `github.com/go-stack/stack` | v1.8.0 | MIT | pkg:golang/github.com/go-stack/stack@v1.8.0 |
| `github.com/gorilla/websocket` | v1.5.3 | BSD-2-Clause | pkg:golang/github.com/gorilla/websocket@v1.5.3 |
| `github.com/oxtoacart/bpool` | v0.0.0-20190530202638-03653db5a59c | Apache-2.0 | pkg:golang/github.com/oxtoacart/bpool@v0.0.0-20190530202638-03653db5a59c |
| `github.com/pmezard/go-difflib` | v1.0.0 | BSD-3-Clause | pkg:golang/github.com/pmezard/go-difflib@v1.0.0 |
| `github.com/stretchr/testify` | v1.3.0 | MIT | pkg:golang/github.com/stretchr/testify@v1.3.0 |
| `golang.org/x/sys` | v0.38.0 | BSD-3-Clause | pkg:golang/golang.org/x/sys@v0.38.0 |

## 2. External tool libraries

Optional command-line tools Marktrail can integrate with. Marktrail never installs them silently — see `marktrail deps` for the permission-gated install paths.

| Library | Installed | Version | Purpose |
| :-- | :-- | :-- | :-- |
| Blood (pseudocode language) (`blood`) | no | — | external pseudocode component paired with Marktrail (https://github.com/anomalyco/blood): agents write/test designs in blood/ with 'blood check' and 'blood test' as part of the run check; never vendored |
| CodeGraphContext (`cgc`) | yes | — | code graph reader (marktrail code ...): symbols, callers, call chains, dead-code candidates |
| nanolize (NVlabs) (`nanolize`) | yes | 1.2 | repo simplifier + nano-coding rules (marktrail nanolize): rewrite a repo leaner, verify preserved behavior |
| Syft (Anchore) (`syft`) | yes | syft 1.57.2 | Bill of Materials generator (marktrail bom): SBOM of the project's external libraries |
| fresh (terminal IDE) (`fresh`) | no | — | terminal editor/IDE for marktrail edit: open the project for humans and agents |
| demon_lucy (plain text to actions) (`lucy`) | yes | Python 3.14.6 | notes/folder automation: workspace-init (project environment), dropdir (drop a file to run actions), formatter/linker/archive modules — the offload path for Marktrail's project-environment and mini-CI ideas (see docs/LUCY-EVALUATION.md) |
| agent-message (SAMP v1, slima4) (`agent-message`) | yes | Python 3.14.6 | cross-tool agent-to-agent messaging (SAMP v1, file-based JSONL, no server/daemon): the feedback / bug-report intake path — agents send messages addressed to 'marktrail' and 'marktrail feedback pull' turns them into CHGs (see internal/feedbackport) |

## 3. Trusted-check integrity

All trusted checks match their stored command hashes — no drift detected.

