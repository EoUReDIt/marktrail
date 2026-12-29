// Console log streaming (v4.18 A4).
//
// When the user clicks a lifecycle button (sync / verify / submit / land / …),
// the web UI shows what is happening in the console drawer instead of a
// fire-and-forget toast. This file is the server side of that: a small broadcast
// hub plus a /api/console/ws endpoint that the UI subscribes to. As an action
// runs, the server emits log lines (a "running…" line, one line per check for
// verify/review, then a done or error line) and broadcasts them to every
// connected console client.
//
// Why a hub here but not in A2: the terminal endpoint (A2) is one-connection-
// owns-one-session (each tab gets its own pseudo-terminal), so it has no
// broadcast. The console log is the opposite — many UI tabs want to watch the
// same action output — so this is the classic gorilla "hub" (a set of subscriber
// channels fanning out one message). One writer per connection is still respected:
// each client has its own send channel and its own write loop.
//
// Auth: the browser WebSocket API cannot set custom headers, so the session token
// travels as ?token= (bearer() reads it as a fallback), exactly like A2.
package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"marktrail/internal/engine"
)

// consoleHub fans action log lines out to every connected console client.
type consoleHub struct {
	mu   sync.Mutex
	clients map[*consoleClient]struct{}
}

// consoleClient is one subscribed websocket connection. send is buffered so a
// slow tab can never block the action that is producing the log lines; if the
// buffer fills the client is dropped (its output is best-effort).
type consoleClient struct {
	hub  *consoleHub
	conn *websocket.Conn
	send chan []byte
}

func newConsoleHub() *consoleHub {
	return &consoleHub{clients: map[*consoleClient]struct{}{}}
}

// register adds a client and starts its write pump.
func (h *consoleHub) register(c *consoleClient) {
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
	go c.writePump()
}

// unregister removes a client and closes its send channel.
func (h *consoleHub) unregister(c *consoleClient) {
	h.mu.Lock()
	if _, ok := h.clients[c]; ok {
		delete(h.clients, c)
		close(c.send)
	}
	h.mu.Unlock()
}

// broadcast queues msg for every client. It never blocks the caller: a client
// whose buffer is full is skipped (its write pump will drop it on the next send).
func (h *consoleHub) broadcast(msg []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		select {
		case c.send <- msg:
		default:
			// Buffer full — this tab is not keeping up; drop this line for it.
		}
	}
}

// writePump drains a client's send channel onto its socket, one write at a time
// (gorilla's one-writer-per-connection rule).
func (c *consoleClient) writePump() {
	ticker := time.NewTicker(wsPingPeriod)
	defer func() {
		ticker.Stop()
		c.conn.Close() //nolint:errcheck
	}()
	for msg := range c.send {
		_ = c.conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
		if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
			return
		}
	}
}

// handleConsoleWS is the /api/console/ws endpoint (v4.18 A4). The UI opens one
// of these per tab and renders every line it receives into the console drawer.
func (s *Server) handleConsoleWS(w http.ResponseWriter, r *http.Request) {
	// Same gate as the rest of the API (token via ?token= for browser WS).
	if !s.settings.LoginDisabled {
		s.mu.Lock()
		_, ok := s.sessions[bearer(r)]
		s.mu.Unlock()
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "login required"})
			return
		}
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return // Upgrade already wrote the error
	}

	c := &consoleClient{hub: s.console, conn: conn, send: make(chan []byte, 64)}
	s.console.register(c)

	// Read pump: we do not expect input from the console client, but we must read
	// to service pong frames (keepalive) and to detect disconnect. A close or a
	// read error unregisters the client.
	conn.SetReadLimit(wsMaxMsgSize)
	_ = conn.SetReadDeadline(time.Now().Add(wsPongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(wsPongWait))
	})
	go func() {
		defer s.console.unregister(c)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()
}

// consoleLine is one log line pushed to the console. Level is "info", "ok",
// "warn", or "err" so the UI can colour it; the rest is plain text.
type consoleLine struct {
	Level string `json:"level"`
	Text  string `json:"text"`
}

