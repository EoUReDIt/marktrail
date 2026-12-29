package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"marktrail/internal/appsettings"
	"marktrail/internal/projects"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	s := &appsettings.Settings{Port: 0, TrayEnabled: true}
	hash, salt, err := appsettings.HashPassword("test-pass")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	s.PasswordHash = hash
	s.PasswordSalt = salt
	return New(s)
}

func TestLoginGate(t *testing.T) {
	srv := newTestServer(t)

	// Unauthenticated state is rejected.
	req := httptest.NewRequest(http.MethodGet, "/api/state", nil)
	w := httptest.NewRecorder()
	srv.requireAuth(srv.handleState)(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated state: got %d, want 401", w.Code)
	}

	// Wrong password is rejected.
	body, _ := json.Marshal(map[string]string{"password": "wrong"})
	req = httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewReader(body))
	w = httptest.NewRecorder()
	srv.handleLogin(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("wrong password: got %d, want 401", w.Code)
	}

	// Correct password yields a token.
	body, _ = json.Marshal(map[string]string{"password": "test-pass"})
	req = httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewReader(body))
	w = httptest.NewRecorder()
	srv.handleLogin(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("login: got %d, want 200 (%s)", w.Code, w.Body.String())
	}
	var out map[string]string
	json.Unmarshal(w.Body.Bytes(), &out)
	if out["token"] == "" || out["actor"] != "human" {
		t.Errorf("login response wrong: %+v", out)
	}

	// The token authenticates.
	req = httptest.NewRequest(http.MethodGet, "/api/state", nil)
	req.Header.Set("X-Marktrail-Token", out["token"])
	w = httptest.NewRecorder()
	srv.requireAuth(srv.handleState)(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("authenticated state: got %d, want 200", w.Code)
	}
}

func TestLoginNoPasswordConfigured(t *testing.T) {
	srv := New(&appsettings.Settings{})
	body, _ := json.Marshal(map[string]string{"password": "anything"})
	req := httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewReader(body))
	w := httptest.NewRecorder()
	srv.handleLogin(w, req)
	if w.Code != http.StatusForbidden {
		t.Errorf("no-password login: got %d, want 403", w.Code)
	}
}

func TestLoginDisabledSkipsGate(t *testing.T) {
	srv := New(&appsettings.Settings{LoginDisabled: true})

	// Empty password is accepted when login is disabled.
	body, _ := json.Marshal(map[string]string{"password": ""})
	req := httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewReader(body))
	w := httptest.NewRecorder()
	srv.handleLogin(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("disabled login: got %d, want 200 (%s)", w.Code, w.Body.String())
	}
	var out map[string]string
	json.Unmarshal(w.Body.Bytes(), &out)
	if out["token"] == "" || out["login"] != "disabled" {
		t.Errorf("disabled login response wrong: %+v", out)
	}

	// Protected routes pass without any token.
	req = httptest.NewRequest(http.MethodGet, "/api/state", nil)
	w = httptest.NewRecorder()
	srv.requireAuth(srv.handleState)(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("disabled state: got %d, want 200", w.Code)
	}
}

func TestLogoutInvalidatesToken(t *testing.T) {
	srv := newTestServer(t)

	body, _ := json.Marshal(map[string]string{"password": "test-pass"})
	req := httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewReader(body))
	w := httptest.NewRecorder()
	srv.handleLogin(w, req)
	var out map[string]string
	json.Unmarshal(w.Body.Bytes(), &out)
	token := out["token"]

	req = httptest.NewRequest(http.MethodPost, "/api/logout", nil)
	req.Header.Set("X-Marktrail-Token", token)
	w = httptest.NewRecorder()
	srv.handleLogout(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("logout: got %d, want 200", w.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/state", nil)
	req.Header.Set("X-Marktrail-Token", token)
	w = httptest.NewRecorder()
	srv.requireAuth(srv.handleState)(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("after logout: got %d, want 401", w.Code)
	}
}

// --- v4.2 multi-project state ---

func TestStateOverviewWithoutDefault(t *testing.T) {
	// Isolate the registry so the test does not touch the real one.
	home := t.TempDir()
	t.Setenv("MARKTRAIL_HOME", home)

	srv := New(&appsettings.Settings{LoginDisabled: true})
	req := httptest.NewRequest(http.MethodGet, "/api/state", nil)
	w := httptest.NewRecorder()
	srv.handleState(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("state: got %d, want 200 (%s)", w.Code, w.Body.String())
	}
	var out map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &out)
	if _, ok := out["overview"]; !ok {
		t.Errorf("expected overview in response: %s", w.Body.String())
	}
}

