//go:build windows

// ConPTY-backed captured terminal sessions (v4.18 A1).
//
// The headless OpenTerminal in termport.go hands a terminal window to the
// user's shell and captures nothing. The in-UI console feature (v4.18) needs
// the opposite: a process whose stdout/stderr Marktrail CAN read, so the web
// UI can show what a command is doing. This file provides that on Windows via
// a real ConPTY pseudo-terminal (charmbracelet/x/conpty, built on
// golang.org/x/sys/windows — a dependency Marktrail already carries).
//
// Why ConPTY and not creack/pty: creack/pty is ErrUnsupported on Windows
// (verified via Context7), and Marktrail is Windows-native (no WSL/Docker).
// ConPTY is the OS-blessed pseudo-console (the same one Windows Terminal and
// VS Code use), so a child process sees a real console and emits real console
// output (including ANSI/VT sequences) that a terminal emulator can render.
package termport

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/charmbracelet/x/conpty"
	"golang.org/x/sys/windows"
	"marktrail/internal/diaglog"
	"marktrail/internal/procutil"
)

// defaultCols/defaultRows size the pseudo-console. A terminal emulator
// resizes it once the UI panel is laid out (Session.Resize); these are the
// starting dimensions.
const (
	defaultCols = 120
	defaultRows = 30
)

// Session is one captured terminal session: a child process attached to a
// ConPTY pseudo-terminal whose output Marktrail can read and stream (to the
// web UI's console) and to which it can write input.
//
// Lifecycle: StartCaptured spawns the process; Output streams its console
// output until the process exits; Write sends input (keyboard/commands);
// Resize fits the console to the viewer; Close tears the whole thing down
// (A5 owns the "when" — this is the "how").
//
// mu guards pty/closed: Close (and the background reaper) may run while a
// Read/Write/Resize is in flight, so every access to pty goes through the
// mutex. The blocking ConPTY Read is NOT held under the mutex (that would
// deadlock Close); instead Read grabs the pointer once and Close closes the
// underlying handle, which unblocks the pending Read with an error.
type Session struct {
	mu     sync.Mutex
	pty    *conpty.ConPty
	pid    int
	done   chan struct{} // closed when the output pump finishes
	closed bool
}

