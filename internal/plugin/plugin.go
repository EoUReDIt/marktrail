// Package plugin is the Marktrail v3.2 plugin system.
//
// Marktrail is a single Go binary, so it cannot dynamically load external
// plugin files portably on Windows (Go's `plugin` package is
// Linux/macOS-only and fragile). v3.2 therefore offers TWO complementary
// plugin kinds, mirroring how git ships built-in commands plus user hooks:
//
//  1. Compiled-in plugins: a Go `Plugin` interface plus a registry. Future
//     Marktrail features are written as plugins and registered at startup
//     (see Register). This is the "Go interface plugin" model — a plugin is
//     just a type that implements Plugin and calls Register in an init().
//
//  2. Script plugins: external scripts (`.ps1`, `.cmd`, `.py`, `.js`, `.mjs`,
//     `.sh`) dropped into a ledger's `.changes/plugins/` directory. They run
//     at lifecycle hooks (on-submit, on-land, on-sync, ...) as child
//     processes, like git hooks. Any language works; no recompilation.
//
// Both kinds are opt-in and never touch the ledger's TS-compatible formats:
// a script plugin's output is recorded in events.jsonl (append-only), and a
// compiled-in plugin only sees the lifecycle through the hooks below.
package plugin

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

// Event is a lifecycle moment a plugin can observe.
type Event string

const (
	EventInit     Event = "init"
	EventStart    Event = "start"
	EventSync     Event = "sync"
	EventVerify   Event = "verify"
	EventSubmit   Event = "submit"
	EventLand     Event = "land"
	EventReopen   Event = "reopen"
)

// AllEvents lists the lifecycle events in order (for docs / validation).
func AllEvents() []Event {
	return []Event{EventInit, EventStart, EventSync, EventVerify, EventSubmit, EventLand, EventReopen}
}

// Context is what a plugin receives when an event fires.
type Context struct {
	// Event is the lifecycle moment.
	Event Event
	// Root is the ledger workspace root.
	Root string
	// ChangeID is the CHG- id when the event concerns one entry ("" otherwise).
	ChangeID string
	// Actor is the human/claude/codex/agent performing the action.
	Actor string
	// Extra carries event-specific data (e.g. verify check results).
	Extra map[string]interface{}
}

// Plugin is the compiled-in plugin interface (modelled on Serena's
// LanguageBackend: a pluggable unit that observes/augments built-in
// behaviour). Implement OnEvent and register with Register in an init().
type Plugin interface {
	// Name is a unique, human-readable identifier.
	Name() string
	// OnEvent is called for every lifecycle event. It must be fast and must
	// not fail the whole operation: return an error only to log it.
	OnEvent(ctx Context) error
}

// registry holds the compiled-in plugins, in registration order.
var registry []Plugin

// Register adds a compiled-in plugin. Called from a plugin's init().
// Registering the same name twice is a no-op (first registration wins) so a
// plugin can be imported from several packages without double-firing.
func Register(p Plugin) {
	if p == nil {
		return
	}
	for _, existing := range registry {
		if existing.Name() == p.Name() {
			return
		}
	}
	registry = append(registry, p)
}

// Registered returns the compiled-in plugins, in registration order.
func Registered() []Plugin {
	out := make([]Plugin, len(registry))
	copy(out, registry)
	return out
}

// Dispatch fires a lifecycle event at every compiled-in plugin. Errors are
// collected but never abort the caller's operation.
func Dispatch(ctx Context) []string {
	var logs []string
	for _, p := range registry {
		if err := p.OnEvent(ctx); err != nil {
			logs = append(logs, fmt.Sprintf("plugin %s: %v", p.Name(), err))
		}
	}
	return logs
}

// ---- script plugins ---------------------------------------------------------

// scriptExts are the file extensions a script plugin may use. The first
// matching extension decides the interpreter on Windows.
var scriptExts = []string{".ps1", ".cmd", ".bat", ".py", ".js", ".mjs", ".sh"}

// PluginsDir returns the ledger's script-plugin directory.
func PluginsDir(root string) string {
	return filepath.Join(root, ".changes", "plugins")
}

// ScriptPlugin is one discovered script plugin.
type ScriptPlugin struct {
	Name     string   `json:"name"`
	Path     string   `json:"path"`
	Events   []string `json:"events"`
	Language string   `json:"language"`
}

