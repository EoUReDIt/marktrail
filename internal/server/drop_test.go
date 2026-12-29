package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"marktrail/internal/appsettings"
	"marktrail/internal/engine"
	"marktrail/internal/types"
)

// TestActionDropScopedToCHG verifies /api/action drop marks one CHG discarded
// and refuses a call with no CHG id (drop is never global or project-wide).
func TestActionDropScopedToCHG(t *testing.T) {
	root := t.TempDir()
	if _, err := engine.InitLedger(root, "DropUI", "human", false); err != nil {
		t.Fatal(err)
	}
	// InitLedger seeds CHG-001 in active status.
	id := "CHG-001"

	srv := New(&appsettings.Settings{LoginDisabled: true})
	post := func(params map[string]string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]interface{}{
			"action": "drop", "root": root, "params": params,
		})
		w := httptest.NewRecorder()
		srv.handleAction(w, httptest.NewRequest(http.MethodPost, "/api/action", bytes.NewReader(body)))
		return w
	}

	// No id -> refused.
	if w := post(map[string]string{}); w.Code != http.StatusBadRequest {
		t.Fatalf("drop without id: got %d, want 400 (%s)", w.Code, w.Body.String())
	}

	// With a CHG id -> discarded.
	w := post(map[string]string{"id": id})
	if w.Code != http.StatusOK {
		t.Fatalf("drop %s: got %d, want 200 (%s)", id, w.Code, w.Body.String())
	}
	status := ""
	for _, e := range engine.ReadEntries(root) {
		if e.Frontmatter.ID == id {
			status = e.Frontmatter.Status
		}
	}
	if status != types.StatusDiscarded {
		t.Fatalf("entry %s status = %q, want discarded", id, status)
	}
}
