// Package server is the Marktrail v4.0 localhost web UI.
//
// Serves a single-page app over 127.0.0.1 (never 0.0.0.0) with a login gate:
//
//	POST /api/login   { password } -> { token, actor }
//	GET  /api/state   (token)      -> ledger snapshot
//	POST /api/action  (token)      -> run a lifecycle op (start/sync/verify/
//	                                  submit/reopen/land/trust/projects)
//
// The engine guardrails stay intact: humanOnlyLand and human-only trust are
// enforced inside engine.LandChange / engine.TrustCheck, which the API calls
// with the logged-in human identity. The web layer only adds convenience.
package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"marktrail/internal/appsettings"
	"marktrail/internal/diaglog"
	"marktrail/internal/editorport"
	"marktrail/internal/engine"
	"marktrail/internal/gitport"
	"marktrail/internal/icon"
	"marktrail/internal/layout"
	"marktrail/internal/paths"
	"marktrail/internal/procutil"
	"marktrail/internal/projects"
	"marktrail/internal/termport"
	"marktrail/internal/types"
)

// SessionTokenLength is the hex length of a session token.
const SessionTokenLength = 32

// Server is the HTTP server holding session state.
type Server struct {
	mu       sync.Mutex
	settings *appsettings.Settings
	sessions map[string]string // token -> actor ("human" for the UI owner)
	terms    *terminalRegistry // v4.18 A2: live captured terminal sessions
	console  *consoleHub       // v4.18 A4: broadcast action logs to console viewers
}

// New creates a server from loaded appsettings.
func New(s *appsettings.Settings) *Server {
	return &Server{settings: s, sessions: map[string]string{}, terms: newTerminalRegistry(), console: newConsoleHub()}
}

// Close tears down every live terminal session (A5). The tray calls it on quit
// so captured shells do not outlive the server process and leak ConPTY handles
// and working directories. Safe to call more than once.
func (s *Server) Close() {
	if s.terms != nil {
		s.terms.closeAll()
	}
}

// ListenAndServe starts the HTTP server on 127.0.0.1:port and returns the
// actual address (useful when port 0 was requested).
func (s *Server) ListenAndServe(port int) (string, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/login", s.handleLogin)
	mux.HandleFunc("/api/state", s.requireAuth(s.handleState))
	mux.HandleFunc("/api/action", s.requireAuth(s.handleAction))
	mux.HandleFunc("/api/terminal/ws", s.handleTerminalWS) // v4.18 A2: does its own auth (WS cannot send headers)
	mux.HandleFunc("/api/console/ws", s.handleConsoleWS)   // v4.18 A4: broadcast action logs to the console drawer
	mux.Handle("/static/", http.StripPrefix("/static/", http.HandlerFunc(handleStatic))) // v4.18 A3: vendored xterm.js assets
	mux.HandleFunc("/api/logout", s.handleLogout)
	mux.HandleFunc("/", s.handleIndex)

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return "", err
	}
	addr := ln.Addr().String()
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go srv.Serve(ln) //nolint:errcheck // best-effort; Quit stops the process
	return addr, nil
}

// handleLogin authenticates with the stored password hash. When login is
// disabled (the default), the gate is skipped and any caller is accepted as
// the human owner.
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.settings.LoginDisabled {
		token := randomToken()
		s.sessions[token] = types.ActorHuman
		writeJSON(w, http.StatusOK, map[string]string{"token": token, "actor": types.ActorHuman, "login": "disabled"})
		return
	}
	if !s.settings.HasPassword() {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "no password configured; run: marktrail serve --set-password --password <pw> (or --login off to disable login)"})
		return
	}
	if !appsettings.VerifyPassword(s.settings, req.Password) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "wrong password"})
		return
	}
	token := randomToken()
	s.sessions[token] = types.ActorHuman
	writeJSON(w, http.StatusOK, map[string]string{"token": token, "actor": types.ActorHuman})
}

// handleLogout invalidates the caller's token.
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, bearer(r))
	writeJSON(w, http.StatusOK, map[string]string{"ok": "true"})
}

// requireAuth wraps handlers that need a valid session token. When login is
// disabled, requests pass through without a token (the UI is localhost-only
// anyway, so this is a convenience toggle, not a security boundary).
func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		disabled := s.settings.LoginDisabled
		actor, ok := s.sessions[bearer(r)]
		s.mu.Unlock()
		if disabled {
			_ = actor
			next(w, r)
			return
		}
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "login required"})
			return
		}
		_ = actor // handlers always act as the human owner
		next(w, r)
	}
}

