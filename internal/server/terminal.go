// Terminal WebSocket streaming (v4.18 A2).
//
// The web UI's in-browser console (A3, xterm.js) talks to a real process
// through a WebSocket: this endpoint upgrades the connection, starts a captured
// terminal session (termport.StartCaptured — A1's ConPTY-backed process whose
// output Marktrail can read), and pumps bytes both ways:
//
//	process stdout/stderr  ->  websocket  ->  browser terminal
//	browser keystrokes     ->  websocket  ->  process stdin
//
// Design (gorilla/websocket, Context7-verified): one connection owns one
// session. There is no broadcast hub here — each browser tab gets its own
// pseudo-terminal — so the "hub" is a simple session registry keyed by an
// opaque id, which lets a tab reconnect (page refresh) and resume the same
// session instead of spawning a new process. The read pump (process -> socket)
// and the write pump (socket -> process) run as separate goroutines, the
// one-reader/one-writer-per-connection model gorilla documents.
//
// Auth: the browser WebSocket API cannot set custom headers, so the session
// token travels as ?token= (bearer() reads it as a fallback). When login is
// disabled the gate is skipped, matching the rest of the API.
package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"marktrail/internal/projects"
	"marktrail/internal/termport"
)

// wsWriteWait bounds a single websocket write; a stuck tab must never wedge the
// process-output pump. wsPingPeriod/wsPongWait keep the connection alive and
// detect a dead peer (gorilla's documented keepalive pattern).
const (
	wsWriteWait  = 10 * time.Second
	wsPingPeriod = 50 * time.Second
	wsPongWait   = 60 * time.Second
	wsMaxMsgSize = 1 << 20 // 1 MiB — a keystroke burst, not a file upload
)

// orphanGrace is how long a terminal session with zero attached clients is kept
// alive before A5 tears it down (v4.18). A2/A3 deliberately keep sessions alive
// across disconnects so a page refresh can reconnect (resume); this is the
// backstop that reclaims the ones nobody comes back for, so a leaked interactive
// shell does not hold a ConPTY handle and a working directory open forever. Two
// minutes comfortably survives a refresh or a brief tab switch.
const orphanGrace = 2 * time.Minute

// upgrader builds the websocket connections. Localhost-only, so the per-message
// deflate compression and origin checks are left at defaults; the login gate is
// the access control (checked in handleTerminalWS before the upgrade).
var upgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
}

// terminalSession is one live captured terminal plus its registry bookkeeping.
// clients counts the live WebSocket connections attached to this session; the
// session is torn down (A5) only when clients drops to 0 and the orphan grace
// period expires without a reconnect. reaperCh carries the grace-period timer
// so a reconnect can cancel a pending teardown.
type terminalSession struct {
	id       string
	sess     *termport.Session
	clients  int
	reaperCh chan struct{} // closed to cancel a pending orphan teardown (nil once fired)
}

// terminalRegistry holds the live sessions so a tab can reconnect to one it
// already started (keyed by the opaque id handed back on connect).
type terminalRegistry struct {
	mu       sync.Mutex
	sessions map[string]*terminalSession
	nextID   int
	grace    time.Duration // orphan grace period (orphanGrace; shortened in tests)
}

func newTerminalRegistry() *terminalRegistry {
	return &terminalRegistry{sessions: map[string]*terminalSession{}, grace: orphanGrace}
}

// get returns an existing session by id, or nil.
func (r *terminalRegistry) get(id string) *terminalSession {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.sessions[id]
}

// create starts a new captured session at root running command, registers it,
// and returns it with its fresh id. The creating connection counts as the first
// client (clients=1), so the session is not eligible for orphan reaping until
// that connection detaches.
func (r *terminalRegistry) create(root, command string) (*terminalSession, error) {
	sess, err := termport.StartCaptured(root, command)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.nextID++
	id := itoa(r.nextID)
	ts := &terminalSession{id: id, sess: sess, clients: 1}
	r.sessions[id] = ts
	return ts, nil
}

// remove drops a session from the registry (the process is closed by the
// caller, A5 owns the lifecycle teardown). It also cancels any pending orphan
// reaper, so a process-exit removal does not leave a goroutine that wakes up to
// reap an already-gone session.
func (r *terminalRegistry) remove(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if ts, ok := r.sessions[id]; ok && ts.reaperCh != nil {
		close(ts.reaperCh)
		ts.reaperCh = nil
	}
	delete(r.sessions, id)
}

// attach registers another live connection on an existing (resumed) session and
// cancels any pending orphan teardown, so a reconnect during the grace period
// keeps the session alive. It returns the session; the caller has already
// verified it exists (get returned non-nil).
func (r *terminalRegistry) attach(ts *terminalSession) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ts.clients++
	if ts.reaperCh != nil {
		// A reconnect beat the reaper: cancel the pending teardown.
		close(ts.reaperCh)
		ts.reaperCh = nil
	}
}

