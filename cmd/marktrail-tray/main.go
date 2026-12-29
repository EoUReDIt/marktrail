// marktrail-tray is the Marktrail v4.0 system-tray host (cgo + windowsgui).
//
// Build:
//   go build -ldflags "-H=windowsgui" -o marktrail-tray.exe ./cmd/marktrail-tray
//
// It loads appsettings, starts the localhost web server, registers Desktop /
// Start Menu shortcuts, and shows the tray icon. Quit from the tray to stop.
package main

import (
	"flag"
	"fmt"
	"os"

	"marktrail/internal/appsettings"
	"marktrail/internal/shortcuts"
	"marktrail/internal/tray"
)

func main() {
	port := flag.Int("port", 0, "port to listen on (0 = appsettings port, default 8730)")
	flag.Parse()

	s, err := appsettings.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
	if !s.LoginDisabled && !s.HasPassword() {
		fmt.Fprintln(os.Stderr, "Login is enabled but no password is set.")
		fmt.Fprintln(os.Stderr, "  Set one:  marktrail serve --set-password --password <pw>")
		fmt.Fprintln(os.Stderr, "  Or skip:  marktrail serve --login off")
		os.Exit(1)
	}

	p := s.Port
	if *port != 0 {
		p = *port
	}

	// v4.7: shortcuts are registered by the tray itself on first run
	// (registerShortcutsIfNeeded in internal/tray), stamped in appsettings
	// so it happens once per shortcut version. This call is the fallback
	// for a tray started outside the normal path; it is idempotent.
	shortcuts.Register() //nolint:errcheck // best effort; tray continues anyway

	addr, err := tray.Run(s, p)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
	_ = addr // tray.Run blocks until quit
}