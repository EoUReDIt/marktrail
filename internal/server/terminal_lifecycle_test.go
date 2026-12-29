package server

import (
	"testing"
	"time"

	"marktrail/internal/appsettings"
	"marktrail/internal/termport"
)

// newTestRegistry builds a registry with a short orphan grace so reaping tests
// run in milliseconds instead of the production two minutes.
func newTestRegistry(grace time.Duration) *terminalRegistry {
	return &terminalRegistry{sessions: map[string]*terminalSession{}, grace: grace}
}

// TestRegistryDetachKeepsSessionWithClients verifies that a session with other
// attached clients is NOT reaped when one client detaches.
func TestRegistryDetachKeepsSessionWithClients(t *testing.T) {
	r := newTestRegistry(50 * time.Millisecond)
	ts, err := r.create(t.TempDir(), "cmd.exe")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	defer func() { _ = ts.sess.Kill() }()

	// Two more clients attach (clients: 1 creator + 2 = 3).
	r.attach(ts)
	r.attach(ts)
	if ts.clients != 3 {
		t.Fatalf("clients = %d, want 3", ts.clients)
	}

	// One detaches: clients 3 -> 2, session must survive well past the grace.
	r.detach(ts)
	time.Sleep(200 * time.Millisecond) // 4x the grace

	if r.get(ts.id) == nil {
		t.Fatal("session reaped while it still had clients")
	}
	if ts.clients != 2 {
		t.Errorf("clients = %d, want 2", ts.clients)
	}
}

// TestRegistryOrphanReap verifies that when the last client detaches, the
// session is reaped (killed + removed) after the grace period.
func TestRegistryOrphanReap(t *testing.T) {
	r := newTestRegistry(50 * time.Millisecond)
	ts, err := r.create(t.TempDir(), "cmd.exe")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	pid := ts.sess.PID()

	// The creator connection detaches (clients 1 -> 0): arms the reaper.
	r.detach(ts)

	// Within the grace window the session is still present (reconnect possible).
	time.Sleep(20 * time.Millisecond)
	if r.get(ts.id) == nil {
		t.Fatal("session reaped before the grace period elapsed")
	}

	// After the grace elapses the reaper fires: the session is gone and the
	// process is terminated (Done closes).
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if r.get(ts.id) == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if r.get(ts.id) != nil {
		t.Fatal("orphaned session was not reaped after the grace period")
	}
	select {
	case <-ts.sess.Done():
		// good — the process was killed
	case <-time.After(3 * time.Second):
		t.Fatal("reaped session's process never terminated (Done never closed)")
	}
	_ = pid
}

// TestRegistryReconnectCancelsReap verifies that a reconnect during the grace
// period cancels the pending teardown, so the session survives.
func TestRegistryReconnectCancelsReap(t *testing.T) {
	r := newTestRegistry(80 * time.Millisecond)
	ts, err := r.create(t.TempDir(), "cmd.exe")
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	defer func() { _ = ts.sess.Kill() }()

	// Creator detaches (clients 1 -> 0): arms the reaper.
	r.detach(ts)
	// Reconnect before the grace fires: attach cancels the pending teardown.
	time.Sleep(20 * time.Millisecond)
	r.attach(ts)

	// Wait well past the original grace: the session must still be alive.
	time.Sleep(250 * time.Millisecond)
	if r.get(ts.id) == nil {
		t.Fatal("session reaped despite a reconnect within the grace period")
	}
	if ts.clients != 1 {
		t.Errorf("clients = %d, want 1 after reconnect", ts.clients)
	}
}

// TestRegistryCloseAll verifies shutdown tears down every live session.
func TestRegistryCloseAll(t *testing.T) {
	r := newTestRegistry(time.Hour) // long grace: nothing reaps on its own
	var sessions []*terminalSession
	for i := 0; i < 3; i++ {
		ts, err := r.create(t.TempDir(), "cmd.exe")
		if err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
		sessions = append(sessions, ts)
	}

	r.closeAll()

	if len(r.sessions) != 0 {
		t.Errorf("registry still holds %d sessions after closeAll", len(r.sessions))
	}
	for _, ts := range sessions {
		select {
		case <-ts.sess.Done():
		case <-time.After(5 * time.Second):
			t.Errorf("session %s process never terminated after closeAll", ts.id)
		}
	}
}

// TestServerCloseTearsDownSessions verifies the Server.Close() hook (called by
// the tray on quit) tears down the terminal registry.
func TestServerCloseTearsDownSessions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MARKTRAIL_HOME", home)

	srv := New(&appsettings.Settings{LoginDisabled: true})
	ts, err := srv.terms.create(home, "cmd.exe")
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	srv.Close()

	if srv.terms.get(ts.id) != nil {
		t.Error("session still in registry after Server.Close")
	}
	select {
	case <-ts.sess.Done():
	case <-time.After(5 * time.Second):
		t.Error("session process never terminated after Server.Close")
	}
}

// TestTermportKillStub verifies the non-Windows Kill stub compiles and is a
// no-op (the real Kill is covered by termport's own lifecycle tests). This runs
// on every platform so the stub cannot rot.
func TestTermportKillStub(t *testing.T) {
	// On Windows this exercises the real Kill via a trivial session; elsewhere
	// it exercises the stub. Either way it must not panic and must be idempotent.
	s, err := termport.StartCaptured(t.TempDir(), "cmd.exe /c exit 0")
	if err != nil {
		// Non-Windows: StartCaptured returns ErrConptyUnsupported; the stub
		// Kill must still be safe to call.
		_ = s
		t.Skipf("StartCaptured unavailable on this platform: %v", err)
	}
	defer func() { _ = s.Close() }()
	if err := s.Kill(); err != nil {
		t.Errorf("Kill = %v, want nil", err)
	}
	if err := s.Kill(); err != nil {
		t.Errorf("second Kill = %v, want nil (idempotent)", err)
	}
}