package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"marktrail/internal/appsettings"
	"marktrail/internal/engine"
	"marktrail/internal/types"
)

// readConsoleLine reads the next console log frame ({level,text}) from a console
// WS client, with a deadline.
func readConsoleLine(t *testing.T, conn *websocket.Conn) consoleLine {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read console line: %v", err)
	}
	var line consoleLine
	if err := json.Unmarshal(data, &line); err != nil {
		t.Fatalf("decode console line %q: %v", string(data), err)
	}
	return line
}

// dialConsoleWS opens a console WS client against the test server, logging in
// first to obtain a token (the browser WS sends it via ?token=).
func dialConsoleWS(t *testing.T, srv *Server, httpBase string, needLogin bool) *websocket.Conn {
	t.Helper()
	token := ""
	if needLogin {
		body, _ := json.Marshal(map[string]string{"password": "test-pass"})
		resp, err := http.Post(httpBase+"/api/login", "application/json", strings.NewReader(string(body)))
		if err != nil {
			t.Fatalf("login: %v", err)
		}
		defer resp.Body.Close()
		var login map[string]string
		json.NewDecoder(resp.Body).Decode(&login)
		token = login["token"]
	}
	_, base := startWSServer(t, srv)
	url := base + "/api/console/ws"
	if token != "" {
		url += "?token=" + token
	}
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		t.Fatalf("dial console: %v", err)
	}
	return conn
}

// TestConsoleWSAuthRejected: with login enabled, a console WS request without a
// valid token is refused before the upgrade (401, never a 101).
func TestConsoleWSAuthRejected(t *testing.T) {
	srv := newTestServer(t) // login enabled
	_, base := startWSServer(t, srv)
	_, resp, err := websocket.DefaultDialer.Dial(base+"/api/console/ws", nil)
	if err == nil {
		t.Fatal("expected handshake to fail without a token, got success")
	}
	if resp != nil && resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", resp.StatusCode)
	}
}

// TestConsoleHubBroadcast verifies the hub fans an emitted line out to a
// connected console client, and that emitActionStart / emitActionResult produce
// the expected level + text.
func TestConsoleHubBroadcast(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MARKTRAIL_HOME", home)

	srv := New(&appsettings.Settings{LoginDisabled: true})
	conn := dialConsoleWS(t, srv, "", false)
	defer conn.Close()

	// Give the register/writePump goroutine a moment to subscribe.
	time.Sleep(100 * time.Millisecond)

	srv.emitConsole("info", "hello console")
	line := readConsoleLine(t, conn)
	if line.Level != "info" || line.Text != "hello console" {
		t.Errorf("got %+v, want {info, hello console}", line)
	}

	srv.emitActionStart("verify", "CHG-001")
	line = readConsoleLine(t, conn)
	if line.Level != "info" || !strings.Contains(line.Text, "verify") || !strings.Contains(line.Text, "CHG-001") {
		t.Errorf("start line = %+v, want info containing verify+CHG-001", line)
	}

	// A successful verify result prints one line per check, then a complete line.
	vr := &engine.VerifyResult{
		AllPassed: true,
		Results: []types.CheckResult{
			{ID: "build", Name: "build", Command: "go build ./...", Status: "passed", DurationMs: 2453},
			{ID: "test", Name: "test", Command: "go test ./...", Status: "failed", DurationMs: 100, Output: "=== RUN   TestX\n--- FAIL: TestX\nboom\n"},
		},
	}
	srv.emitActionResult("verify", vr, nil)
	// Expect: [PASS] build, [FAIL] test, the failure output tail (3 lines incl.
	// "boom"), then a "complete" line. Read until "complete" arrives.
	var seen []string
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		l := readConsoleLine(t, conn)
		seen = append(seen, l.Level+": "+l.Text)
		if strings.Contains(l.Text, "complete") {
			break
		}
	}
	joined := strings.Join(seen, "\n")
	if !strings.Contains(joined, "[PASS] build") {
		t.Errorf("missing [PASS] build line in:\n%s", joined)
	}
	if !strings.Contains(joined, "[FAIL] test") {
		t.Errorf("missing [FAIL] test line in:\n%s", joined)
	}
	if !strings.Contains(joined, "boom") {
		t.Errorf("missing failure output tail (boom) in:\n%s", joined)
	}
	if !strings.Contains(joined, "verify complete") {
		t.Errorf("missing verify complete line in:\n%s", joined)
	}
}

// TestConsoleHubMultipleClients verifies a broadcast reaches more than one
// connected console (the hub is many-to-many, unlike the one-session terminal).
func TestConsoleHubMultipleClients(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MARKTRAIL_HOME", home)

	srv := New(&appsettings.Settings{LoginDisabled: true})
	c1 := dialConsoleWS(t, srv, "", false)
	defer c1.Close()
	c2 := dialConsoleWS(t, srv, "", false)
	defer c2.Close()
	time.Sleep(100 * time.Millisecond)

	srv.emitConsole("ok", "fan-out test")
	for _, c := range []*websocket.Conn{c1, c2} {
		line := readConsoleLine(t, c)
		if line.Text != "fan-out test" {
			t.Errorf("client got %+v, want fan-out test", line)
		}
	}
}

// TestEmitActionResultError verifies a failed action emits an err line.
func TestEmitActionResultError(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MARKTRAIL_HOME", home)

	srv := New(&appsettings.Settings{LoginDisabled: true})
	conn := dialConsoleWS(t, srv, "", false)
	defer conn.Close()
	time.Sleep(100 * time.Millisecond)

	srv.emitActionResult("submit", nil, errTest{"nope"})
	line := readConsoleLine(t, conn)
	if line.Level != "err" || !strings.Contains(line.Text, "submit failed") || !strings.Contains(line.Text, "nope") {
		t.Errorf("got %+v, want err line about submit failed: nope", line)
	}
}

// errTest is a minimal error for the emission test.
type errTest struct{ msg string }

func (e errTest) Error() string { return e.msg }