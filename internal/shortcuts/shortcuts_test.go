package shortcuts

import (
	"strings"
	"testing"
)

// TestTargetCommand verifies the v4.7 wrapping: the command parts are joined
// with spaces, each part quoted when it contains spaces, and the .lnk will
// store cmd.exe as target with "/c <command>" as arguments.
func TestTargetCommand(t *testing.T) {
	got := targetCommand(`C:\path with spaces\marktrail.exe`, "--root", `F:\proj`)
	want := `"C:\path with spaces\marktrail.exe" --root F:\proj`
	if got != want {
		t.Errorf("targetCommand = %q, want %q", got, want)
	}

	// No spaces -> no quotes.
	got = targetCommand("marktrail.exe", "home")
	if got != "marktrail.exe home" {
		t.Errorf("targetCommand = %q, want %q", got, "marktrail.exe home")
	}
}

// TestLnkScriptShape verifies the PowerShell script the .lnk writer runs:
// target = cmd.exe, arguments = /c <command>, window style honored.
func TestLnkScriptShape(t *testing.T) {
	script := lnkScript(`C:\Users\me\Desktop\Marktrail.lnk`,
		`"C:\prog\marktrail.exe" --root F:\proj home`,
		`F:\proj`, "Marktrail terminal", 1)

	for _, want := range []string{
		"CreateShortcut",
		"TargetPath='cmd.exe'",
		"Arguments='/c",
		"WindowStyle=1",
		"Save()",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("lnkScript missing %q in:\n%s", want, script)
		}
	}
	// Hidden style for the tray.
	script0 := lnkScript(`C:\x.lnk`, "cmd.exe", `C:\`, "tray", 0)
	if !strings.Contains(script0, "WindowStyle=0") {
		t.Errorf("lnkScript(0) missing WindowStyle=0 in:\n%s", script0)
	}
}

// TestLnkScriptEscapesQuotes verifies single quotes in paths are escaped for
// the COM string literals (a path with an apostrophe must not break the
// script).
func TestLnkScriptEscapesQuotes(t *testing.T) {
	script := lnkScript(`C:\O'Brien\Marktrail.lnk`, "cmd.exe", `C:\O'Brien`, "it's", 0)
	if !strings.Contains(script, "O''Brien") {
		t.Errorf("lnkScript did not escape single quotes:\n%s", script)
	}
}
