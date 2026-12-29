package diaglog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// DefaultRelPath is the relative (to workspace root) diagnostic log path.
const DefaultRelPath = ".changes/diagnostics/events.jsonl"

const envPath = "MARKTRAIL_DIAG_LOG"
const envDisable = "MARKTRAIL_DIAG_DISABLE"

// Event is one JSONL diagnostic record. Fields are intentionally generic so
// CLI actions, UI actions, and spawned processes can share one log.
type Event struct {
	Timestamp  string         `json:"ts"`
	Kind       string         `json:"kind"`                 // action_start|action_end|process_start|process_end|info|error
	Flow       string         `json:"flow,omitempty"`       // cli|ui|system
	Actor      string         `json:"actor,omitempty"`      // human|agent|agent:<app>|...
	Source     string         `json:"source,omitempty"`     // component/package
	Action     string         `json:"action,omitempty"`     // command or UI action
	Target     string         `json:"target,omitempty"`     // e.g. CHG id / project
	Trigger    string         `json:"trigger,omitempty"`    // where it was triggered from
	Root       string         `json:"root,omitempty"`       // workspace/project root (as known)
	Command    []string       `json:"command,omitempty"`    // spawned command argv
	Cwd        string         `json:"cwd,omitempty"`
	PID        int            `json:"pid,omitempty"`
	Status     string         `json:"status,omitempty"`     // ok|error|blocked|running|...
	ExitCode   *int           `json:"exitCode,omitempty"`
	DurationMS int64          `json:"durationMs,omitempty"`
	Error      string         `json:"error,omitempty"`
	Detail     map[string]any `json:"detail,omitempty"`
}

var (
	mu         sync.Mutex
	pathMu     sync.Mutex
	cachedRoot string
	cachedPath string
)

// Enabled reports whether diagnostic logging is enabled.
func Enabled() bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv(envDisable)))
	return v != "1" && v != "true" && v != "yes" && v != "off"
}

// PathForRoot resolves the diagnostic log path for a workspace root.
// MARKTRAIL_DIAG_LOG may override with an absolute path or a path relative to root.
func PathForRoot(root string) string {
	if !Enabled() {
		return ""
	}
	if p := strings.TrimSpace(os.Getenv(envPath)); p != "" {
		if filepath.IsAbs(p) {
			return filepath.Clean(p)
		}
		if root != "" {
			return filepath.Clean(filepath.Join(root, p))
		}
		return filepath.Clean(p)
	}
	if root == "" {
		return DefaultRelPath
	}
	return filepath.Join(root, filepath.FromSlash(DefaultRelPath))
}

// Log appends a diagnostic event as JSONL. It is best-effort: logging failures
// are swallowed so diagnostics never break the main command/action.
func Log(root string, e Event) {
	if !Enabled() {
		return
	}
	p := PathForRoot(root)
	if p == "" {
		return
	}
	if e.Timestamp == "" {
		e.Timestamp = time.Now().UTC().Format(time.RFC3339Nano)
	}
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	_, _ = f.Write(append(b, '\n'))
	_ = f.Close()
}

// Start records a start event and returns a function that records the end.
func Start(root string, e Event) func(status string, err error, detail map[string]any) {
	start := time.Now()
	if e.Timestamp == "" {
		e.Timestamp = start.UTC().Format(time.RFC3339Nano)
	}
	if e.Status == "" {
		e.Status = "running"
	}
	Log(root, e)
	return func(status string, err error, detail map[string]any) {
		end := Event{
			Timestamp:  time.Now().UTC().Format(time.RFC3339Nano),
			Kind:       endKind(e.Kind),
			Flow:       e.Flow,
			Actor:      e.Actor,
			Source:     e.Source,
			Action:     e.Action,
			Target:     e.Target,
			Trigger:    e.Trigger,
			Root:       e.Root,
			Command:    e.Command,
			Cwd:        e.Cwd,
			PID:        e.PID,
			Status:     status,
			DurationMS: time.Since(start).Milliseconds(),
			Detail:     detail,
		}
		if err != nil {
			end.Error = err.Error()
			if end.Status == "" {
				end.Status = "error"
			}
		}
		Log(root, end)
	}
}

func endKind(kind string) string {
	switch kind {
	case "action_start":
		return "action_end"
	case "process_start":
		return "process_end"
	default:
		if strings.HasSuffix(kind, "_start") {
			return strings.TrimSuffix(kind, "_start") + "_end"
		}
		return "end"
	}
}

func IntPtr(v int) *int { return &v }
