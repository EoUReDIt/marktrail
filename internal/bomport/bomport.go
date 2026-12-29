// Package bomport is the Marktrail v4.7 Bill of Materials (BOM) and external
// dependency layer.
//
// It wraps two installed command-line tools, nothing more:
//
//   - Syft (https://github.com/anchore/syft) generates the SBOM — the
//     machine-readable list of every external library the project actually
//     uses. "Anchore's Bill of Materials" is Syft; Marktrail never
//     reimplements cataloging.
//   - The dependency check ("marktrail deps") probes which optional external
//     libraries Marktrail can integrate with (Blood, CodeGraphContext,
//     nanolize, Syft itself, the fresh editor) and reports how each would be
//     installed. Installation is permission-gated: the agent path prints the
//     exact command for the agent's own permission structure to approve, and
//     the human path prints the steps to follow. Nothing is ever installed
//     silently.
//
// Like every other port package, bomport shells out to tools that may be
// absent; every function degrades to a clear "not installed" message instead
// of failing the command.
package bomport

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"marktrail/internal/procutil"
)

// Dependency is one external library Marktrail can integrate with.
type Dependency struct {
	// Name is the short key used on the command line ("cgc", "nanolize", ...).
	Name string `json:"name"`
	// Title is the human name ("CodeGraphContext", ...).
	Title string `json:"title"`
	// Exe is the command Marktrail probes on PATH.
	Exe string `json:"exe"`
	// Installed reports whether Exe was found on PATH.
	Installed bool `json:"installed"`
	// Version is the probed version string (empty when not installed).
	Version string `json:"version,omitempty"`
	// Purpose says what Marktrail uses the library for.
	Purpose string `json:"purpose"`
	// InstallAgent is the command an agent runs through its own permission
	// structure to install the library.
	InstallAgent string `json:"install_agent"`
	// InstallHuman are the steps a human follows to install the library.
	InstallHuman []string `json:"install_human"`
	// Optional marks libraries Marktrail works without (true for all of
	// them today; kept for future required deps).
	Optional bool `json:"optional"`
}

// TestMode reports whether the test-mode escape hatch is active
// (MARKTRAIL_TEST_NO_CGC=1). In test mode the slow external probes (Syft SBOM,
// PATH version probes) are skipped by callers that treat them as best-effort
// (the BOM report on ledger init). The CLI never sets this.
func TestMode() bool {
	return os.Getenv("MARKTRAIL_TEST_NO_CGC") == "1"
}

