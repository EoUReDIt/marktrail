package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"marktrail/internal/appsettings"
	"marktrail/internal/projects"
)

// startWSServer boots the server on a real (loopback) listener so the HTTP
// upgrade can hijack the connection — httptest.NewRecorder cannot. It returns
// both the http:// base (for the login POST) and the ws:// base (for the
// WebSocket dial), since the two schemes share one listener.
func startWSServer(t *testing.T, srv *Server) (httpBase, wsBase string) {
	t.Helper()
	ts := httptest.NewServer(srv.muxForTest())
	t.Cleanup(ts.Close)
	return ts.URL, "ws" + strings.TrimPrefix(ts.URL, "http")
}

// muxForTest exposes the route table for the in-process test server. It mirrors
// ListenAndServe's routing without binding a port or opening the tray.
func (s *Server) muxForTest() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/login", s.handleLogin)
	mux.HandleFunc("/api/state", s.requireAuth(s.handleState))
	mux.HandleFunc("/api/action", s.requireAuth(s.handleAction))
	mux.HandleFunc("/api/terminal/ws", s.handleTerminalWS)
	mux.HandleFunc("/api/console/ws", s.handleConsoleWS)
	mux.Handle("/static/", http.StripPrefix("/static/", http.HandlerFunc(handleStatic)))
	mux.HandleFunc("/api/logout", s.handleLogout)
	mux.HandleFunc("/", s.handleIndex)
	return mux
}

// readControlMsg reads the next JSON control frame, skipping binary output
// frames (the process's stdout/stderr). Returns the decoded map.
func readControlMsg(t *testing.T, conn *websocket.Conn) map[string]string {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	for {
		msgType, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("read control message: %v", err)
		}
		if msgType != websocket.TextMessage {
			continue // skip binary output frames until a control frame arrives
		}
		var m map[string]string
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatalf("decode control frame %q: %v", string(data), err)
		}
		return m
	}
}

// terminateTestSession deterministically tears down a captured session spawned
// by a test: it closes the ConPTY, then terminates the child process by PID so
// the working directory is released even if the ConPTY-close exit lags under
// load. Without this, t.TempDir() removal can race the lingering cmd.exe and
// fail the test even though the test logic passed. (Production orphan-session
// cleanup is A5 / CHG-045's job.)
func terminateTestSession(ts *terminalSession) {
	if ts == nil || ts.sess == nil {
		return
	}
	pid := ts.sess.PID()
	_ = ts.sess.Close()
	// Terminate the child directly: closing the ConPTY usually ends it, but the
	// exit is asynchronous and can take longer than the test budget under load.
	if pid > 0 {
		terminateProcessByPID(pid)
	}
	select {
	case <-ts.sess.Done():
	case <-time.After(5 * time.Second):
	}
}

// terminateProcessByPID terminates a process and its children by PID. A
// captured session runs `cmd.exe /c <command>`, so the ConPTY-spawned PID is the
// outer cmd.exe; killing only that orphans the inner command process (which
// still holds the working directory and blocks TempDir removal). On Windows we
// use `taskkill /T /F` to take the whole tree; elsewhere a single-process kill
// is the best available fallback. Best effort throughout.
func terminateProcessByPID(pid int) {
	if pid <= 0 {
		return
	}
	if runtime.GOOS == "windows" {
		cmd := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid))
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

// TestTerminalWSAuthRejected covers the login gate: with login enabled, a
// request without a valid token is refused before the upgrade (401, never a 101).
func TestTerminalWSAuthRejected(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MARKTRAIL_HOME", home)

	srv := newTestServer(t) // login enabled, password "test-pass"
	_, base := startWSServer(t, srv)

	// No token -> the handler writes 401 before upgrading, so the client sees a
	// failed handshake (not a 101 Switching Protocols).
	_, resp, err := websocket.DefaultDialer.Dial(base+"/api/terminal/ws?root="+home, nil)
	if err == nil {
		t.Fatal("expected handshake to fail without a token, got success")
	}
	if resp != nil && resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401", resp.StatusCode)
	}
}

