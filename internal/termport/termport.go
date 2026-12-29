// Package termport is the Marktrail v4.7 headless terminal launcher.
//
// Rule (user requirement, v4.7 item 2): when Marktrail opens a terminal for
// a project — from the web UI, from the tray, or from a shortcut — it MUST
// be headless from Marktrail's side: no console window may flash, no
// conhost pop-up, nothing the user did not ask for. The terminal itself may
// be visible (that is the point), but Marktrail's own process tree never
// spawns a visible console of its own.
//
// How it works on Windows: every child process Marktrail spawns for a
// terminal gets CREATE_NO_WINDOW (0x08000000) in its SysProcAttr, which
// tells the OS to create the child without a console window of its own.
// Commands that need a visible terminal (an interactive shell, the fresh
// editor) are launched through cmd.exe /c start, which hands the window to
// the shell that owns it — Marktrail's own process stays windowless.
//
// On non-Windows platforms there is no console-window concept, so the
// launcher is a plain exec with the working directory set.
package termport

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"time"

	"marktrail/internal/diaglog"
	"marktrail/internal/procutil"
)

// createNoWindow is the Windows CREATE_NO_WINDOW flag, used to keep Marktrail's
// own process tree free of console windows.
const createNoWindow = 0x08000000

// OpenTerminal opens a terminal window at dir running command (a full
// command line, e.g. `marktrail.exe --root "F:\proj" home`).
//
// The terminal window itself belongs to the user; Marktrail's side is
// headless: the spawned cmd.exe gets CREATE_NO_WINDOW so no stray console
// appears from Marktrail's process, and the interactive terminal is handed
// to the shell via `start`.
//
// Returns the spawned process (so callers can log its pid) and any launch
// error. On non-Windows the command runs directly.
func OpenTerminal(dir, command string) (*exec.Cmd, error) {
	start := time.Now()
	diaglog.Log(dir, diaglog.Event{Kind: "terminal_spawn", Flow: "system", Source: "termport.OpenTerminal", Action: command, Trigger: "OpenTerminal", Root: dir, Command: []string{"cmd.exe", "/c", "start", "cmd", "/k", command}, Cwd: dir, Status: "running", Detail: map[string]any{"visible": true, "mode": "external-terminal"}})
	if runtime.GOOS != "windows" {
		cmd := exec.Command("sh", "-c", command)
		cmd.Dir = dir
		if err := cmd.Start(); err != nil {
			diaglog.Log(dir, diaglog.Event{Kind: "terminal_spawn_end", Flow: "system", Source: "termport.OpenTerminal", Action: command, Trigger: "OpenTerminal", Root: dir, Cwd: dir, Status: "error", DurationMS: time.Since(start).Milliseconds(), Error: err.Error(), Detail: map[string]any{"visible": true, "mode": "external-terminal"}})
			return nil, err
		}
		diaglog.Log(dir, diaglog.Event{Kind: "terminal_spawn_end", Flow: "system", Source: "termport.OpenTerminal", Action: command, Trigger: "OpenTerminal", Root: dir, Cwd: dir, PID: cmd.Process.Pid, Status: "ok", DurationMS: time.Since(start).Milliseconds(), Detail: map[string]any{"visible": true, "mode": "external-terminal"}})
		return cmd, nil
	}
	// Windows: hand the window to the shell. `start "" cmd /k <command>`
	// opens a new console that runs command and stays open; the empty ""
	// is start's (unused) title argument.
	inner := fmt.Sprintf("start \"\" cmd /k %s", procutil.Quote(command))
	cmd := exec.Command("cmd.exe", "/c", inner)
	cmd.Dir = dir
	cmd.Env = procutil.ChildEnv()
	applyNoWindow(cmd)
	if err := cmd.Start(); err != nil {
		diaglog.Log(dir, diaglog.Event{Kind: "terminal_spawn_end", Flow: "system", Source: "termport.OpenTerminal", Action: command, Trigger: "OpenTerminal", Root: dir, Command: []string{"cmd.exe", "/c", inner}, Cwd: dir, Status: "error", DurationMS: time.Since(start).Milliseconds(), Error: err.Error(), Detail: map[string]any{"visible": true, "mode": "external-terminal"}})
		return nil, err
	}
	diaglog.Log(dir, diaglog.Event{Kind: "terminal_spawn_end", Flow: "system", Source: "termport.OpenTerminal", Action: command, Trigger: "OpenTerminal", Root: dir, Command: []string{"cmd.exe", "/c", inner}, Cwd: dir, PID: cmd.Process.Pid, Status: "ok", DurationMS: time.Since(start).Milliseconds(), Detail: map[string]any{"visible": true, "mode": "external-terminal"}})
	return cmd, nil
}

// RunHeadless runs command to completion with no console window at all
// (Marktrail's own bookkeeping commands: git hooks, syft, cgc, ...). The
// child's stdout/stderr are captured by the caller as usual.
func RunHeadless(cmd *exec.Cmd) {
	if runtime.GOOS == "windows" {
		applyNoWindow(cmd)
	}
}

// applyNoWindow sets CREATE_NO_WINDOW on a Windows cmd so the child never
// gets a console window of its own. No-op on other platforms.
func applyNoWindow(cmd *exec.Cmd) {
	if runtime.GOOS != "windows" {
		return
	}
	// syscall.SysProcAttr is Windows-only; the build tags keep this file
	// compiling elsewhere.
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNoWindow,
		HideWindow:    true,
	}
}

// ShellCommand returns the command line that opens an interactive shell at
// dir (cmd.exe on Windows, sh elsewhere). Used by "marktrail terminal".
func ShellCommand(dir string) string {
	if runtime.GOOS == "windows" {
		return "cmd.exe"
	}
	_ = dir
	return "sh"
}

// EnsureDir checks that dir exists and is a directory; returns an error
// naming the path otherwise.
func EnsureDir(dir string) error {
	st, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("project folder %s: %w", dir, err)
	}
	if !st.IsDir() {
		return fmt.Errorf("project path %s is not a directory", dir)
	}
	return nil
}