// knownDependencies is the registry of external libraries the BOM/deps
// feature knows about. Order is the order "marktrail deps" prints them.
func knownDependencies() []Dependency {
	return []Dependency{
		{
			Name:     "blood",
			Title:    "Blood (pseudocode language)",
			Exe:      "blood",
			Purpose:  "external pseudocode component paired with Marktrail (https://github.com/anomalyco/blood): agents write/test designs in blood/ with 'blood check' and 'blood test' as part of the run check; never vendored",
			InstallAgent: "curl -fsSL https://blood-lang.org/install.sh | sh   # macOS/Linux; Windows: pwsh -File install.ps1 -Version latest from https://raw.githubusercontent.com/anomalyco/blood/HEAD/tools/install/install.ps1 (or the idempotent release-zip script Source/setup-blood.ps1 in the AI ECO project)",
			InstallHuman: []string{
				"1. Blood is an external component from https://github.com/anomalyco/blood (Marktrail never vendors it).",
				"2. macOS/Linux: curl -fsSL https://blood-lang.org/install.sh | sh; add $HOME/.blood/bin to PATH.",
				"3. Windows (experimental): download and inspect https://raw.githubusercontent.com/anomalyco/blood/HEAD/tools/install/install.ps1, then run: pwsh -File install.ps1 -Version latest (installs to %LOCALAPPDATA%\\Programs\\Blood\\bin; open a new window).",
				"   Alternative (proven, idempotent): pwsh -File \"Source/setup-blood.ps1\" from the AI ECO project — probes installed components first, downloads the latest release zip, verifies SHA-256, installs, and updates the user PATH; re-running never re-downloads.",
				"4. Verify: blood --version, then 'blood check' and 'blood test' inside the project's blood/ folder.",
			},
			Optional: true,
		},
		{
			Name:     "cgc",
			Title:    "CodeGraphContext",
			Exe:      "cgc",
			Purpose:  "code graph reader (marktrail code ...): symbols, callers, call chains, dead-code candidates",
			InstallAgent: "uv tool install codegraphcontext",
			InstallHuman: []string{
				"1. Make sure Python 3.10+ and uv are installed (winget install astral-sh.uv).",
				"2. Run: uv tool install codegraphcontext",
				"3. Verify: cgc version",
			},
			Optional: true,
		},
		{
			Name:     "nanolize",
			Title:    "nanolize (NVlabs)",
			Exe:      "nanolize",
			Purpose:  "repo simplifier + nano-coding rules (marktrail nanolize): rewrite a repo leaner, verify preserved behavior",
			InstallAgent: "uv tool install --python 3.12 git+https://github.com/NVlabs/nanolize.git",
			InstallHuman: []string{
				"1. Make sure Python 3.11+ and Git are installed.",
				"2. Run: uv tool install --python 3.12 git+https://github.com/NVlabs/nanolize.git",
				"3. Verify: nanolize --help",
			},
			Optional: true,
		},
		{
			Name:     "syft",
			Title:    "Syft (Anchore)",
			Exe:      "syft",
			Purpose:  "Bill of Materials generator (marktrail bom): SBOM of the project's external libraries",
			InstallAgent: "winget install anchore.syft",
			InstallHuman: []string{
				"1. Run: winget install anchore.syft",
				"   (or download the release from https://github.com/anchore/syft/releases)",
				"2. Verify: syft version",
			},
			Optional: true,
		},
		{
			Name:     "fresh",
			Title:    "fresh (terminal IDE)",
			Exe:      "fresh",
			Purpose:  "terminal editor/IDE for marktrail edit: open the project for humans and agents",
			InstallAgent: "cargo install fresh  # or: see https://github.com/sinelaw/fresh",
			InstallHuman: []string{
				"1. Install Rust (winget install Rustlang.Rustup).",
				"2. Run: cargo install fresh",
				"3. Verify: fresh --version",
			},
			Optional: true,
		},
		{
			Name:    "lucy",
			Title:   "demon_lucy (plain text to actions)",
			Exe:     "python",
			Purpose: "notes/folder automation: workspace-init (project environment), dropdir (drop a file to run actions), formatter/linker/archive modules — the offload path for Marktrail's project-environment and mini-CI ideas (see docs/LUCY-EVALUATION.md)",
			InstallAgent: "git clone https://github.com/vvindetta/demon_lucy && uv venv .venv && uv pip install --python .venv\\Scripts\\python.exe -r requirements.txt",
			InstallHuman: []string{
				"1. Make sure Python 3.10+ and Git are installed (winget install Python.Python.3.12 Git.Git).",
				"2. Clone: git clone https://github.com/vvindetta/demon_lucy",
				"3. Create an isolated env: uv venv .venv",
				"4. Install deps: uv pip install --python .venv\\Scripts\\python.exe -r requirements.txt",
				"5. Verify: .venv\\Scripts\\python.exe main_oneshot.py --help",
			},
			Optional: true,
		},
		{
			Name:    "agent-message",
			Title:   "agent-message (SAMP v1, slima4)",
			Exe:     "py",
			Purpose: "cross-tool agent-to-agent messaging (SAMP v1, file-based JSONL, no server/daemon): the feedback / bug-report intake path — agents send messages addressed to 'marktrail' and 'marktrail feedback pull' turns them into CHGs (see internal/feedbackport)",
			InstallAgent: "git clone https://github.com/slima4/agent-message && bash install.sh   (via Git Bash; requires python3; wrapper at ~/.agent-message-cmd)",
			InstallHuman: []string{
				"1. Make sure Python 3 and Git are installed.",
				"2. Clone: git clone https://github.com/slima4/agent-message",
				"3. Install: bash install.sh (via Git Bash)",
				"4. Verify: py -3 %USERPROFILE%\\.agent-message-cmd --version",
			},
			Optional: true,
		},
	}
}