// emitConsole pushes a formatted console line to every subscriber. It is a
// no-op when no console is connected, so action handlers can call it freely.
func (s *Server) emitConsole(level, text string) {
	if s.console == nil {
		return
	}
	// Marshal to JSON so the UI gets {level,text}; the write pump sends it as a
	// text frame. (A tiny amount of JSON encoding per line is negligible.)
	line, err := json.Marshal(consoleLine{Level: level, Text: text})
	if err != nil {
		return
	}
	s.console.broadcast(line)
}

// emitActionStart announces that a lifecycle action is beginning, so the console
// shows something the moment a button is clicked (before the engine returns).
func (s *Server) emitActionStart(action, id string) {
	if id != "" {
		s.emitConsole("info", "→ running "+action+" "+id+"…")
	} else {
		s.emitConsole("info", "→ running "+action+"…")
	}
}

// emitActionResult reports the outcome of a lifecycle action. For verify/review
// it prints one line per trusted check (status + duration, and the output tail
// when a check failed); for everything else a single done/failed line. The
// result is the value runAction returned (a *engine.VerifyResult, *engine.Entry,
// error, etc.), inspected defensively so an unexpected shape never panics.
func (s *Server) emitActionResult(action string, res interface{}, err error) {
	if err != nil {
		s.emitConsole("err", "✗ "+action+" failed: "+err.Error())
		return
	}
	switch action {
	case "verify", "review":
		s.emitVerifyConsole(res)
		s.emitConsole("ok", "✓ "+action+" complete")
	default:
		s.emitConsole("ok", "✓ "+action+" done")
	}
}

// emitVerifyConsole prints each trusted check from a verify/review result. It
// type-asserts defensively: if the result is not the expected shape (or the
// action was "review", which wraps {verify,land}), it degrades to no extra lines
// rather than panicking.
func (s *Server) emitVerifyConsole(res interface{}) {
	vr, ok := res.(*engine.VerifyResult)
	if !ok {
		// "review" returns a map{verify,land}; unwrap its verify half if present.
		if m, isMap := res.(map[string]interface{}); isMap {
			if inner, has := m["verify"]; has {
				if vr2, ok2 := inner.(*engine.VerifyResult); ok2 {
					vr = vr2
				} else if vr3, ok3 := inner.(engine.VerifyResult); ok3 {
					vr = &vr3
				}
			}
		}
	}
	if vr == nil {
		return
	}
	for _, c := range vr.Results {
		badge := checkBadge(c.Status)
		line := badge + " " + c.Name
		if c.Command != "" {
			line += " (" + c.Command + ")"
		}
		line += " — " + itoa64(c.DurationMs) + "ms"
		s.emitConsole(checkLevel(c.Status), line)
		// On a failure, surface the tail of the check output so the user can see
		// WHY it failed without leaving the console.
		if c.Status != "passed" && c.Output != "" {
			tail := outputTail(c.Output, 12)
			for _, l := range tail {
				s.emitConsole("muted", "    "+l)
			}
		}
	}
	if !vr.AllPassed && len(vr.Results) == 0 {
		s.emitConsole("warn", "no checks configured — nothing proved this change")
	}
}

// checkBadge maps a check status to a short console badge.
func checkBadge(status string) string {
	switch status {
	case "passed":
		return "[PASS]"
	case "failed":
		return "[FAIL]"
	case "timeout":
		return "[TOUT]"
	case "untrusted":
		return "[UNTRUSTED]"
	case "skipped":
		return "[SKIP]"
	default:
		return "[" + status + "]"
	}
}

// checkLevel maps a check status to a console colour level.
func checkLevel(status string) string {
	switch status {
	case "passed":
		return "ok"
	case "failed", "timeout":
		return "err"
	default:
		return "warn"
	}
}

// outputTail returns the last n non-empty lines of s (capped), for showing a
// failure's diagnostic without flooding the console.
func outputTail(s string, n int) []string {
	var lines []string
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == '\n' {
			if start < i {
				ln := strings.TrimRight(s[start:i], "\r")
				if strings.TrimSpace(ln) != "" {
					lines = append(lines, ln)
				}
			}
			start = i + 1
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}

// itoa64 renders an int64 as decimal (the console path avoids pulling strconv
// into the hot broadcast loop for the few numbers printed here).
func itoa64(n int64) string {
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