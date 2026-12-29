// Package shortcuts creates and manages the Windows shell shortcuts for
// Marktrail: a Desktop entry and a Start Menu (Programs) entry for the tray
// app, plus per-project CLI shortcuts.
//
// v4.7 rewrote the shortcut wrapping. Every shortcut now targets
//
//	cmd.exe /c <the real command>
//
// launched through the WScript.Shell COM object with window style 0 (hidden)
// and wait=True, exactly like:
//
//	CreateObject("WScript.Shell").Run "cmd.exe /c your-command-here", 0, True
//
// Why: a .lnk that points straight at a console binary depends on how the
// shell decides to host it (conhost handoff, window style, working directory
// quirks) — which is why "where does the terminal come from" was never
// answerable. Routing every launch through cmd.exe /c makes the start path
// explicit and identical no matter where the .lnk lives (Desktop, Start Menu,
// a project folder, a USB stick): the command inside is always a full
// absolute path, so the shortcut works from anywhere.
//
// The tray binary is a GUI binary (-H=windowsgui), so its shortcut uses the
// hidden window style; CLI shortcuts (open a terminal on a project) use the
// normal window style so the user actually sees the terminal.
package shortcuts

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"marktrail/internal/procutil"
)

// AppName is the display name of the tray app.
const AppName = "Marktrail"

// appExe returns the path of the current executable (the tray app itself).
func appExe() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.Abs(exe)
}

