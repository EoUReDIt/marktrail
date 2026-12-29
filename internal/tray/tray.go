// Package tray is the Marktrail v4.0 system-tray host: it starts the
// localhost web server, shows a tray icon with Open UI / Re-register
// shortcuts / Quit, and keeps the process alive until Quit.
//
// v4.7 additions:
//   - first-run shortcut registration: when appsettings has never recorded a
//     registration ("shortcutVersion"), the tray registers the Desktop /
//     Start Menu shortcuts itself and stamps the version, so a first
//     deployment always ends with working shortcuts regardless of where the
//     binaries live. "marktrail shortcut" redoes them on demand.
//   - the tray polls the quit-marker file (appsettings.json.quit, written by
//     "marktrail serve --stop") every second and exits when it appears.
//
// Build with CGO_ENABLED=1 and -ldflags "-H=windowsgui" so no console window
// appears (systray requires cgo).
package tray

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/getlantern/systray"

	"marktrail/internal/appsettings"
	"marktrail/internal/engine"
	"marktrail/internal/icon"
	"marktrail/internal/server"
	"marktrail/internal/shortcuts"
)

// shortcutVersion is the Marktrail version whose shortcut layout the tray
// last registered. It is derived from the engine's single version constant
// (v4.8: no second literal to drift), so a product bump also re-stamps the
// shortcuts once. The wrapping itself has not changed since v4.7.
var shortcutVersion = engine.MarktrailVersion

// Run starts the web server and the tray loop. It blocks until the user quits
// from the tray. Returns the served address for logging.
//
// v4.7.1 hardening:
//   - the port is probed before binding, so a collision with another app
//     (e.g. a different tool already on 8730) fails with an actionable
//     message instead of a silent non-binding;
//   - a single-instance guard (a lock file next to appsettings) keeps two
//     trays from coexisting on different ports; the lock is released when
//     this process exits.
func Run(s *appsettings.Settings, port int) (string, error) {
	if err := checkPortFree(port); err != nil {
		return "", err
	}
	release, err := acquireInstanceLock()
	if err != nil {
		return "", err
	}
	defer release()

	srv := server.New(s)
	addr, err := srv.ListenAndServe(port)
	if err != nil {
		return "", fmt.Errorf("web server: %w", err)
	}

	url := "http://" + addr
	// A5: on quit, tear down every captured terminal session so the tray does
	// not leak ConPTY handles or working directories when it exits.
	systray.Run(func() { onReady(url, s) }, func() { srv.Close() })
	return addr, nil
}

// checkPortFree probes whether the port is already bound and returns an
// actionable error naming the owning process when it is. (The friction
// report: a port collision used to leave the tray silently not serving.)
func checkPortFree(port int) error {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err == nil {
		ln.Close() // free — bind for real in ListenAndServe
		return nil
	}
	// Bound (or otherwise refused): name the owner when we can.
	owner := processOnPort(port)
	if owner != "" {
		return fmt.Errorf("port %d is already in use by %s — stop it or start the tray on another port (marktrail serve --port <n>)", port, owner)
	}
	return fmt.Errorf("port %d is already in use — stop the other app or start the tray on another port (marktrail serve --port <n>)", port)
}

// processOnPort returns a short description of the process bound to the port
// (via netstat -ano), or "" when it cannot be determined. Best effort.
func processOnPort(port int) string {
	out, err := exec.Command("netstat", "-ano", "-p", "TCP").Output()
	if err != nil {
		return ""
	}
	// netstat lines: "  TCP    127.0.0.1:8730   0.0.0.0:0   LISTENING   1234"
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 || fields[0] != "TCP" {
			continue
		}
		local := fields[1]
		if i := strings.LastIndex(local, ":"); i > 0 && local[i+1:] == fmt.Sprintf("%d", port) {
			pid := fields[4]
			name := processName(pid)
			if name != "" {
				return fmt.Sprintf("%s (pid %s)", name, pid)
			}
			return fmt.Sprintf("pid %s", pid)
		}
	}
	return ""
}

// processName returns the process name for a pid (via tasklist), or "".
func processName(pid string) string {
	out, err := exec.Command("tasklist", "/FI", "PID eq "+pid, "/FO", "CSV", "/NH").Output()
	if err != nil {
		return ""
	}
	// CSV: "marktrail-tray.exe","1234","Console","1","12,345 K"
	line := strings.TrimSpace(string(out))
	if !strings.HasPrefix(line, "\"") {
		return ""
	}
	if end := strings.Index(line[1:], "\""); end >= 0 {
		return line[1 : 1+end]
	}
	return ""
}

// instanceLockPath is the single-instance lock file (next to appsettings).
func instanceLockPath() string {
	p, err := appsettings.Path()
	if err != nil {
		return ""
	}
	return p + ".lock"
}