func TestStateProjectParamResolvesRegistry(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MARKTRAIL_HOME", home)

	// Register a project in the (core-local) registry.
	reg := &projects.Registry{Version: 1, Projects: []projects.Entry{{Name: "testproj", Root: home}}}
	if err := projects.Save(reg); err != nil {
		t.Fatal(err)
	}

	srv := New(&appsettings.Settings{LoginDisabled: true})
	req := httptest.NewRequest(http.MethodGet, "/api/state?project=testproj", nil)
	w := httptest.NewRecorder()
	srv.handleState(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("state: got %d, want 200 (%s)", w.Code, w.Body.String())
	}
	// v4.3: the state endpoint returns the { snap, overview, ... } envelope.
	var out map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &out)
	snap, _ := out["snap"].(map[string]interface{})
	if snap == nil {
		t.Fatalf("expected snap in response: %s", w.Body.String())
	}
	if snap["workspaceRoot"] != home {
		t.Errorf("workspaceRoot = %v, want %q", snap["workspaceRoot"], home)
	}
	if out["project"] != "testproj" {
		t.Errorf("project = %v, want testproj", out["project"])
	}
	if out["limit"] != float64(30) {
		t.Errorf("limit = %v, want 30 (default)", out["limit"])
	}
}

func TestStateCapsEntriesToLimit(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MARKTRAIL_HOME", home)

	// Register a project and seed a ledger with 35 entries.
	projRoot := filepath.Join(home, "bigproj")
	if err := os.MkdirAll(filepath.Join(projRoot, ".changes", "entries"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := `{"version":1,"projectName":"bigproj","humanOnlyLand":true,"checks":[]}`
	if err := os.WriteFile(filepath.Join(projRoot, ".changes", "config.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 35; i++ {
		id := fmt.Sprintf("CHG-%03d", i)
		entry := fmt.Sprintf("---\nid: %s\ntitle: t%d\nstatus: active\nactor: human\ncreated_at: 2026-01-01T00:00:00.000Z\nupdated_at: 2026-01-%02dT00:00:00.000Z\nfiles_touched: []\n---\n\nt\n", id, i, i)
		if err := os.WriteFile(filepath.Join(projRoot, ".changes", "entries", id+".md"), []byte(entry), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	reg := &projects.Registry{Version: 1, Projects: []projects.Entry{{Name: "bigproj", Root: projRoot}}}
	if err := projects.Save(reg); err != nil {
		t.Fatal(err)
	}

	srv := New(&appsettings.Settings{LoginDisabled: true})

	// Default: newest 30 only. Marktrail has no default project (v4.18), so the
	// project is named explicitly via ?project=.
	req := httptest.NewRequest(http.MethodGet, "/api/state?project=bigproj", nil)
	w := httptest.NewRecorder()
	srv.handleState(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("state: got %d, want 200", w.Code)
	}
	var out map[string]interface{}
	json.Unmarshal(w.Body.Bytes(), &out)
	if out["entryCount"] != float64(35) {
		t.Errorf("entryCount = %v, want 35", out["entryCount"])
	}
	if out["shown"] != float64(30) {
		t.Errorf("shown = %v, want 30 (capped)", out["shown"])
	}
	snap, _ := out["snap"].(map[string]interface{})
	entries, _ := snap["entries"].([]interface{})
	if len(entries) != 30 {
		t.Errorf("entries len = %d, want 30", len(entries))
	}

	// ?limit=10 overrides the cap.
	req = httptest.NewRequest(http.MethodGet, "/api/state?project=bigproj&limit=10", nil)
	w = httptest.NewRecorder()
	srv.handleState(w, req)
	out = nil
	json.Unmarshal(w.Body.Bytes(), &out)
	if out["shown"] != float64(10) {
		t.Errorf("shown = %v, want 10", out["shown"])
	}
}

func TestStateUnknownProjectErrors(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MARKTRAIL_HOME", home)

	srv := New(&appsettings.Settings{LoginDisabled: true})
	req := httptest.NewRequest(http.MethodGet, "/api/state?project=ghost", nil)
	w := httptest.NewRecorder()
	srv.handleState(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("unknown project: got %d, want 400", w.Code)
	}
}

func TestActionAddRemoveProject(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MARKTRAIL_HOME", home)
	projRoot := filepath.Join(home, "proj")
	if err := os.MkdirAll(projRoot, 0o755); err != nil {
		t.Fatal(err)
	}

	srv := New(&appsettings.Settings{LoginDisabled: true})

	// addproject via /api/action (no root needed).
	body, _ := json.Marshal(map[string]interface{}{
		"action": "addproject",
		"params": map[string]string{"name": "newproj", "root": projRoot},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/action", bytes.NewReader(body))
	w := httptest.NewRecorder()
	srv.handleAction(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("addproject: got %d, want 200 (%s)", w.Code, w.Body.String())
	}

	// The registry now has it.
	list, err := projects.List()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range list {
		if e.Name == "newproj" {
			found = true
		}
	}
	if !found {
		t.Error("newproj not in registry after addproject")
	}

	// removeproject.
	body, _ = json.Marshal(map[string]interface{}{
		"action": "removeproject",
		"params": map[string]string{"name": "newproj"},
	})
	req = httptest.NewRequest(http.MethodPost, "/api/action", bytes.NewReader(body))
	w = httptest.NewRecorder()
	srv.handleAction(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("removeproject: got %d, want 200 (%s)", w.Code, w.Body.String())
	}
	list, _ = projects.List()
	for _, e := range list {
		if e.Name == "newproj" {
			t.Error("newproj still in registry after removeproject")
		}
	}
}