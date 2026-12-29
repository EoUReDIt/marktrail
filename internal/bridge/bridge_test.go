package bridge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAssessShape verifies the bridge assessment always reports the engine
// stance and never claims MCP exposure.
func TestAssessShape(t *testing.T) {
	st := Assess()
	if st.Engine != "engine" {
		t.Errorf("Engine = %q, want engine", st.Engine)
	}
	if st.MCPExposed {
		t.Errorf("MCPExposed = true, must be false (Marktrail never embeds MCP)")
	}
	if !st.CLIOnly {
		t.Errorf("CLIOnly = false, must be true")
	}
	if !strings.Contains(st.CodeReader, "codegraphcontext") {
		t.Errorf("CodeReader = %q", st.CodeReader)
	}
}

// TestConfigJSONShape verifies the printed MCP config is valid JSON with the
// mcpServers block and the do-not-install note.
func TestConfigJSONShape(t *testing.T) {
	cfg, err := ConfigJSON()
	if err != nil {
		t.Fatalf("ConfigJSON error: %v", err)
	}
	for _, want := range []string{"mcpServers", "mcpproxy", "127.0.0.1:8089", "does not write"} {
		if !strings.Contains(cfg, want) {
			t.Errorf("ConfigJSON missing %q:\n%s", want, cfg)
		}
	}
}

// TestCheckReportsShape verifies the probe map always has both keys.
func TestCheckReportsShape(t *testing.T) {
	rep := CheckReports()
	if _, ok := rep["mcpproxy-hub"]; !ok {
		t.Errorf("CheckReports missing mcpproxy-hub")
	}
	if _, ok := rep["cgc"]; !ok {
		t.Errorf("CheckReports missing cgc")
	}
}

// TestEnsureNoMCPFiles verifies the guard finds mcp-named files in a folder
// and ignores everything else.
func TestEnsureNoMCPFiles(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"mcp-config.json", "entries.md", "MCP_STUFF.txt"} {
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	found := EnsureNoMCPFiles(dir)
	if len(found) != 2 {
		t.Errorf("EnsureNoMCPFiles found %v, want 2 files", found)
	}
}
