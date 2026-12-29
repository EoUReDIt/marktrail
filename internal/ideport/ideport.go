// Package ideport holds the state of the IDE integration (v4.6).
//
// v4.6 split the old v3.1 "ide" feature in two. The MCP half — registering
// the serena MCP server with coding clients (claude-code, vscode, jetbrains,
// opencode) — is removed: agents read the ledger through the CLI and the
// plain .changes/ files, there is no MCP server. The IDE half stays as a
// feature that is DISABLED BY DEFAULT and not yet designed: this package
// only carries its enable/disable state (human-only, recorded in
// events.jsonl) so the decision is explicit and the feature can grow in a
// future version without migrating any state.
package ideport

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"marktrail/internal/paths"
)

// StateFile is the state document, kept outside config.json so the ledger
// stays TS-compatible (same convention as v3.1's ide.json).
type StateFile struct {
	Enabled   bool    `json:"enabled"`
	EnabledAt *string `json:"enabledAt,omitempty"`
	EnabledBy string  `json:"enabledBy,omitempty"`
}

// StatusInfo is what `marktrail ide status` reports.
type StatusInfo struct {
	Enabled   bool   `json:"enabled"`
	EnabledAt string `json:"enabledAt,omitempty"`
	EnabledBy string `json:"enabledBy,omitempty"`
	// Planned marks that the integration itself is not implemented yet:
	// the state machine works, the feature is a stub until it is designed.
	Planned bool `json:"planned"`
}

func statePath(root string) string {
	return filepath.Join(paths.ChangesDir(root), "ide.json")
}

// Status reads the IDE-integration state. A missing file means disabled
// (the default); a malformed file is treated as disabled too.
func Status(root string) StatusInfo {
	st := StatusInfo{Planned: true}
	data, err := os.ReadFile(statePath(root))
	if err != nil {
		return st
	}
	var f StateFile
	if json.Unmarshal(data, &f) == nil {
		st.Enabled = f.Enabled
		st.EnabledBy = f.EnabledBy
		if f.EnabledAt != nil {
			st.EnabledAt = *f.EnabledAt
		}
	}
	return st
}

func writeState(root string, f StateFile) error {
	p := statePath(root)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o644)
}

// Enable turns the feature on (human-only, enforced by the caller).
func Enable(root, actor string) error {
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	return writeState(root, StateFile{Enabled: true, EnabledAt: &now, EnabledBy: actor})
}

// Disable turns the feature off. It does not remove the state file, so a
// re-enable keeps the history readable.
func Disable(root string) error {
	return writeState(root, StateFile{Enabled: false})
}

// Note is a short description of the current state, used in CLI output.
func (s StatusInfo) Note() string {
	if !s.Enabled {
		return "disabled (default; the integration is planned, not yet designed)"
	}
	note := "enabled"
	if s.EnabledAt != "" {
		note += " at " + s.EnabledAt + " by " + s.EnabledBy
	}
	return note
}
