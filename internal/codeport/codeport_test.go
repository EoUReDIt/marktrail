package codeport

import (
	"os"
	"strings"
	"testing"
)

// TestTestNoCGCHatch verifies the v4.12 escape hatch: with
// MARKTRAIL_TEST_NO_CGC=1, Status() reports not-installed without shelling
// out to cgc, so the test suite never pays the uv/Python cold start.
func TestTestNoCGCHatch(t *testing.T) {
	// The suite's TestMain sets the hatch by default; confirm the probe
	// respects it and degrades cleanly.
	os.Setenv("MARKTRAIL_TEST_NO_CGC", "1")
	defer os.Unsetenv("MARKTRAIL_TEST_NO_CGC")

	if !testNoCGC() {
		t.Fatal("testNoCGC() should be true with the env set")
	}
	st := Status()
	if st.Installed {
		t.Errorf("Status() should report not-installed under the hatch, got %+v", st)
	}
	if st.Path != "" || st.Version != "" {
		t.Errorf("Status() under the hatch should have empty Path/Version, got %q/%q", st.Path, st.Version)
	}
}

// TestCleanOutput verifies the startup-banner stripping: cgc's config/load
// lines are removed, the real output is kept and trimmed.
func TestCleanOutput(t *testing.T) {
	in := "Loaded configuration from: C:\\x\\.env\r\n" +
		"Using database: relate (source: C:\\x\\.env)\r\n" +
		"Resolving context...\r\n" +
		"Initializing services and database connection...\r\n" +
		"Services initialized.\r\n" +
		"Found 1 matches for 'LandChange':\r\n" +
		"table row\r\n"
	got := cleanOutput(in)
	if strings.Contains(got, "Loaded configuration") {
		t.Errorf("cleanOutput kept the banner:\n%s", got)
	}
	if !strings.Contains(got, "Found 1 matches") {
		t.Errorf("cleanOutput dropped the real output:\n%s", got)
	}
	if strings.HasPrefix(got, "\r\n") || strings.HasPrefix(got, "\n") {
		t.Errorf("cleanOutput did not trim leading newlines:\n%q", got)
	}
}

// TestStatusMissingCgc verifies the degrade path: when cgc is not on PATH,
// Status reports not-installed (this test machine has cgc, so we only check
// the shape — Installed must be a bool and Version/Path consistent).
func TestStatusShape(t *testing.T) {
	st := Status()
	if st.Installed {
		if st.Path == "" {
			t.Errorf("installed cgc but no path")
		}
	} else if st.Path != "" || st.Version != "" {
		t.Errorf("not-installed cgc but path/version set: %+v", st)
	}
}

// TestParseProjectStats verifies the per-repo stats parser: the pointed
// "cgc stats <path>" table (Files/Functions/Classes/Imported Modules) is
// extracted correctly.
func TestParseProjectStats(t *testing.T) {
	out := "📊 Statistics for: F:\\proj\n" +
		"\n" +
		"┌──────────────────┬───────┐\n" +
		"│ Metric           │ Count │\n" +
		"├──────────────────┼───────┤\n" +
		"│ Files            │   108 │\n" +
		"│ Functions        │   553 │\n" +
		"│ Classes          │     0 │\n" +
		"│ Imported Modules │    54 │\n" +
		"└──────────────────┴───────┘\n"
	p := parseProjectStats(out)
	if !p.Available {
		t.Errorf("parseProjectStats should mark the parse available")
	}
	if p.Files != 108 || p.Functions != 553 || p.Classes != 0 || p.ImportedModules != 54 {
		t.Errorf("parseProjectStats wrong: files=%d functions=%d classes=%d modules=%d",
			p.Files, p.Functions, p.Classes, p.ImportedModules)
	}
}

// TestParseStatsEmpty verifies the whole-database parser yields 0 files on an
// empty table — the condition the VerifyChange empty-graph guard keys on.
func TestParseStatsEmpty(t *testing.T) {
	g := ParseStats("┌──────────────┬───────┐\n│ Metric       │ Count │\n├──────────────┼───────┤\n└──────────────┴───────┘\n")
	if g.Files != 0 {
		t.Errorf("empty stats table should parse to 0 files, got %d", g.Files)
	}
}
