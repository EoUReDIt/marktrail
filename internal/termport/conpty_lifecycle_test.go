//go:build windows

package termport

import (
	"testing"
	"time"
)

// TestSessionKillTree verifies A5's teardown primitive: Kill must terminate the
// child process tree (the ConPTY-spawned cmd.exe AND any inner command it
// started) and close the session so reads return EOF. A captured session runs
// `cmd.exe /c <command>`, so killing only the outer PID would orphan the inner
// process; Kill tree-kills.
func TestSessionKillTree(t *testing.T) {
	dir := t.TempDir()
	// A long-running command whose inner process must not survive Kill.
	s, err := StartCaptured(dir, "ping -n 30 127.0.0.1 >nul")
	if err != nil {
		t.Fatalf("StartCaptured: %v", err)
	}
	pid := s.PID()
	if pid == 0 {
		t.Fatal("expected a non-zero pid")
	}
	// The process must still be running before Kill.
	select {
	case <-s.Done():
		t.Fatal("process exited before Kill was called")
	case <-time.After(500 * time.Millisecond):
	}

	if err := s.Kill(); err != nil {
		t.Fatalf("Kill: %v", err)
	}

	// After Kill the session is closed: Done closes (the reaper unblocks once
	// the process tree is gone) and a read returns EOF rather than hanging.
	select {
	case <-s.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("Done never closed after Kill")
	}
	r := s.Output()
	buf := make([]byte, 64)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = r.Read(buf) // must return (EOF), not block forever
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("read after Kill blocked (session not torn down)")
	}

	// Kill is idempotent: a second call must not panic or error.
	if err := s.Kill(); err != nil {
		t.Errorf("second Kill = %v, want nil (idempotent)", err)
	}
}

// TestSessionCloseIdempotent verifies Close is safe to call repeatedly (the
// registry reaper and an explicit teardown may both run).
func TestSessionCloseIdempotent(t *testing.T) {
	dir := t.TempDir()
	s, err := StartCaptured(dir, "echo close-idempotent")
	if err != nil {
		t.Fatalf("StartCaptured: %v", err)
	}
	for i := 0; i < 3; i++ {
		if err := s.Close(); err != nil {
			t.Fatalf("Close #%d = %v, want nil", i+1, err)
		}
	}
	select {
	case <-s.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("Done never closed after Close")
	}
}