// detach releases one connection from a session. When the last client leaves it
// schedules an orphan teardown after orphanGrace (A5); a reconnect within the
// grace period cancels it via attach. Safe to call even if the session was
// already removed (the process exited): the decrement is harmless then.
func (r *terminalRegistry) detach(ts *terminalSession) {
	r.mu.Lock()
	ts.clients--
	if ts.clients > 0 {
		r.mu.Unlock()
		return
	}
	// Last client gone: arm the orphan reaper unless one is already pending.
	if ts.reaperCh != nil {
		r.mu.Unlock()
		return
	}
	ch := make(chan struct{})
	ts.reaperCh = ch
	id := ts.id
	r.mu.Unlock()

	go func() {
		select {
		case <-time.After(r.grace):
			r.reap(id, ch)
		case <-ch:
			// A reconnect (attach) cancelled the teardown.
		}
	}()
}

// reap tears down a session that has been orphaned (no clients) for the whole
// grace period, unless a reconnect cancelled it (ch closed) or it was already
// removed (process exited). It kills the process tree so no ConPTY handle or
// working directory is leaked.
func (r *terminalRegistry) reap(id string, ch chan struct{}) {
	r.mu.Lock()
	ts, exists := r.sessions[id]
	if !exists {
		r.mu.Unlock()
		return // already gone (process exited and writePump removed it)
	}
	if ts.clients > 0 {
		r.mu.Unlock()
		return // a client re-attached after the timer fired but before we locked
	}
	// Orphaned for the full grace period: remove and tear down.
	delete(r.sessions, id)
	ts.reaperCh = nil
	sess := ts.sess
	r.mu.Unlock()

	_ = sess.Kill() // close the ConPTY and tree-kill the child (A5)
}

// closeAll tears down every live session (server shutdown). Each session is
// killed (ConPTY closed + process tree terminated) and dropped, so the tray
// process does not leak shells when it quits.
func (r *terminalRegistry) closeAll() {
	r.mu.Lock()
	sessions := make([]*terminalSession, 0, len(r.sessions))
	for id, ts := range r.sessions {
		sessions = append(sessions, ts)
		delete(r.sessions, id)
		// Cancel any pending orphan reaper so it does not fire after shutdown.
		if ts.reaperCh != nil {
			close(ts.reaperCh)
			ts.reaperCh = nil
		}
	}
	r.mu.Unlock()
	for _, ts := range sessions {
		_ = ts.sess.Kill()
	}
}

// handleTerminalWS is the /api/terminal/ws endpoint (v4.18 A2). Query params:
//
//	root      the project directory to run in (required for a new session)
//	project   a registered project name (resolved to its root; wins over root="")
//	command   the command line to run (default: an interactive shell)
//	session   an existing session id to resume (reconnect after a refresh)
//	token     the session token (browser WS cannot set headers)
//
// It upgrades to a websocket, starts (or resumes) a captured terminal session,
// and pumps output both ways until the connection or the process ends.
func (s *Server) handleTerminalWS(w http.ResponseWriter, r *http.Request) {
	// Auth: same gate as the rest of the API. When login is disabled the token
	// is not required; otherwise ?token= (or a header) must name a live session.
	if !s.settings.LoginDisabled {
		s.mu.Lock()
		_, ok := s.sessions[bearer(r)]
		s.mu.Unlock()
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "login required"})
			return
		}
	}

	// Resolve the working directory: ?project= through the registry, else ?root=.
	// This is only needed to START a new session; resuming an existing one
	// (?session=) reuses the directory the process was already spawned in.
	resumeID := r.URL.Query().Get("session")
	root := r.URL.Query().Get("root")
	if name := r.URL.Query().Get("project"); name != "" {
		rr, err := resolveProjectRoot(name)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		root = rr
	}
	if root == "" && resumeID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "root or project is required"})
		return
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return // upgrade failed; the error is already written by Upgrade
	}
	defer conn.Close() //nolint:errcheck

	// Resume an existing session (?session=) or start a fresh one.
	var ts *terminalSession
	if resumeID != "" {
		ts = s.terms.get(resumeID)
		if ts == nil {
			writeWSSessionGone(conn)
			return
		}
		// A5: this connection is an additional client on the resumed session.
		// attach() also cancels any pending orphan teardown, so a reconnect
		// during the grace period keeps the session alive.
		s.terms.attach(ts)
	} else {
		command := r.URL.Query().Get("command")
		if command == "" {
			command = termport.ShellCommand(root)
		}
		var err error
		ts, err = s.terms.create(root, command)
		if err != nil {
			writeWSError(conn, err.Error())
			return
		}
	}
	// A5: release this connection when it ends (browser disconnect, process
	// exit, or server shutdown). When the last client leaves, detach schedules
	// the orphan teardown after the grace period; a reconnect within that window
	// cancels it. Safe even if the session was already removed (process exited).
	defer s.terms.detach(ts)

	// Tell the client which session id it is on, so a refresh can reconnect to
	// the same process instead of spawning a new one.
	writeWSJSON(conn, map[string]string{"type": "session", "id": ts.id, "pid": itoa(ts.sess.PID())})

	// Two pumps, gorilla's one-reader/one-writer model:
	//   readPump  — browser keystrokes -> process stdin
	//   writePump — process stdout/stderr -> browser, plus keepalive pings
	done := make(chan struct{})
	go s.terminalReadPump(conn, ts, done)
	s.terminalWritePump(conn, ts, done)
}