func bearer(r *http.Request) string {
	auth := r.Header.Get("Authorization")
	if strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	if h := r.Header.Get("X-Marktrail-Token"); h != "" {
		return h
	}
	// v4.18 A2: WebSocket clients (browser) cannot set custom headers, so the
	// terminal endpoint accepts the session token via ?token= as a fallback.
	// Localhost-only, and the token is still required when login is enabled.
	return r.URL.Query().Get("token")
}

func randomToken() string {
	b := make([]byte, SessionTokenLength/2)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v) //nolint:errcheck
}

// --- API handlers -----------------------------------------------------------

// handleState serves the ledger state as a consistent envelope:
//
//	{ snap, overview, project, entryCount, shown, limit }
//
// "snap" is the selected project's ledger snapshot (the default project when
// no ?project=/?root= is given) with its entries capped to the newest
// "limit" (default 30, see entryLimit) so the UI never loads a whole history.
// "overview" summarizes every registered project for the sidebar. A fresh
// install with no default project gets snap=null and the overview alone.
//
// ?project=<name> (registry lookup) wins over ?root=<dir>; both still return
// the full envelope so the SPA keeps its sidebar and counts when switching.
func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "GET required"})
		return
	}
	limit := entryLimit(r)

	var root, projectName string
	if name := r.URL.Query().Get("project"); name != "" {
		rr, err := projects.Resolve(name)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		root, projectName = rr, name
	} else {
		root = r.URL.Query().Get("root")
	}

	summaries, _ := projects.Summarize() // best effort; nil on error

	if root == "" {
		// No project selected (and Marktrail has no default project — it was
		// removed): the overview alone (snap=null).
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"snap": nil, "overview": summaries, "project": "",
			"entryCount": 0, "shown": 0, "limit": limit,
		})
		return
	}

	snap := engine.GetLedgerSnapshot(root)
	// Cap the entries to the newest "limit" so a large history does not load
	// into the UI. ReadEntries already sorts by updated_at desc, so the first
	// "limit" entries are the newest ones.
	entryCount := len(snap.Entries)
	if entryCount > limit {
		snap.Entries = snap.Entries[:limit]
	}
	// v4.4: ignore context for the selected project — the ignore files that
	// exist and how many on-disk files they exclude. v4.5: cached rules +
	// capped walk (the old per-file IsIgnored re-read the ignore files for
	// every path and made /api/state crawl).
	ignoredCount, _ := gitport.CountIgnored(root, 5000)
	ignoredSources := gitport.IgnoredFileSources(root)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"snap": snap, "overview": summaries, "project": projectName,
		"entryCount": entryCount, "shown": len(snap.Entries), "limit": limit,
		"ignoreSources": ignoredSources, "ignoredCount": ignoredCount,
	})
}

// entryLimit reads the ?limit= query param (the number of newest entries the
// state endpoint returns per project). Default 30, clamped to 1..500.
func entryLimit(r *http.Request) int {
	const def = 30
	v := strings.TrimSpace(r.URL.Query().Get("limit"))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		return def
	}
	if n > 500 {
		return 500
	}
	return n
}

type actionReq struct {
	Root    string            `json:"root"`
	Project string            `json:"project"` // v4.2: registry name (wins over root)
	Action  string            `json:"action"`
	Params  map[string]string `json:"params"`
}