// StartCaptured starts command (a full command line, e.g. `dir` or
// `marktrail.exe home`) at dir, attached to a fresh ConPTY pseudo-terminal,
// and returns the session so the caller can read its output, write input,
// resize it, and close it.
//
// The child runs as `cmd.exe /c <command>` so a command line works the same
// way it does in a real shell (and so Marktrail's own process tree stays
// headless — the ConPTY replaces the visible console window). The output
// reader is Session.Output; the process pid is Session.PID.
func StartCaptured(dir, command string) (*Session, error) {
	start := time.Now()
	if err := EnsureDir(dir); err != nil {
		diaglog.Log(dir, diaglog.Event{Kind: "terminal_capture_start", Flow: "system", Source: "termport.StartCaptured", Action: command, Trigger: "StartCaptured", Root: dir, Cwd: dir, Status: "error", DurationMS: time.Since(start).Milliseconds(), Error: err.Error(), Detail: map[string]any{"visible": false, "mode": "conpty"}})
		return nil, err
	}
	diaglog.Log(dir, diaglog.Event{Kind: "terminal_capture_start", Flow: "system", Source: "termport.StartCaptured", Action: command, Trigger: "StartCaptured", Root: dir, Command: []string{command}, Cwd: dir, Status: "running", Detail: map[string]any{"visible": false, "mode": "conpty"}})
	pty, err := conpty.New(defaultCols, defaultRows, 0)
	if err != nil {
		diaglog.Log(dir, diaglog.Event{Kind: "terminal_capture_end", Flow: "system", Source: "termport.StartCaptured", Action: command, Trigger: "StartCaptured", Root: dir, Cwd: dir, Status: "error", DurationMS: time.Since(start).Milliseconds(), Error: err.Error(), Detail: map[string]any{"visible": false, "mode": "conpty"}})
		return nil, fmt.Errorf("create pseudo-console: %w", err)
	}
	// Resolve cmd.exe to an absolute path: charmbracelet's Spawn resolves the
	// executable name relative to attr.Dir (lookExtensions), so a bare "cmd.exe"
	// would be looked for inside the project folder and fail. An absolute path
	// is found regardless of the working directory.
	cmdExe, err := exec.LookPath("cmd.exe")
	if err != nil {
		_ = pty.Close()
		diaglog.Log(dir, diaglog.Event{Kind: "terminal_capture_end", Flow: "system", Source: "termport.StartCaptured", Action: command, Trigger: "StartCaptured", Root: dir, Cwd: dir, Status: "error", DurationMS: time.Since(start).Milliseconds(), Error: err.Error(), Detail: map[string]any{"visible": false, "mode": "conpty"}})
		return nil, fmt.Errorf("locate cmd.exe: %w", err)
	}
	attr := &syscall.ProcAttr{
		Dir: dir,
		Env: procutil.ChildEnv(),
		Sys: &syscall.SysProcAttr{
			// Run as `cmd.exe /c <command>` so the command line is parsed by
			// the shell, exactly like the headless OpenTerminal path.
			CmdLine: "cmd.exe /c " + procutil.Quote(command),
		},
	}
	pid, _, err := pty.Spawn(cmdExe, []string{cmdExe, "/c", command}, attr)
	if err != nil {
		_ = pty.Close()
		diaglog.Log(dir, diaglog.Event{Kind: "terminal_capture_end", Flow: "system", Source: "termport.StartCaptured", Action: command, Trigger: "StartCaptured", Root: dir, Command: []string{cmdExe, "/c", command}, Cwd: dir, Status: "error", DurationMS: time.Since(start).Milliseconds(), Error: err.Error(), Detail: map[string]any{"visible": false, "mode": "conpty"}})
		return nil, fmt.Errorf("spawn process in pseudo-console: %w", err)
	}
	diaglog.Log(dir, diaglog.Event{Kind: "terminal_capture_started", Flow: "system", Source: "termport.StartCaptured", Action: command, Trigger: "StartCaptured", Root: dir, Command: []string{cmdExe, "/c", command}, Cwd: dir, PID: pid, Status: "ok", DurationMS: time.Since(start).Milliseconds(), Detail: map[string]any{"visible": false, "mode": "conpty"}})
	s := &Session{pty: pty, pid: pid, done: make(chan struct{})}
	// Reap the child in the background so Output's reader unblocks when the
	// process exits (ConPTY Read returns EOF once the write end closes). The
	// waiter also gives A5 a hook to know the process is gone.
	go s.reap()
	return s, nil
}

// reap waits for the child process to exit and signals done. It deliberately
// does NOT close the ConPTY: the output reader drains the pseudo-console to
// EOF on its own (ConPTY.Read returns EOF once the child exits and the output
// pipe closes), and closing early could drop buffered output. Explicit
// teardown is Session.Close (called by the caller or A5).
func (s *Session) reap() {
	waitForProcessExit(s.pid)
	close(s.done)
}

// PID returns the child process id.
func (s *Session) PID() int { return s.pid }

// Output returns a reader that streams the child's console output until the
// process exits (then EOF). The returned reader's Close also tears the whole
// session down, so a caller that only reads can still clean up.
func (s *Session) Output() *OutputReader {
	return &OutputReader{s: s}
}

// OutputReader adapts the ConPTY's blocking Read to an io.ReadCloser whose
// Close tears the session down. ConPTY.Read implements io.Reader directly.
type OutputReader struct {
	s *Session
}

// Read blocks until the child writes console output, returning it as the
// pseudo-console emits it (ANSI/VT sequences included — a terminal emulator
// renders them). It returns io.EOF once the process has exited.
//
// The pty pointer is grabbed under the mutex, then the (blocking) Read runs
// OUTSIDE the lock so Close is never deadlocked; Close closes the underlying
// handle, which unblocks this Read with an error (reported as EOF).
func (r *OutputReader) Read(p []byte) (int, error) {
	r.s.mu.Lock()
	pty := r.s.pty
	r.s.mu.Unlock()
	if pty == nil {
		return 0, io.EOF
	}
	n, err := pty.Read(p)
	if err != nil {
		// A closed/interrupted pseudo-console reads as end-of-stream.
		return n, io.EOF
	}
	return n, nil
}

