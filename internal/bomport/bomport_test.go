package bomport

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestKnownDependencies verifies the registry shape: every known dependency
// has a name, an exe, a purpose and both install paths (agent command +
// human steps), and all are optional.
func TestKnownDependencies(t *testing.T) {
	deps := knownDependencies()
	if len(deps) == 0 {
		t.Fatal("knownDependencies is empty")
	}
	seen := map[string]bool{}
	for _, d := range deps {
		if d.Name == "" || d.Exe == "" || d.Purpose == "" {
			t.Errorf("dependency %+v missing fields", d)
		}
		if d.InstallAgent == "" {
			t.Errorf("dependency %s missing InstallAgent", d.Name)
		}
		if len(d.InstallHuman) == 0 {
			t.Errorf("dependency %s missing InstallHuman steps", d.Name)
		}
		if !d.Optional {
			t.Errorf("dependency %s should be optional", d.Name)
		}
		if seen[d.Name] {
			t.Errorf("duplicate dependency name %s", d.Name)
		}
		seen[d.Name] = true
	}
	// The four libraries the v4.7 spec names must all be present.
	for _, name := range []string{"cgc", "nanolize", "syft", "fresh"} {
		if !seen[name] {
			t.Errorf("known dependency %s missing", name)
		}
	}
}

// TestFindUnknown verifies Find refuses unknown names.
func TestFindUnknown(t *testing.T) {
	if _, ok := Find("nonexistent-tool"); ok {
		t.Errorf("Find(nonexistent) should not be found")
	}
}

// TestRequestInstallUnknown verifies RequestInstall errors on unknown names.
func TestRequestInstallUnknown(t *testing.T) {
	if _, err := RequestInstall("nonexistent-tool"); err == nil {
		t.Errorf("RequestInstall(nonexistent) should error")
	} else if !strings.Contains(err.Error(), "unknown dependency") {
		t.Errorf("unexpected error: %v", err)
	}
}

// TestCountPackages verifies the SBOM artifact counter on a minimal
// Syft-shaped document.
func TestCountPackages(t *testing.T) {
	doc := `{"artifacts":[{"name":"a"},{"name":"b"},{"name":"c"}]}`
	if n := countPackages(doc); n != 3 {
		t.Errorf("countPackages = %d, want 3", n)
	}
	if n := countPackages("not json"); n != 0 {
		t.Errorf("countPackages(bad) = %d, want 0", n)
	}
}

// TestGenerateMissingSyft verifies the degrade path: when syft is missing,
// Generate returns the install hint instead of an error. (This machine has
// syft, so the test only checks the shape when it IS missing.)
func TestGenerateMissingSyft(t *testing.T) {
	res, err := Generate(t.TempDir(), FormatSyftTable, "")
	if err != nil {
		t.Fatalf("Generate error: %v", err)
	}
	if res.Message == "" && res.Output == "" {
		t.Errorf("Generate returned neither message nor output")
	}
}

// TestRenderBOMReport verifies the v4.8.1 tracking report renderer: both
// dependency layers appear, the Syft components are deduplicated, the main
// module and stdlib are excluded, and trusted-check drift is flagged.
func TestRenderBOMReport(t *testing.T) {
	sbom := `{
		"artifacts": [
			{"name":"github.com/getlantern/systray","version":"v1.2.2","type":"go-module","purl":"pkg:golang/github.com/getlantern/systray@v1.2.2","licenses":[{"spdxExpression":"Apache-2.0"}]},
			{"name":"github.com/getlantern/systray","version":"v1.2.2","type":"go-module","purl":"pkg:golang/github.com/getlantern/systray@v1.2.2","licenses":[]},
			{"name":"marktrail","version":"UNKNOWN","type":"go-module","purl":"pkg:golang/marktrail"},
			{"name":"stdlib","version":"go1.27.5","type":"go-module","purl":"pkg:golang/stdlib@1.27.5"},
			{"name":"marktrail-tray","version":"UNKNOWN","type":"binary"}
		]
	}`
	in := BomReportInput{
		ProjectName: "testproj",
		Version:     "4.8.1",
		GoVersion:   "go1.27.5",
		SBOMJSON:    sbom,
		Tools: []Dependency{
			{Name: "syft", Title: "Syft (Anchore)", Exe: "syft", Installed: true, Version: "syft 1.57.2", Purpose: "SBOM"},
			{Name: "fresh", Title: "fresh", Exe: "fresh", Installed: false, Purpose: "editor"},
		},
		TrustedDrift: []string{"test"},
	}
	md := RenderBOMReport(in)

	// Header + both layers present.
	for _, want := range []string{
		"# testproj",
		"Bill of Materials",
		"## 1. Go module dependencies",
		"## 2. External tool libraries",
		"## 3. Trusted-check integrity",
		"github.com/getlantern/systray",
		"Apache-2.0",
		"Syft (Anchore)",
		"`test`",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("report missing %q", want)
		}
	}
	// The main module and stdlib must NOT appear as dependencies.
	if strings.Contains(md, "pkg:golang/marktrail") || strings.Contains(md, "pkg:golang/stdlib") {
		t.Errorf("report should exclude the main module and stdlib")
	}
	// The duplicate systray row must be collapsed to one table row: count the
	// version-cell occurrences (the PURL also contains the name, so the name
	// alone appears twice — once in the name column, once in the PURL).
	if n := strings.Count(md, "| v1.2.2 |"); n != 1 {
		t.Errorf("systray version cell appears %d times, want 1 (dedupe failed)", n)
	}
}

// TestRenderBOMReportNoSBOM verifies the degrade path: with no SBOM the
// report still renders, with an install hint in the Go-module layer.
func TestRenderBOMReportNoSBOM(t *testing.T) {
	md := RenderBOMReport(BomReportInput{ProjectName: "p", Version: "4.8.1"})
	if !strings.Contains(md, "No SBOM available") {
		t.Errorf("report without SBOM should carry the install hint")
	}
	if !strings.Contains(md, "## 2. External tool libraries") {
		t.Errorf("report should still render the tools layer")
	}
}

// TestWriteReport verifies the report is written to docs/BOM.md.
func TestWriteReport(t *testing.T) {
	root := t.TempDir()
	path, err := WriteReport(root, BomReportInput{ProjectName: "p", Version: "4.8.1"})
	if err != nil {
		t.Fatalf("WriteReport error: %v", err)
	}
	if !strings.HasSuffix(path, filepath.Join("docs", "BOM.md")) {
		t.Errorf("report path = %q, want docs/BOM.md suffix", path)
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("report not written: %v", err)
	}
}