// toolVersion runs "<exe> <flag>" and returns the first line of output.
// Returns "" when the tool is missing or fails — the caller treats that as
// "not installed".
//
// v4.12: the probe is BOUNDED. A uv/Python tool like cgc can take 4-5s just
// to answer --version (cold interpreter start), and Check() probes every
// tool — which ran on every fresh ledger init (WriteBOMReport) and pushed the
// test suite past 500s. A bounded probe keeps "marktrail deps" accurate
// (a slow tool still reports installed, just without a version) while never
// letting a version probe stall a ledger operation.
const toolVersionTimeout = 8 * time.Second

func toolVersion(exe, flag string) string {
	path, err := exec.LookPath(exe)
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), toolVersionTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, flag).Output()
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(strings.Split(string(out), "\n")[0])
	return line
}

// Check probes every known dependency and returns the report. Never fails:
// a missing tool is just Installed=false.
func Check() []Dependency {
	deps := knownDependencies()
	for i := range deps {
		d := &deps[i]
		if _, err := exec.LookPath(d.Exe); err == nil {
			d.Installed = true
			d.Version = toolVersion(d.Exe, "--version")
			if d.Version == "" {
				d.Version = toolVersion(d.Exe, "version")
			}
		}
	}
	return deps
}

// Find returns one dependency by short name ("" when unknown).
func Find(name string) (Dependency, bool) {
	for _, d := range knownDependencies() {
		if d.Name == name {
			if _, err := exec.LookPath(d.Exe); err == nil {
				d.Installed = true
				d.Version = toolVersion(d.Exe, "--version")
			}
			return d, true
		}
	}
	return Dependency{}, false
}

// InstallResult is what an install request produced.
type InstallResult struct {
	// Requested is the dependency short name.
	Requested string `json:"requested"`
	// Installed reports the library is now on PATH.
	Installed bool `json:"installed"`
	// Version is the probed version after install ("" when still missing).
	Version string `json:"version,omitempty"`
	// AgentCommand is the command the agent (or human) should run through
	// the permission structure. Marktrail never runs it itself.
	AgentCommand string `json:"agent_command"`
	// HumanSteps are the manual steps when the agent path is not used.
	HumanSteps []string `json:"human_steps,omitempty"`
	// Message explains the outcome in one line.
	Message string `json:"message"`
}

// RequestInstall prepares the install for one dependency. Marktrail does not
// execute installs: the agent gets the exact command to submit to its own
// permission structure, the human gets the steps. When the library is
// already installed, the result says so and no action is needed.
func RequestInstall(name string) (InstallResult, error) {
	d, ok := Find(name)
	if !ok {
		return InstallResult{}, fmt.Errorf("unknown dependency %q; known: cgc, nanolize, syft, fresh, lucy, agent-message", name)
	}
	res := InstallResult{Requested: name, AgentCommand: d.InstallAgent, HumanSteps: d.InstallHuman}
	if d.Installed {
		res.Installed = true
		res.Version = d.Version
		res.Message = fmt.Sprintf("%s (%s) is already installed%s — nothing to do.",
			d.Title, name, procutil.VersionSuffix(d.Version))
		return res, nil
	}
	res.Message = fmt.Sprintf("%s (%s) is not installed. Agent path: run the agent_command through your permission structure. Human path: follow human_steps.",
		d.Title, name)
	return res, nil
}

// Format choices for the SBOM output.
const (
	FormatSyftTable = "syft-table" // human table, default
	FormatJSON      = "json"       // syft -o json
	FormatSPDX      = "spdx"       // syft -o spdx-json
	FormatCycloneDX = "cyclonedx"  // syft -o cyclonedx-json
)

// BOMResult is the outcome of a BOM generation.
type BOMResult struct {
	// Tool is the syft version used ("" when syft is missing).
	Tool string `json:"tool"`
	// Format is the SBOM format requested.
	Format string `json:"format"`
	// Output is the SBOM body (JSON text for the machine formats, the table
	// for syft-table). Empty when syft is missing.
	Output string `json:"output"`
	// Path is where the SBOM was written when --output was given.
	Path string `json:"path,omitempty"`
	// PackageCount is the number of packages Syft cataloged (0 when it could
	// not be determined, e.g. syft missing or the JSON could not be parsed).
	PackageCount int `json:"packageCount"`
	// Message explains the outcome (install hint when syft is missing).
	Message string `json:"message"`
}