// handleAction executes lifecycle operations. The engine enforces the
// guardrails (humanOnlyLand, human-only trust); the UI only forwards.
func (s *Server) handleAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "POST required"})
		return
	}
	var req actionReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return
	}
	// v4.2: registry-name actions do not need a root.
	if req.Action == "projects" || req.Action == "addproject" || req.Action == "removeproject" {
		res, err := runAction("", req.Action, req.Params)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, res)
		return
	}
	root := req.Root
	// v4.2: ?project=<name> resolves through the registry.
	if root == "" && req.Project != "" {
		r2, err := projects.Resolve(req.Project)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		root = r2
	}
	if root == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "root required"})
		return
	}
	params := req.Params
	if params == nil {
		params = map[string]string{}
	}
	// v4.18 A4: announce the action to the console drawer the moment it starts,
	// then report the outcome (per-check lines for verify/review) when it ends.
	// The console is a live view of "what the buttons are doing"; a no-op when no
	// console client is connected.
	s.emitActionStart(req.Action, params["id"])
	diagEnd := diaglog.Start(root, diaglog.Event{
		Kind:    "action_start",
		Flow:    "ui",
		Actor:   types.ActorHuman,
		Source:  "server.handleAction",
		Action:  req.Action,
		Target:  params["id"],
		Trigger: "/api/action",
		Root:    root,
		Detail:  map[string]any{"params": params},
	})
	res, err := runAction(root, req.Action, params)
	s.emitActionResult(req.Action, res, err)
	if err != nil {
		diagEnd("error", err, nil)
	} else {
		diagEnd("ok", nil, nil)
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func runAction(root, action string, p map[string]string) (interface{}, error) {
	switch action {
	case "sync":
		e, err := engine.SyncChange(root, p["id"], types.ActorHuman)
		return e, err
	case "verify":
		vr, err := engine.VerifyChange(root, p["id"], types.ActorHuman, splitCSV(p["checks"]))
		return vr, err
	case "submit":
		sr, err := engine.SubmitChange(root, p["id"], types.ActorHuman)
		return sr, err
	case "land":
		lr, err := engine.LandChange(root, p["id"], types.ActorHuman)
		return lr, err
	case "review":
		// v4.8: the one-word human review — run checks then land.
		vr, err := engine.VerifyChange(root, p["id"], types.ActorHuman, splitCSV(p["checks"]))
		if err != nil {
			return nil, err
		}
		lr, err := engine.LandChange(root, p["id"], types.ActorHuman)
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{"verify": vr, "land": lr}, nil
	case "reopen":
		e, err := engine.ReopenChange(root, p["id"], types.ActorHuman)
		return e, err
	case "drop":
		// Scoped to one CHG ID: discards its decision and keeps it in the ledger
		// as discarded (never completed, will not be implemented).
		e, err := engine.DropChange(root, p["id"], types.ActorHuman)
		return e, err
	case "recover":
		// v4.19: hard-gated human-only restore of one discarded CHG. The UI is
		// the human's own session; engine.RecoverChange enforces the gate.
		e, err := engine.RecoverChange(root, p["id"], types.ActorHuman)
		return e, err
	case "trust":
		trusted := p["trusted"] != "false"
		cfg, err := engine.TrustCheck(root, p["check"], trusted, types.ActorHuman)
		return cfg, err
	case "projects":
		return projects.List()
	case "addproject":
		// v4.2: register a project from the UI. v4.5: scaffold=true also
		// creates the recommended src/ + seed/ folders when missing.
		reg, err := projects.Add(p["name"], p["root"])
		if err != nil {
			return nil, err
		}
		var scaffolded []string
		if p["scaffold"] == "true" {
			created, _, _ := layout.Scaffold(p["root"])
			scaffolded = created
		}
		return map[string]interface{}{"registry": reg, "scaffolded": scaffolded}, nil
	case "removeproject":
		// v4.2: unregister a project from the UI.
		return projects.Remove(p["name"])
	case "foldproject":
		// v4.19 (CHG-077): permanently fold one project into another from
		// the UI. The UI is the human's session (types.ActorHuman); the
		// engine enforces the human gate. Params: old (name), into (name).
		// The numbered advisory is the UI's checkbox/confirm flow; the server
		// executes only after the UI confirmed.
		oldName := strings.ToLower(strings.TrimSpace(p["old"]))
		intoName := strings.ToLower(strings.TrimSpace(p["into"]))
		if oldName == "" || intoName == "" {
			return nil, fmt.Errorf("fold requires both 'old' and 'into' project names")
		}
		if oldName == intoName {
			return nil, fmt.Errorf("a project cannot be folded into itself")
		}
		oldRoot, err := projects.Resolve(oldName)
		if err != nil {
			return nil, err
		}
		newRoot, err := projects.Resolve(intoName)
		if err != nil {
			return nil, err
		}
		res, err := engine.FoldProject(oldRoot, newRoot, oldName, intoName, types.ActorHuman)
		if err != nil {
			return nil, err
		}
		if _, err := projects.MarkFolded(oldName, intoName); err != nil {
			return nil, err
		}
		return res, nil
	case "archiveproject":
		// v4.19 (CHG-077): quiet a project from the UI (recoverable).
		// Params: name.
		name := strings.ToLower(strings.TrimSpace(p["name"]))
		if name == "" {
			return nil, fmt.Errorf("archive requires a project 'name'")
		}
		root, err := projects.Resolve(name)
		if err != nil {
			return nil, err
		}
		if _, err := engine.ArchiveProject(root, name, types.ActorHuman); err != nil {
			return nil, err
		}
		if _, err := projects.SetArchived(name, true); err != nil {
			return nil, err
		}
		return map[string]interface{}{"project": name, "archived": true, "root": root}, nil
	case "unarchiveproject":
		// v4.19 (CHG-077): restore an archived project from the UI.
		// Refuses a permanently folded project. Params: name.
		name := strings.ToLower(strings.TrimSpace(p["name"]))
		if name == "" {
			return nil, fmt.Errorf("unarchive requires a project 'name'")
		}
		root, err := projects.Resolve(name)
		if err != nil {
			return nil, err
		}
		if _, err := engine.UnarchiveProject(root, name, types.ActorHuman); err != nil {
			return nil, err
		}
		if _, err := projects.Unarchive(name); err != nil {
			return nil, err
		}
		return map[string]interface{}{"project": name, "archived": false, "root": root}, nil
	case "terminal":
		// v4.19: UI terminal action routes to the in-browser ConPTY console
		// (no visible external terminal window). CLI `marktrail terminal`
		// keeps using termport.OpenTerminal for normal terminal behavior.
		if err := termport.EnsureDir(root); err != nil {
			return nil, err
		}
		command := termport.ShellCommand(root)
		diaglog.Log(root, diaglog.Event{Kind: "terminal_trigger", Flow: "ui", Actor: "human", Source: "server.runAction", Action: "terminal", Target: p["id"], Trigger: "/api/action", Root: root, Command: []string{command}, Cwd: root, Status: "requested", Detail: map[string]any{"mode": "conpty", "visible": false}})
		return map[string]interface{}{"root": root, "command": command, "mode": "conpty", "openConsole": true, "consoleLine": fmt.Sprintf("terminal requested (conpty): %s", command)}, nil
	case "edit":
		// v4.19: UI edit action routes to the in-browser ConPTY console
		// instead of spawning a visible external terminal window.
		cands, winner := editorport.Detect(root)
		if !winner.Installed {
			return nil, fmt.Errorf("no editor found (install fresh, or set $EDITOR)")
		}
		target := winner
		diaglog.Log(root, diaglog.Event{Kind: "terminal_trigger", Flow: "ui", Actor: "human", Source: "server.runAction", Action: "edit", Target: p["id"], Trigger: "/api/action", Root: root, Command: []string{target.Command}, Cwd: root, Status: "requested", Detail: map[string]any{"mode": "conpty", "visible": false, "editor": target.Name}})
		return map[string]interface{}{"editor": target.Name, "command": target.Command, "root": root, "candidates": cands, "mode": "conpty", "openConsole": true, "consoleLine": fmt.Sprintf("editor requested (conpty): %s", target.Command)}, nil
	case "feedback":
		// v4.13: open a feedback / bug report as a CHG from the UI. The body
		// is the report text; the actor is the human (the UI is the human's
		// surface). This is the UI intake path — the CLI path is "marktrail
		// feedback open", the agent-message path is "marktrail feedback pull".
		text := strings.TrimSpace(p["text"])
		if text == "" {
			return nil, fmt.Errorf("feedback text is required")
		}
		f := engine.FeedbackReport{
			Body:   text,
			Source: engine.FeedbackSourceUI,
		}
		entry, err := engine.CreateFeedbackChange(root, f, types.ActorHuman)
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{"id": entry.Frontmatter.ID, "title": entry.Frontmatter.Title}, nil
	case "feedback-pull":
		// v4.13: pull the agent-message (SAMP v1) inbox from the UI and turn
		// every message addressed to "marktrail" into a CHG.
		entries, inbox, err := engine.PullAgentMessageFeedback(root)
		if err != nil {
			return nil, err
		}
		ids := make([]string, 0, len(entries))
		for _, e := range entries {
			ids = append(ids, e.Frontmatter.ID)
		}
		return map[string]interface{}{
			"installed": inbox.Installed,
			"messages":  len(inbox.Messages),
			"created":   ids,
		}, nil
	case "connect":
		// v4.14: the orchestrator connection flow from the UI. The UI is the
		// human's surface, so the orchestrator is recorded as the human; the
		// change id and prompt come from the form. Returns the full connection
		// outcome (quality, messages, conflicts, decision, ICM context).
		orch := engine.Orchestrator{Name: "human", Detail: "ui"}
		if o := strings.TrimSpace(p["orchestrator"]); o != "" {
			if i := strings.Index(o, ":"); i != -1 {
				orch = engine.Orchestrator{Name: o[:i], Detail: o[i+1:]}
			} else {
				orch = engine.Orchestrator{Name: o}
			}
		}
		out, err := engine.ConnectProject(root, p["id"], types.ActorHuman, orch, p["prompt"], projects.RegistryNameToRoot())
		if err != nil {
			return nil, err
		}
		return out, nil
	default:
		return nil, fmt.Errorf("unknown action %q", action)
	}
}

// splitCSV is the shared comma-list helper; v4.8 moved the body to
// procutil.SplitCSV so the CLI and the server cannot drift.
func splitCSV(raw string) []string {
	return procutil.SplitCSV(raw)
}

// handleIndex serves the SPA.
func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, indexHTML)
}

// SetIcon exposes the embedded icon for the tray (used by the tray package).
func SetIcon() []byte { return icon.Data }

// Ensure types/paths imports are used (guards against accidental removal).
var (
	_ = types.ActorHuman
	_ = paths.ChangesDir
)