// TestTerminalWSSessionLifecycle is the end-to-end A2 test: connect with a
// token, receive the {type:session} frame carrying an id + pid, send a
// keystroke (a command + Enter) to the captured shell, and observe process
// output streamed back as binary frames. It proves the whole pump path:
// upgrade -> StartCaptured -> writePump (output->socket) -> readPump (input->stdin).
func TestTerminalWSSessionLifecycle(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MARKTRAIL_HOME", home)

	// Register the temp dir so ?project= resolves through the registry, exactly
	// as the UI does.
	reg := &projects.Registry{Version: 1, Projects: []projects.Entry{{Name: "wsterm", Root: home}}}
	if err := projects.Save(reg); err != nil {
		t.Fatal(err)
	}

	srv := newTestServer(t)
	httpBase, base := startWSServer(t, srv)

	// Log in to obtain a token (browser WS sends it via ?token=).
	body, _ := json.Marshal(map[string]string{"password": "test-pass"})
	resp, err := http.Post(httpBase+"/api/login", "application/json", strings.NewReader(string(body)))
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	defer resp.Body.Close()
	var login map[string]string
	json.NewDecoder(resp.Body).Decode(&login)
	token := login["token"]
	if token == "" {
		t.Fatal("login returned no token")
	}

	// Connect to a persistent interactive shell (cmd.exe). We type the markers
	// in as keystrokes rather than passing a one-shot command, so the same live
	// process exercises both the output-streaming and keystroke-delivery paths.
	connURL := base + "/api/terminal/ws?project=wsterm&token=" + token +
		"&command=" + url.QueryEscape("cmd.exe")
	conn, _, err := websocket.DefaultDialer.Dial(connURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	// First frame: the session handshake with an id and pid.
	hello := readControlMsg(t, conn)
	if hello["type"] != "session" {
		t.Fatalf("first frame = %+v, want type=session", hello)
	}
	if hello["id"] == "" {
		t.Errorf("session id empty: %+v", hello)
	}
	if hello["pid"] == "" || hello["pid"] == "0" {
		t.Errorf("session pid looks invalid: %+v", hello)
	}

	// Tear the session down when the test ends. A2 keeps sessions alive across
	// disconnects (so a refresh can reconnect), which means an abandoned
	// interactive shell would outlive the test and hold its working directory
	// open; closing it here keeps TempDir cleanup clean. Orphan-session cleanup
	// for real use is A5's responsibility (CHG-045).
	t.Cleanup(func() {
		if ts := srv.terms.get(hello["id"]); ts != nil {
			terminateTestSession(ts)
			srv.terms.remove(hello["id"])
		}
	})

	// Give the shell a moment to print its prompt, then type a marker command.
	// This exercises the readPump path (browser keystrokes -> process stdin);
	// the echoed output comes back through the writePump (process stdout ->
	// socket), proving both directions of the pump in one round trip.
	if err := conn.WriteMessage(websocket.BinaryMessage, []byte("echo A2MARKER\r")); err != nil {
		t.Fatalf("write keystroke: %v", err)
	}

	// Read frames until we see the marker in the process output. (The
	// {type:exit} frame is delivered when the session is torn down — A5 owns
	// process lifecycle — so this test does not block on it.)
	deadline := time.Now().Add(10 * time.Second)
	var sawMarker bool
	var outBuf strings.Builder
	for time.Now().Before(deadline) && !sawMarker {
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		msgType, data, err := conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err) {
				break
			}
			continue
		}
		if msgType == websocket.BinaryMessage {
			outBuf.Write(data)
			if strings.Contains(outBuf.String(), "A2MARKER") {
				sawMarker = true
			}
		}
	}
	if !sawMarker {
		t.Errorf("expected process output to contain A2MARKER, got %q", outBuf.String())
	}
}