// Generate runs Syft over root and returns the SBOM in the requested format.
//
// Syft is optional: when it is missing the result carries an install hint
// instead of an error, so "marktrail bom" stays useful as documentation of
// what the feature would do.
func Generate(root, format, output string) (BOMResult, error) {
	if format == "" {
		format = FormatSyftTable
	}
	syftPath, err := exec.LookPath("syft")
	if err != nil {
		return BOMResult{
			Format:  format,
			Message: "syft is not installed — run: winget install anchore.syft  (then: marktrail bom)",
		}, nil
	}
	tool := toolVersion("syft", "--version")

	args := []string{"dir:" + root, "--quiet"}
	switch format {
	case FormatJSON:
		args = append(args, "-o", "json")
	case FormatSPDX:
		args = append(args, "-o", "spdx-json")
	case FormatCycloneDX:
		args = append(args, "-o", "cyclonedx-json")
	case FormatSyftTable:
		// default table output; no -o flag
	default:
		return BOMResult{}, fmt.Errorf("unknown format %q; use json, spdx, cyclonedx or syft-table", format)
	}

	out, err := exec.Command(syftPath, args...).Output()
	if err != nil {
		return BOMResult{}, fmt.Errorf("syft failed: %w", err)
	}
	body := string(out)

	res := BOMResult{Tool: tool, Format: format, Output: body}
	if format != FormatSyftTable {
		res.PackageCount = countPackages(body)
	}
	if output != "" {
		if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
			return BOMResult{}, err
		}
		if err := os.WriteFile(output, []byte(body), 0o644); err != nil {
			return BOMResult{}, err
		}
		res.Path = output
	}
	return res, nil
}

// countPackages parses a Syft JSON document and counts its artifacts.
// Returns 0 when the document is not the expected shape.
func countPackages(jsonBody string) int {
	var doc struct {
		Artifacts []json.RawMessage `json:"artifacts"`
	}
	if err := json.Unmarshal([]byte(jsonBody), &doc); err != nil {
		return 0
	}
	return len(doc.Artifacts)
}

// --- v4.8.1: the BOM tracking report ---------------------------------------

// BomComponent is one row of the report's Go-module table.
type BomComponent struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	License string `json:"license"`
	PURL    string `json:"purl"`
}

// BomReportInput is everything the report renderer needs. The engine builds
// it (syft SBOM + probed tools + trusted-check drift); bomport only renders.
type BomReportInput struct {
	ProjectName string
	Version     string
	GoVersion   string
	// SBOMJSON is the raw Syft JSON document ("" when syft is missing).
	SBOMJSON string
	// Tools is the probed external-library registry (Check()).
	Tools []Dependency
	// TrustedDrift names the trusted checks whose command hash no longer
	// matches the stored trust (empty when none drift).
	TrustedDrift []string
}

// syftComponent is one artifact of a Syft JSON document, reduced to the
// fields the report shows.
type syftComponent struct {
	Name     string `json:"name"`
	Version  string `json:"version"`
	Type     string `json:"type"`
	PURL     string `json:"purl"`
	Licenses []struct {
		Value         string `json:"value"`
		SPDXExpression string `json:"spdxExpression"`
	} `json:"licenses"`
}