// terminalReadPump reads messages from the browser and forwards them to the
// process stdin. A close/control message ends the connection. It also handles
// resize messages ({"type":"resize","cols":N,"rows":N}) so the pseudo-console
// matches the viewer.
func (s *Server) terminalReadPump(conn *websocket.Conn, ts *terminalSession, done chan struct{}) {
	defer close(done)
	conn.SetReadLimit(wsMaxMsgSize)
	_ = conn.SetReadDeadline(time.Now().Add(wsPongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(wsPongWait))
	})
	for {
		msgType, data, err := conn.ReadMessage()
		if err != nil {
			return // connection closed or errored
		}
		if msgType == websocket.CloseMessage {
			return
		}
		// Text frames are control JSON (resize); binary frames are keystrokes
		// forwarded straight to the process stdin.
		if msgType == websocket.BinaryMessage {
			if _, werr := ts.sess.Write(data); werr != nil {
				return
			}
			continue
		}
		// Text: a resize control message. (Keystrokes the terminal sends as text
		// are also accepted and forwarded — xterm.js can send either.)
		if isResizeMsg(data) {
			if cols, rows, ok := parseResize(data); ok {
				_ = ts.sess.Resize(cols, rows)
			}
			continue
		}
		if _, werr := ts.sess.Write(data); werr != nil {
			return
		}
	}
}

// terminalWritePump streams the process output to the browser and sends periodic
// pings. It exits when the process ends (the output reader hits EOF) or the
// read pump signalled the connection is gone.
func (s *Server) terminalWritePump(conn *websocket.Conn, ts *terminalSession, done <-chan struct{}) {
	ticker := time.NewTicker(wsPingPeriod)
	defer ticker.Stop()
	_ = conn.SetWriteDeadline(time.Now().Add(wsWriteWait))

	out := ts.sess.Output()
	defer out.Close() //nolint:errcheck

	buf := make([]byte, 4096)
	for {
		select {
		case <-done:
			return // read pump ended (browser disconnected)
		case <-ts.sess.Done():
			// Process exited: drain any trailing output, then tell the client.
			for {
				n, rerr := out.Read(buf)
				if n > 0 {
					_ = conn.WriteMessage(websocket.BinaryMessage, append([]byte(nil), buf[:n]...))
				}
				if rerr != nil {
					writeWSJSON(conn, map[string]string{"type": "exit", "pid": itoa(ts.sess.PID())})
					s.terms.remove(ts.id)
					return
				}
			}
		default:
			n, err := out.Read(buf)
			if n > 0 {
				_ = conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
				if werr := conn.WriteMessage(websocket.BinaryMessage, append([]byte(nil), buf[:n]...)); werr != nil {
					return // browser gone
				}
			}
			if err != nil {
				// EOF: the process ended (or the console closed). Signal and exit.
				writeWSJSON(conn, map[string]string{"type": "exit", "pid": itoa(ts.sess.PID())})
				s.terms.remove(ts.id)
				return
			}
		}
		// Drain the keepalive ticker without blocking the output read.
		select {
		case <-ticker.C:
			_ = conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
			if pongErr := conn.WriteMessage(websocket.PingMessage, nil); pongErr != nil {
				return
			}
		default:
		}
	}
}

// writeWSSessionGone tells a reconnecting client its session no longer exists.
func writeWSSessionGone(conn *websocket.Conn) {
	writeWSJSON(conn, map[string]string{"type": "error", "error": "session not found (start a new one)"})
}

// writeWSError reports a spawn/setup failure to the client before closing.
func writeWSError(conn *websocket.Conn, msg string) {
	writeWSJSON(conn, map[string]string{"type": "error", "error": msg})
}

// writeWSJSON sends a small control frame as JSON text.
func writeWSJSON(conn *websocket.Conn, v interface{}) {
	_ = conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
	_ = conn.WriteJSON(v)
}

// itoa is a tiny int->string helper (avoids pulling strconv into the hot pump
// path for the few ids/pids rendered here).
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// resolveProjectRoot maps a registered project name to its root (the same
// lookup /api/state and /api/action use).
func resolveProjectRoot(name string) (string, error) {
	return projects.Resolve(name)
}

// isResizeMsg reports whether a text frame is a resize control message
// ({"type":"resize",...}) rather than keystrokes.
func isResizeMsg(data []byte) bool {
	return len(data) > 0 && data[0] == '{' && bytes.Contains(data, []byte(`"resize"`))
}

// parseResize extracts cols/rows from a resize control message.
func parseResize(data []byte) (cols, rows int, ok bool) {
	var m struct {
		Type string `json:"type"`
		Cols int    `json:"cols"`
		Rows int    `json:"rows"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return 0, 0, false
	}
	if m.Type != "resize" || m.Cols <= 0 || m.Rows <= 0 {
		return 0, 0, false
	}
	return m.Cols, m.Rows, true
}