// Close tears the session down (idempotent), unblocking any pending Read.
func (r *OutputReader) Close() error {
	return r.s.Close()
}

// Write sends bytes (keyboard input / a command line + Enter) to the child's
// console. Used by the interactive console (A3/A4) to type into the session.
func (s *Session) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.pty == nil {
		return 0, fmt.Errorf("session is closed")
	}
	return s.pty.Write(b)
}

// Resize fits the pseudo-console to the viewer's dimensions (cols x rows).
// The web UI calls this once the console panel is laid out so the child's
// line-wrapping matches what the user sees.
func (s *Session) Resize(cols, rows int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.pty == nil {
		return fmt.Errorf("session is closed")
	}
	return s.pty.Resize(cols, rows)
}

// Done returns a channel closed when the child process has exited and the
// output has been fully drained. A5 uses it to know when cleanup is safe.
func (s *Session) Done() <-chan struct{} { return s.done }

// Close tears the session down: closes the ConPTY (which unblocks any pending
// Read with EOF) and marks the session closed. Idempotent.
func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	return s.closePTYLocked()
}

// Kill tears the session down AND terminates the child process tree (A5).
//
// Close only closes the pseudo-console; the child process it spawned may keep
// running (cmd.exe /c <command> keeps its inner process alive even after the
// console handle closes, and the ConPTY-spawned PID is the outer cmd.exe). A
// leaked shell holds its working directory open and keeps a handle alive, so
// A5's reaper and shutdown path call Kill to take the whole tree down:
// Close the ConPTY, then taskkill /T /F the child on Windows (the documented
// tree-kill), falling back to a single-process kill elsewhere. Idempotent.
func (s *Session) Kill() error {
	s.mu.Lock()
	alreadyClosed := s.closed
	pid := s.pid
	s.mu.Unlock()

	// Close the pseudo-console first (unblocks any pending Read with EOF),
	// whether or not it was already closed.
	_ = s.Close()

	if alreadyClosed {
		// Even on a repeat call, make sure the process tree is gone: Close and
		// Kill are complementary (Close releases the console, Kill the process),
		// and a caller may only have run one of them before.
		killProcessTree(pid)
		return nil
	}
	killProcessTree(pid)
	return nil
}

// killProcessTree terminates a process and its children by PID. A captured
// session runs `cmd.exe /c <command>`, so the ConPTY-spawned PID is the outer
// cmd.exe; killing only that orphans the inner command process (which still
// holds the working directory). On Windows `taskkill /T /F` takes the whole
// tree; elsewhere a single-process kill is the best available fallback.
// Best effort throughout: a process that already exited is not an error.
func killProcessTree(pid int) {
	if pid <= 0 {
		return
	}
	if runtime.GOOS == "windows" {
		cmd := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid)) //nolint:gosec // pid is an int from our own spawn
		if err := cmd.Run(); err == nil {
			return
		}
		// Fall through to the single-process kill if taskkill is unavailable.
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return // already gone or not ours
	}
	_ = p.Kill() //nolint:errcheck // best effort
	_ = p.Release()
}

// closePTYLocked closes the underlying pseudo-console exactly once. The caller
// must hold s.mu.
func (s *Session) closePTYLocked() error {
	if s.pty == nil {
		return nil
	}
	p := s.pty
	s.pty = nil
	return p.Close()
}

// waitForProcessExit blocks until the process with the given pid exits. It
// opens a process handle and waits on it; when the handle cannot be opened
// (the process already exited, or access is denied) it returns immediately so
// the reap goroutine never wedges.
func waitForProcessExit(pid int) {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return // already gone or not ours to wait on
	}
	defer windows.CloseHandle(h) //nolint:errcheck
	// INFINITE: the ConPTY's own pipe close is the backstop if this ever
	// returns spuriously; Close() also unblocks readers independently.
	windows.WaitForSingleObject(windows.Handle(h), windows.INFINITE) //nolint:errcheck
}