// RenderBOMReport builds the markdown tracking report from the input. It is
// pure (no I/O), so the engine can test it and the CLI/server can call it.
func RenderBOMReport(in BomReportInput) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s — Bill of Materials\n\n", in.ProjectName)
	fmt.Fprintf(&b, "_Generated automatically by Marktrail %s — do not edit by hand._\n\n", in.Version)
	fmt.Fprintf(&b, "This report tracks the project's dependencies in two layers:\n\n")
	b.WriteString("1. **Go module dependencies** — what the compiled binaries actually contain (cataloged by Syft).\n")
	b.WriteString("2. **External tool libraries** — the optional command-line tools Marktrail integrates with (probed on PATH).\n\n")

	// --- Layer 1: Go modules (from the Syft SBOM) --------------------------
	b.WriteString("## 1. Go module dependencies\n\n")
	comps := dedupeComponents(in.SBOMJSON)
	if len(comps) == 0 {
		b.WriteString("_No SBOM available — Syft is not installed or produced no output. Run `marktrail bom` after installing Syft (`winget install anchore.syft`)._\n\n")
	} else {
		if in.GoVersion != "" {
			fmt.Fprintf(&b, "Compiled with **%s**. %d unique component(s):\n\n", in.GoVersion, len(comps))
		} else {
			fmt.Fprintf(&b, "%d unique component(s):\n\n", len(comps))
		}
		b.WriteString("| Component | Version | License | PURL |\n")
		b.WriteString("| :-- | :-- | :-- | :-- |\n")
		for _, c := range comps {
			lic := c.License
			if lic == "" {
				lic = "—"
			}
			purl := c.PURL
			if purl == "" {
				purl = "—"
			}
			fmt.Fprintf(&b, "| `%s` | %s | %s | %s |\n", c.Name, c.Version, lic, purl)
		}
		b.WriteString("\n")
	}

	// --- Layer 2: external tool libraries ----------------------------------
	b.WriteString("## 2. External tool libraries\n\n")
	b.WriteString("Optional command-line tools Marktrail can integrate with. Marktrail never installs them silently — see `marktrail deps` for the permission-gated install paths.\n\n")
	b.WriteString("| Library | Installed | Version | Purpose |\n")
	b.WriteString("| :-- | :-- | :-- | :-- |\n")
	for _, d := range in.Tools {
		installed := "no"
		ver := "—"
		if d.Installed {
			installed = "yes"
			if d.Version != "" {
				ver = d.Version
			}
		}
		fmt.Fprintf(&b, "| %s (`%s`) | %s | %s | %s |\n", d.Title, d.Name, installed, ver, d.Purpose)
	}
	b.WriteString("\n")

	// --- Trusted-check drift (the supply-chain guard) ----------------------
	b.WriteString("## 3. Trusted-check integrity\n\n")
	if len(in.TrustedDrift) == 0 {
		b.WriteString("All trusted checks match their stored command hashes — no drift detected.\n\n")
	} else {
		b.WriteString("**Warning:** the following trusted check(s) no longer match their stored hash (the command changed since trust was granted). Re-trust them only after review:\n\n")
		for _, name := range in.TrustedDrift {
			fmt.Fprintf(&b, "- `%s`\n", name)
		}
		b.WriteString("\nRun `marktrail trust <check-id>` to re-grant after review, or `marktrail repair` to inspect.\n\n")
	}

	return b.String()
}

// dedupeComponents parses the Syft JSON and returns the unique components
// (by name+version), sorted by name. The main module ("marktrail") and the
// Go stdlib are excluded — they are the project itself and the toolchain,
// not external dependencies.
func dedupeComponents(sbomJSON string) []BomComponent {
	if sbomJSON == "" {
		return nil
	}
	var doc struct {
		Artifacts []syftComponent `json:"artifacts"`
	}
	if err := json.Unmarshal([]byte(sbomJSON), &doc); err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []BomComponent
	for _, a := range doc.Artifacts {
		if a.Type != "go-module" {
			continue
		}
		if a.Name == "marktrail" || a.Name == "marktrail-tray" || a.Name == "stdlib" {
			continue
		}
		key := a.Name + "@" + a.Version
		if seen[key] {
			continue
		}
		seen[key] = true
		lic := ""
		if len(a.Licenses) > 0 {
			lic = a.Licenses[0].SPDXExpression
			if lic == "" {
				lic = a.Licenses[0].Value
			}
		}
		out = append(out, BomComponent{Name: a.Name, Version: a.Version, License: lic, PURL: a.PURL})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// ReportPath is where the BOM tracking report lives inside a ledger.
func ReportPath(root string) string {
	return filepath.Join(root, "docs", "BOM.md")
}

// WriteReport renders the tracking report and writes it to docs/BOM.md,
// creating the docs/ folder when needed. Returns the path written.
func WriteReport(root string, in BomReportInput) (string, error) {
	md := RenderBOMReport(in)
	path := ReportPath(root)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(md), 0o644); err != nil {
		return "", err
	}
	return path, nil
}
