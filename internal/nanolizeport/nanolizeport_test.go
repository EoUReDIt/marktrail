package nanolizeport

import (
	"strings"
	"testing"
)

// These tests cover the v4.7 nanolize integration surface that previously had
// no test files: Status/Doctor/Run degradation when the tool is missing, and
// the skill snippet pointer. nanolize is optional, so every function must
// degrade to an install hint instead of failing the command.

func TestStatusDegradesWhenMissing(t *testing.T) {
	// When nanolize is not on PATH, Status reports Installed=false with no
	// error and no panic. On a machine where it IS installed the fields are
	// filled; either way the probe must not fail the test.
	info := Status()
	if !info.Installed {
		if info.Version != "" || info.Path != "" {
			t.Errorf("missing nanolize should have empty Version/Path, got %q/%q", info.Version, info.Path)
		}
		return
	}
	// Installed: Path must be set; Version may be empty when --version is
	// unparseable, but never a stale value.
	if info.Path == "" {
		t.Error("installed nanolize should record the resolved path")
	}
}

func TestDoctorDegradesWhenMissing(t *testing.T) {
	root := t.TempDir()
	res, err := Doctor(root)
	if err != nil {
		t.Fatalf("Doctor should never fail the command when nanolize is missing: %v", err)
	}
	if !res.Installed {
		// Missing-tool path: exit 127 and the install hint.
		if res.ExitCode != 127 {
			t.Errorf("missing nanolize exit = %d, want 127", res.ExitCode)
		}
		if !strings.Contains(res.Output, "uv tool install") {
			t.Errorf("missing nanolize output should carry the install hint, got %q", res.Output)
		}
	}
	if res.Root != root {
		t.Errorf("Root = %q, want %q", res.Root, root)
	}
}

func TestRunDegradesWhenMissing(t *testing.T) {
	// Run with an arbitrary subcommand must degrade the same way: no error,
	// exit 127, install hint in the output.
	res, err := Run(t.TempDir(), "stop")
	if err != nil {
		t.Fatalf("Run should never fail the command when nanolize is missing: %v", err)
	}
	if res.ExitCode == 127 && !strings.Contains(res.Output, "uv tool install") {
		t.Errorf("missing nanolize Run result should be the install hint, got %+v", res)
	}
	if res.Command != "stop" {
		t.Errorf("Command = %q, want %q", res.Command, "stop")
	}
}

func TestSkillSnippetPointsAtSkillAndLedger(t *testing.T) {
	s := SkillSnippet()
	for _, want := range []string{"SKILL.md", "nano-coding", "Marktrail stays the ledger"} {
		if !strings.Contains(s, want) {
			t.Errorf("skill snippet missing %q", want)
		}
	}
}