// DiscoverScripts scans the plugins dir and returns the script plugins found.
// A script's name is its filename without extension; the events it handles are
// read from a sibling `<name>.events` file (one event per line) — absent means
// "all events".
func DiscoverScripts(root string) []ScriptPlugin {
	dir := PluginsDir(root)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []ScriptPlugin
	for _, e := range ents {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		ext := strings.ToLower(filepath.Ext(name))
		if !contains(scriptExts, ext) {
			continue
		}
		base := strings.TrimSuffix(name, filepath.Ext(name))
		events := readEventsFile(filepath.Join(dir, base+".events"))
		if len(events) == 0 {
			events = allEventStrings()
		}
		out = append(out, ScriptPlugin{
			Name:     base,
			Path:     filepath.Join(dir, name),
			Events:   events,
			Language: languageFor(ext),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func readEventsFile(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// Accept both one-event-per-line and comma-separated lists on one
		// line (e.g. "submit,land").
		for _, part := range strings.Split(line, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				out = append(out, strings.ToLower(part))
			}
		}
	}
	return out
}

func allEventStrings() []string {
	var out []string
	for _, e := range AllEvents() {
		out = append(out, string(e))
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func languageFor(ext string) string {
	switch strings.ToLower(ext) {
	case ".ps1":
		return "powershell"
	case ".cmd", ".bat":
		return "batch"
	case ".py":
		return "python"
	case ".js", ".mjs":
		return "node"
	case ".sh":
		return "shell"
	}
	return "unknown"
}

// RunScripts fires the lifecycle event at every script plugin that handles it.
// Each script is run as a child process with the event context passed as
// environment variables (MARKTRAIL_EVENT, MARKTRAIL_ROOT, MARKTRAIL_CHANGE,
// MARKTRAIL_ACTOR). A failing script is reported but never aborts the caller.
// Returns one log line per script that ran.
func RunScripts(root string, ctx Context) []string {
	var logs []string
	for _, sp := range DiscoverScripts(root) {
		if !handlesEvent(sp, ctx.Event) {
			continue
		}
		logs = append(logs, runScript(sp, ctx)...)
	}
	return logs
}

func handlesEvent(sp ScriptPlugin, ev Event) bool {
	for _, e := range sp.Events {
		if strings.EqualFold(e, string(ev)) {
			return true
		}
	}
	return false
}

func runScript(sp ScriptPlugin, ctx Context) []string {
	cmd, err := scriptCommand(sp, ctx)
	if err != nil {
		return []string{fmt.Sprintf("script %s: %v", sp.Name, err)}
	}
	cmd.Env = append(os.Environ(),
		"MARKTRAIL_EVENT="+string(ctx.Event),
		"MARKTRAIL_ROOT="+ctx.Root,
		"MARKTRAIL_CHANGE="+ctx.ChangeID,
		"MARKTRAIL_ACTOR="+ctx.Actor,
	)
	cmd.Dir = ctx.Root
	start := time.Now()
	out, runErr := cmd.CombinedOutput()
	elapsed := time.Since(start)
	status := "ok"
	if runErr != nil {
		status = "failed"
	}
	trimmed := strings.TrimSpace(string(out))
	if len(trimmed) > 400 {
		trimmed = trimmed[:400] + "…"
	}
	line := fmt.Sprintf("script %s [%s] %s (%dms)", sp.Name, status, string(ctx.Event), elapsed.Milliseconds())
	if trimmed != "" {
		line += ": " + trimmed
	}
	if runErr != nil {
		line += fmt.Sprintf(" — %v", runErr)
	}
	return []string{line}
}

// scriptCommand builds the child process for a script plugin. On Windows the
// PowerShell host is tried as `pwsh` first (PowerShell 7, the common modern
// install) then `powershell` (Windows PowerShell 5.1); the first one found on
// PATH wins. Python and Node are resolved the same way.
func scriptCommand(sp ScriptPlugin, ctx Context) (*exec.Cmd, error) {
	switch sp.Language {
	case "powershell":
		if p, err := exec.LookPath("pwsh"); err == nil {
			return exec.Command(p, "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", sp.Path), nil
		}
		if p, err := exec.LookPath("powershell"); err == nil {
			return exec.Command(p, "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", sp.Path), nil
		}
		return nil, fmt.Errorf("no PowerShell host found (tried pwsh, powershell)")
	case "batch":
		return exec.Command("cmd", "/C", sp.Path), nil
	case "python":
		for _, name := range []string{"python", "python3", "py"} {
			if p, err := exec.LookPath(name); err == nil {
				return exec.Command(p, sp.Path), nil
			}
		}
		return nil, fmt.Errorf("no Python found (tried python, python3, py)")
	case "node":
		if p, err := exec.LookPath("node"); err == nil {
			return exec.Command(p, sp.Path), nil
		}
		return nil, fmt.Errorf("node not found on PATH")
	case "shell":
		if runtime.GOOS == "windows" {
			return nil, fmt.Errorf("shell scripts are not supported on Windows; use .ps1 or .cmd")
		}
		return exec.Command("sh", sp.Path), nil
	}
	return nil, fmt.Errorf("unsupported script type %q", sp.Language)
}