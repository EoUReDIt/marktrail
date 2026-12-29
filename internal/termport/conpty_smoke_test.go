//go:build windows

package termport

import (
	"strings"
	"testing"
	"time"
)

// TestStartCapturedSmoke is a live smoke test of the ConPTY captured-session
// path (v4.18 A1): spawn a trivial command, confirm its output streams back
// through the pseudo-terminal, and that the session tears down cleanly.
//
// ConPTY output arrives in chunks (ANSI/VT sequences included) and EOF lags a
// little behind process exit (cmd.exe releases the console on teardown), so the
// reader is given a generous budget and the assertion is "the echoed text shows
// up", not "EOF arrives within X".
func TestStartCapturedSmoke(t *testing.T) {
	dir := t.TempDir()
	s, err := StartCaptured(dir, "echo hello-from-conpty")
	if err != nil {
		t.Fatalf("StartCaptured: %v", err)
	}
	defer s.Close()
	if s.PID() == 0 {
		t.Fatal("expected a non-zero pid")
	}

	// Stream the output in the background; collect what arrives.
	var collected strings.Builder
	got := make(chan struct{})
	go func() {
		defer close(got)
		buf := make([]byte, 4096)
		r := s.Output()
		deadline := time.After(15 * time.Second)
		for {
			select {
			case <-deadline:
				return
			default:
			}
			n, err := r.Read(buf)
			if n > 0 {
				collected.Write(buf[:n])
			}
			if err != nil { // EOF or closed
				return
			}
		}
	}()

	// The process must exit (Done closes) within the budget.
	select {
	case <-s.Done():
		// good — the child ran and exited
	case <-time.After(15 * time.Second):
		t.Fatal("process never exited (Done never closed)")
	}
	// Give the reader a moment to drain the trailing output.
	select {
	case <-got:
	case <-time.After(5 * time.Second):
	}
	if !strings.Contains(collected.String(), "hello-from-conpty") {
		t.Errorf("output missing the echoed text, got %q", collected.String())
	}
}