// desktopDir returns the user's Desktop folder (honoring OneDrive redirection
// when the shell folder points there).
func desktopDir() (string, error) {
	// Prefer the shell folder via PowerShell when available; fall back to the
	// conventional path.
	if ps, err := powershellCmd(); err == nil {
		if out, err := powershellOut(ps, "-NoProfile", "-Command",
			"[Environment]::GetFolderPath('Desktop')"); err == nil {
			if dir := strings.TrimSpace(out); dir != "" {
				return dir, nil
			}
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Desktop"), nil
}

// startMenuDir returns the user's Start Menu Programs folder.
func startMenuDir() (string, error) {
	if ps, err := powershellCmd(); err == nil {
		if out, err := powershellOut(ps, "-NoProfile", "-Command",
			"[Environment]::GetFolderPath('Programs')"); err == nil {
			if dir := strings.TrimSpace(out); dir != "" {
				return dir, nil
			}
		}
	}
	appData := os.Getenv("APPDATA")
	return filepath.Join(appData, "Microsoft", "Windows", "Start Menu", "Programs"), nil
}

func powershellOut(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// powershellCmd returns the best available PowerShell executable: pwsh
// (PowerShell 7, preferred) then powershell.exe (Windows PowerShell 5.1).
// On non-Windows platforms powershell is usually absent; callers fall back.
func powershellCmd() (string, error) {
	if p, err := exec.LookPath("pwsh"); err == nil {
		return p, nil
	}
	if p, err := exec.LookPath("powershell"); err == nil {
		return p, nil
	}
	// Last resort: absolute paths on Windows.
	if runtime.GOOS == "windows" {
		if p := filepath.Join(os.Getenv("WINDIR"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe"); fileExists(p) {
			return p, nil
		}
	}
	return "", fmt.Errorf("no PowerShell found (pwsh or powershell)")
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// targetCommand returns the full command line for the .lnk: the cmd.exe /c
// wrapper around the given command parts. The .lnk stores cmd.exe as the
// target and this string as the arguments (a .lnk target must be a real
// executable — "cmd.exe /c ..." as a target is invalid).
func targetCommand(parts ...string) string {
	return procutil.QuoteArgs(parts...)
}

// lnkScript builds the PowerShell script that writes a .lnk whose target is
// cmd.exe and whose arguments are the v4.7-wrapped command (cmd.exe /c
// <command>). windowStyle: 0 = hidden (GUI apps such as the tray), 1 =
// normal (CLIs the user should see).
func lnkScript(lnkPath, command, workdir, desc string, windowStyle int) string {
	// Escape single quotes for the COM string literals.
	q := func(s string) string { return strings.ReplaceAll(s, "'", "''") }
	return fmt.Sprintf(
		"$s=(New-Object -ComObject WScript.Shell).CreateShortcut('%s');"+
			"$s.TargetPath='%s';$s.Arguments='/c %s';$s.WorkingDirectory='%s';"+
			"$s.Description='%s';$s.WindowStyle=%d;$s.Save()",
		q(lnkPath), q("cmd.exe"), q(command), q(workdir), q(desc), windowStyle)
}

// ProjectShortcut writes a .lnk for a project's CLI into the given folder.
// The shortcut opens a terminal (window style 1) at the project root with
// marktrail.exe already pointed there, so double-clicking it lands the user
// in a working Marktrail session for that project:
//
//	cmd.exe /c "<marktrail.exe>" --root "<project>" home
//
// (home = the terminal home page; see internal/cli runHome).
func ProjectShortcut(lnkPath, marktrailExe, projectRoot string) error {
	command := targetCommand(marktrailExe, "--root", projectRoot, "home")
	script := lnkScript(lnkPath, command, projectRoot,
		"Marktrail terminal for "+filepath.Base(projectRoot), 1)
	return runPS(script)
}

// Register writes .lnk shortcuts for the tray app into the Desktop and Start
// Menu (Programs) folders. The tray is a GUI binary, so its shortcuts hide
// the console window (style 0). Returns the list of created shortcut paths.
// Failures to create a shortcut are reported but do not abort the others
// (best effort).
func Register() ([]string, error) {
	exe, err := appExe()
	if err != nil {
		return nil, err
	}
	// The tray runs hidden; wrap it in cmd.exe /c anyway so the start path
	// is explicit and identical to every other Marktrail shortcut. The .lnk
	// stores cmd.exe as target, "/c <exe>" as arguments.
	command := targetCommand(exe)
	var created []string
	var errs []string

	if dir, err := desktopDir(); err == nil {
		lnk := filepath.Join(dir, AppName+".lnk")
		if err := writeLnk(lnk, command, filepath.Dir(exe), AppName+" tray app", 0); err != nil {
			errs = append(errs, "desktop: "+err.Error())
		} else {
			created = append(created, lnk)
		}
	}

	if dir, err := startMenuDir(); err == nil {
		lnk := filepath.Join(dir, AppName+".lnk")
		if err := writeLnk(lnk, command, filepath.Dir(exe), AppName+" tray app", 0); err != nil {
			errs = append(errs, "start menu: "+err.Error())
		} else {
			created = append(created, lnk)
		}
	}

	if len(errs) > 0 {
		return created, fmt.Errorf("shortcut registration: %s", strings.Join(errs, "; "))
	}
	return created, nil
}

// writeLnk creates one .lnk at lnkPath running command (already wrapped) in
// workdir. windowStyle 0 hides the window, 1 shows it.
func writeLnk(lnkPath, command, workdir, desc string, windowStyle int) error {
	if err := os.MkdirAll(filepath.Dir(lnkPath), 0o755); err != nil {
		return err
	}
	return runPS(lnkScript(lnkPath, command, workdir, desc, windowStyle))
}

// runPS executes a PowerShell script and returns its combined output on
// failure (the COM error text is what the user needs to see).
func runPS(script string) error {
	ps, err := powershellCmd()
	if err != nil {
		return err
	}
	cmd := exec.Command(ps, "-NoProfile", "-Command", script)
	cmd.Env = procutil.ChildEnv()
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Remove deletes the registered shortcuts (Desktop + Start Menu).
func Remove() {
	if dir, err := desktopDir(); err == nil {
		os.Remove(filepath.Join(dir, AppName+".lnk"))
	}
	if dir, err := startMenuDir(); err == nil {
		os.Remove(filepath.Join(dir, AppName+".lnk"))
	}
}