// TestTerminalWSResumeSession verifies the reconnect path: a client that passes
// an existing ?session= id resumes the same captured process instead of spawning
// a new one, and an unknown id gets an error frame.
func TestTerminalWSResumeSession(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MARKTRAIL_HOME", home)

	srv := newTestServer(t)
	httpBase, base := startWSServer(t, srv)

	body, _ := json.Marshal(map[string]string{"password": "test-pass"})
	resp, err := http.Post(httpBase+"/api/login", "application/json", strings.NewReader(string(body)))
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	defer resp.Body.Close()
	var login map[string]string
	json.NewDecoder(resp.Body).Decode(&login)
	token := login["token"]

	// Start a long-lived session and capture its id.
	conn, _, err := websocket.DefaultDialer.Dial(
		base+"/api/terminal/ws?root="+home+"&token="+token+"&command=cmd.exe", nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	hello := readControlMsg(t, conn)
	sid := hello["id"]
	conn.Close()

	if sid == "" {
		t.Fatal("no session id in handshake")
	}
	// Close the spawned shell at test end so its working directory is free for
	// TempDir cleanup (orphan-session cleanup in real use is A5 / CHG-045).
	// Closing the ConPTY ends the child, but the exit is asynchronous and can lag
	// under load, so terminate by PID and wait for Done() before the test returns
	// or TempDir removal races the lingering cmd.exe.
	t.Cleanup(func() {
		if ts := srv.terms.get(sid); ts != nil {
			terminateTestSession(ts)
			srv.terms.remove(sid)
		}
	})

	// Resume the same id: the handshake must report the SAME id (and pid).
	conn2, _, err := websocket.DefaultDialer.Dial(
		base+"/api/terminal/ws?session="+sid+"&token="+token, nil)
	if err != nil {
		t.Fatalf("resume dial: %v", err)
	}
	defer conn2.Close()
	hello2 := readControlMsg(t, conn2)
	if hello2["type"] != "session" || hello2["id"] != sid {
		t.Errorf("resume handshake = %+v, want id=%s", hello2, sid)
	}

	// An unknown session id yields an error frame, not a session frame.
	conn3, _, err := websocket.DefaultDialer.Dial(
		base+"/api/terminal/ws?session=nope-999&token="+token, nil)
	if err != nil {
		t.Fatalf("dial unknown: %v", err)
	}
	defer conn3.Close()
	missing := readControlMsg(t, conn3)
	if missing["type"] != "error" {
		t.Errorf("unknown session = %+v, want type=error", missing)
	}
}

// TestTerminalWSRequiresRoot covers the 400 path: no root and no project.
func TestTerminalWSRequiresRoot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MARKTRAIL_HOME", home)

	srv := New(&appsettings.Settings{LoginDisabled: true})
	_, base := startWSServer(t, srv)

	_, resp, err := websocket.DefaultDialer.Dial(base+"/api/terminal/ws", nil)
	if err == nil {
		t.Fatal("expected failure with no root, got success")
	}
	if resp != nil && resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
}

// TestStaticAssetsServed verifies the vendored xterm.js bundles are embedded in
// the binary and served at /static/* with the correct content types and the
// expected UMD globals — i.e. the single-binary rule holds (no runtime fetch).
func TestStaticAssetsServed(t *testing.T) {
	srv := New(&appsettings.Settings{LoginDisabled: true})
	httpBase, _ := startWSServer(t, srv)

	cases := []struct {
		path        string
		contentType string
		marker      string // a substring that must appear in the bundle
	}{
		{"/static/xterm.js", "text/javascript", "Terminal"},
		{"/static/xterm.css", "text/css", ".xterm"},
		{"/static/addon-attach.js", "text/javascript", "AttachAddon"},
		{"/static/addon-fit.js", "text/javascript", "FitAddon"},
	}
	for _, c := range cases {
		resp, err := http.Get(httpBase + c.path)
		if err != nil {
			t.Fatalf("GET %s: %v", c.path, err)
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			t.Errorf("GET %s: status = %d, want 200", c.path, resp.StatusCode)
			continue
		}
		// Content-Type must carry the right base type (Go may append a charset).
		if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, c.contentType) {
			t.Errorf("GET %s: Content-Type = %q, want it to contain %q", c.path, ct, c.contentType)
		}
		// The bundle must contain its UMD global / a known token.
		buf := new(strings.Builder)
		size := copyStream(buf, resp.Body)
		resp.Body.Close()
		if size == 0 {
			t.Errorf("GET %s: empty body", c.path)
			continue
		}
		if !strings.Contains(buf.String(), c.marker) {
			t.Errorf("GET %s: body missing marker %q", c.path, c.marker)
		}
	}

	// An unknown static path is a 404, not a panic or a directory listing.
	resp, err := http.Get(httpBase + "/static/nope.js")
	if err != nil {
		t.Fatalf("GET missing: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("GET /static/nope.js: status = %d, want 404", resp.StatusCode)
	}
}

// copyStream drains r into buf and returns the number of bytes copied.
func copyStream(buf *strings.Builder, r interface{ Read([]byte) (int, error) }) int64 {
	var n int64
	b := make([]byte, 32*1024)
	for {
		k, err := r.Read(b)
		if k > 0 {
			buf.Write(b[:k])
			n += int64(k)
		}
		if err != nil {
			return n
		}
	}
}