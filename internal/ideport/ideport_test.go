package ideport

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStatusDefaultDisabled(t *testing.T) {
	root := t.TempDir()
	st := Status(root)
	if st.Enabled {
		t.Error("missing state file should mean disabled")
	}
	if !st.Planned {
		t.Error("feature should be marked planned (not yet designed)")
	}
}

func TestEnableDisableRoundtrip(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".changes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Enable(root, "human"); err != nil {
		t.Fatalf("enable: %v", err)
	}
	st := Status(root)
	if !st.Enabled || st.EnabledBy != "human" || st.EnabledAt == "" {
		t.Errorf("after enable: %+v", st)
	}
	if err := Disable(root); err != nil {
		t.Fatalf("disable: %v", err)
	}
	st = Status(root)
	if st.Enabled {
		t.Errorf("after disable: %+v", st)
	}
	// The state file stays (history readable), just flipped off.
	if _, err := os.Stat(statePath(root)); err != nil {
		t.Errorf("state file should persist after disable: %v", err)
	}
}

func TestMalformedStateTreatedAsDisabled(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".changes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(statePath(root), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := Status(root)
	if st.Enabled {
		t.Error("malformed state should mean disabled")
	}
}

func TestNote(t *testing.T) {
	got := StatusInfo{Planned: true}.Note()
	if got == "" {
		t.Error("disabled note should not be empty")
	}
	now := "2026-01-02T00:00:00.000Z"
	got = StatusInfo{Enabled: true, EnabledAt: now, EnabledBy: "human"}.Note()
	if got != "enabled at "+now+" by human" {
		t.Errorf("enabled note = %q", got)
	}
}