// acquireInstanceLock takes the single-instance lock file (created with
// O_EXCL so a second tray cannot take it). Returns a release function that
// removes the lock. When the lock is stale (its pid is gone) it is stolen,
// so a crashed tray never blocks the next start.
func acquireInstanceLock() (func(), error) {
	path := instanceLockPath()
	if path == "" {
		return func() {}, nil
	}
	// Steal a stale lock: the file exists but no live process owns it.
	if data, err := os.ReadFile(path); err == nil {
		if pid, perr := strconv.Atoi(strings.TrimSpace(string(data))); perr == nil && !processAlive(pid) {
			os.Remove(path)
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		if os.IsExist(err) {
			return nil, fmt.Errorf("another Marktrail tray is already running (lock: %s) — quit it first (tray menu > Quit, or: marktrail serve --stop)", path)
		}
		return nil, err
	}
	fmt.Fprintf(f, "%d", os.Getpid())
	f.Close()
	return func() { os.Remove(path) }, nil
}

// processAlive reports whether a process with the given pid exists (Windows:
// OpenProcess with QUERY_LIMITED_INFORMATION).
func processAlive(pid int) bool {
	if runtime.GOOS != "windows" {
		// Best effort on other platforms: signal 0 tests existence.
		p, err := os.FindProcess(pid)
		return err == nil && p != nil
	}
	h, err := syscall.OpenProcess(0x1000, false, uint32(pid)) // PROCESS_QUERY_LIMITED_INFORMATION
	if err != nil {
		return false
	}
	syscall.CloseHandle(h)
	return true
}

// registerShortcutsIfNeeded registers the Desktop / Start Menu shortcuts on
// first deployment (or after a version bump) and stamps appsettings so it
// happens once. Best effort: a failure is logged to stderr (invisible in the
// GUI build) and never blocks the tray.
func registerShortcutsIfNeeded(s *appsettings.Settings) {
	if s.ShortcutVersion == shortcutVersion {
		return // already registered for this version
	}
	created, err := shortcuts.Register()
	if err != nil && len(created) == 0 {
		fmt.Fprintln(os.Stderr, "shortcut registration failed:", err)
		return
	}
	s.ShortcutVersion = shortcutVersion
	if err := appsettings.Save(s); err != nil {
		fmt.Fprintln(os.Stderr, "could not stamp shortcutVersion:", err)
	}
}

func onReady(url string, s *appsettings.Settings) {
	systray.SetIcon(icon.Data)
	systray.SetTitle("Marktrail")
	systray.SetTooltip("Marktrail — localhost change ledger")

	// First deployment: make sure the shortcuts exist (cmd.exe /c wrapped,
	// v4.7) before anything else happens.
	registerShortcutsIfNeeded(s)

	mOpen := systray.AddMenuItem("Open UI", "Open the Marktrail web UI in your browser")
	mShort := systray.AddMenuItem("Re-register shortcuts", "Create Desktop / Start Menu shortcuts")
	systray.AddSeparator()
	mQuit := systray.AddMenuItem("Quit", "Stop the Marktrail tray app")

	go func() {
		for {
			select {
			case <-mOpen.ClickedCh:
				openBrowser(url)
			case <-mShort.ClickedCh:
				shortcuts.Register() // best effort; tray stays alive
			case <-mQuit.ClickedCh:
				systray.Quit()
				return
			}
		}
	}()

	// Quit-marker poll: "marktrail serve --stop" writes appsettings.json.quit;
	// the tray notices within ~1s and exits. (The marker is the reliable
	// cross-process signal — killing a GUI process by window title is not.)
	go watchQuitMarker()

	// Open the UI on first launch so the user sees something happened.
	openBrowser(url)
}

// quitMarkerPath returns the quit-marker file path (appsettings.json.quit).
func quitMarkerPath() string {
	p, err := appsettings.Path()
	if err != nil {
		return ""
	}
	return p + ".quit"
}

// watchQuitMarker polls the quit marker every second and quits the tray when
// it appears. The marker is DELETED when noticed (consumed): a stale marker
// left by a previous run must not kill the next tray start. Runs in its own
// goroutine; systray.Quit is safe to call from any goroutine.
func watchQuitMarker() {
	marker := quitMarkerPath()
	if marker == "" {
		return
	}
	for {
		if _, err := os.Stat(marker); err == nil {
			// Consume the marker so it cannot affect a future start.
			os.Remove(marker)
			systray.Quit()
			return
		}
		time.Sleep(time.Second)
	}
}

// openBrowser launches the default browser for url (Windows-first, but works
// on other platforms via the standard commands). The browser launch is
// headless from Marktrail's side: no console window is created for it.
func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start() // best effort
}