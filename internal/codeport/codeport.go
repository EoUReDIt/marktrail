// Package codeport is the Marktrail v4.7 code-graph reader: it wraps
// CodeGraphContext (cgc, https://pypi.org/project/codegraphcontext/) so
// Marktrail can answer "where is this symbol, who calls it, what does it
// call" without ever exposing an MCP server.
//
// Design rule (v4.6 MCP removal, v4.7 continuation): MCP stays hidden behind
// the CLI. cgc's own MCP server ("cgc mcp start") is never started by
// Marktrail; agents and humans go through "marktrail code ..." which shells
// out to the cgc CLI. cgc remains a separate optional install — when it is
// missing, every command here degrades to an install hint instead of an
// error (see internal/bomport for the dependency registry).
//
// Markdown stays the primary version-tracking format; the code graph is the
// reader's map of the source, not a second source of truth.
package codeport

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"

	"marktrail/internal/diaglog"
	"marktrail/internal/procutil"
)

// Status reports whether cgc is available and what version it is.
type StatusInfo struct {
	// Installed reports whether the cgc executable is on PATH.
	Installed bool `json:"installed"`
	// Version is the cgc version string ("" when not installed).
	Version string `json:"version,omitempty"`
	// Path is the resolved cgc executable ("" when not installed).
	Path string `json:"path,omitempty"`
}

// Status probes the cgc installation.
func Status() StatusInfo {
	if testNoCGC() {
		return StatusInfo{}
	}
	path, err := exec.LookPath("cgc")
	if err != nil {
		return StatusInfo{}
	}
	out, err := exec.Command(path, "version").Output()
	if err != nil {
		// cgc exists but the version subcommand failed; still "installed".
		return StatusInfo{Installed: true, Path: path}
	}
	return StatusInfo{Installed: true, Version: procutil.FirstLine(string(out)), Path: path}
}

// RunResult is the raw outcome of a cgc invocation.
type RunResult struct {
	// Command is the cgc subcommand that ran ("index", "find", ...).
	Command string `json:"command"`
	// Root is the project the command ran against.
	Root string `json:"root"`
	// ExitCode is cgc's exit status.
	ExitCode int `json:"exitCode"`
	// Output is cgc's stdout+stderr, trimmed. cgc's query subcommands have
	// no machine-readable mode (its JSON lives behind the MCP server, which
	// Marktrail never starts), so this is the structured payload: agents
	// read it, humans read the table.
	Output string `json:"output"`
}

// missingCgcMessage is the shared install hint returned when cgc is absent.
const missingCgcMessage = "cgc (CodeGraphContext) is not installed — run: uv tool install codegraphcontext  (or: marktrail deps --install cgc)"

// run executes cgc with the given args against root and captures the output.
// When cgc is missing it returns a RunResult carrying the install hint
// instead of an error, so callers stay simple.
//
// Note on --json: cgc's CLI has no machine-readable mode for the query
// subcommands (its JSON output lives behind the MCP server, which Marktrail
// never starts). So asJSON does not pass a flag to cgc — it wraps cgc's
// human output into the RunResult envelope (JSON field stays nil) and lets
// the CLI print the envelope. Agents get structure; humans get the table.
func run(root string, asJSON bool, args ...string) (RunResult, error) {
	if testNoCGC() {
		return RunResult{Command: strings.Join(args, " "), Root: root, ExitCode: 127, Output: missingCgcMessage}, nil
	}
	path, err := exec.LookPath("cgc")
	if err != nil {
		return RunResult{Command: strings.Join(args, " "), Root: root, ExitCode: 127, Output: missingCgcMessage}, nil
	}
	// v4.9: bound the invocation and kill the whole process tree on timeout.
	ctx, cancel := context.WithTimeout(context.Background(), cgcCommandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = root
	// cgc prints emoji (📊 etc.) in its human output; when Marktrail captures
	// its stdout the pipe uses the console codepage and cgc dies with a
	// UnicodeEncodeError. Forcing UTF-8 on the child makes the output
	// deterministic regardless of the host console.
	cmd.Env = append(os.Environ(), "PYTHONIOENCODING=utf-8", "PYTHONUTF8=1")
	// Kill the whole tree (cgc + any uv/python grandchildren) on timeout so no
	// orphan holds the stdout pipe open.
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			// Windows: taskkill /T kills the tree; elsewhere: SIGKILL.
			if runtime.GOOS == "windows" {
				return exec.Command("taskkill", "/PID", fmt.Sprintf("%d", cmd.Process.Pid), "/T", "/F").Run()
			}
			return cmd.Process.Kill()
		}
		return nil
	}
	rr := diaglog.RunCmd(ctx, root, diaglog.Event{
		Kind:    "process_start",
		Flow:    "system",
		Source:  "codeport.run",
		Action:  "cgc " + strings.Join(args, " "),
		Trigger: "codeport",
		Root:    root,
		Command: append([]string{path}, args...),
		Cwd:     root,
	}, cmd)
	res := RunResult{Command: strings.Join(args, " "), Root: root, Output: cleanOutput(string(rr.Output))}
	if rr.Err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			res.ExitCode = 124
			res.Output = fmt.Sprintf("cgc %s timed out after %s - the code graph is advisory; the operation continues without it",
				strings.Join(args, " "), cgcCommandTimeout)
			return res, nil
		}
		res.ExitCode = rr.ExitCode
		if res.ExitCode == 0 {
			res.ExitCode = 1
		}
		return res, nil
	}
	res.ExitCode = 0
	_ = asJSON
	return res, nil
}

// cgcCommandTimeout bounds a single cgc invocation. A cold cgc index can take
// ~15-20s; anything past this is treated as a timeout and the cgc tree is
// killed, so no Marktrail command can hang on a slow code graph.
const cgcCommandTimeout = 60 * time.Second

// --- v4.12: the test-mode escape hatch ---------------------------------------
//
// The cgc trigger chain (Status -> RefreshProject/Context/VerifyChange) is the
// single biggest cost in the test suite: every engine/ciport test that calls
// StartChange or VerifyChange pays ~15-20s of real cgc index/stats work, which
// pushed "go test ./..." past 500s. The code graph is advisory by design (a
// missing cgc degrades to an install hint everywhere), so the suite can run
// with cgc treated as absent: set MARKTRAIL_TEST_NO_CGC=1 and every cgc probe
// reports "not installed" without shelling out. The trusted checks remain the
// authority; this only skips the optional graph reads.
//
// The CLI never sets this; only tests (or a developer who explicitly wants a
// cgc-free run) set it.

// testNoCGC reports whether the cgc escape hatch is active.
func testNoCGC() bool {
	return os.Getenv("MARKTRAIL_TEST_NO_CGC") == "1"
}

// Index builds (or refreshes) the code graph for root. This is the slow
// command; it is safe to re-run (cgc updates what changed).
func Index(root string, asJSON bool) (RunResult, error) {
	return run(root, asJSON, "index", ".")
}

// Refresh re-indexes the whole workspace (cgc index .) and returns the fresh
// graph statistics. This is the "start triggers cgc" moment: before any code
// is edited the agent refreshes the graph so it knows the entire current
// codebase. Best effort — a missing cgc yields Available=false with the
// install hint, never an error.
func Refresh(root string) GraphStats {
	st := Status()
	if !st.Installed {
		return GraphStats{Message: missingCgcMessage}
	}
	if _, err := Index(root, false); err != nil {
		return GraphStats{Available: false, Message: "cgc index failed: " + err.Error()}
	}
	res, err := Stats(root, false)
	if err != nil || res.ExitCode != 0 {
		msg := res.Output
		if msg == "" {
			msg = "cgc stats failed"
		}
		return GraphStats{Available: false, Message: msg}
	}
	return ParseStats(res.Output)
}

// Find searches symbols by name (cgc find name <query>).
func Find(root, query string, asJSON bool) (RunResult, error) {
	return run(root, asJSON, "find", "name", query)
}

// FindContent searches file contents (cgc find content <query>).
func FindContent(root, query string, asJSON bool) (RunResult, error) {
	return run(root, asJSON, "find", "content", query)
}

// Callers lists the direct callers of a symbol (cgc analyze callers <name>).
func Callers(root, symbol string, asJSON bool) (RunResult, error) {
	return run(root, asJSON, "analyze", "callers", symbol)
}

// Calls lists the direct callees of a symbol (cgc analyze calls <name>).
func Calls(root, symbol string, asJSON bool) (RunResult, error) {
	return run(root, asJSON, "analyze", "calls", symbol)
}

// Chain traces the call chain from one symbol to another
// (cgc analyze chain <from> <to>).
func Chain(root, from, to string, asJSON bool) (RunResult, error) {
	return run(root, asJSON, "analyze", "chain", from, to)
}

// Stats returns the graph statistics (cgc stats).
func Stats(root string, asJSON bool) (RunResult, error) {
	return run(root, asJSON, "stats")
}

// StatsFor returns the per-repository statistics for one project path
// (cgc stats <path>). This is the pointed read: it reports only that
// repository's files/functions/classes, not the whole graph database.
func StatsFor(root, projectPath string, asJSON bool) (RunResult, error) {
	return run(root, asJSON, "stats", projectPath)
}

// IndexProject refreshes the code graph for one project path (cgc index
// <path>). Like StatsFor it is pointed: only that project is indexed.
func IndexProject(root, projectPath string, asJSON bool) (RunResult, error) {
	return run(root, asJSON, "index", projectPath)
}

// ProjectStats is the per-repository graph overview for one project — the
// pointed read "start --project <name>" uses so cgc sees only that project,
// not every folder in the graph database.
type ProjectStats struct {
	// Name is the project name ("" for the resolved root).
	Name string `json:"name,omitempty"`
	// Available reports whether cgc is installed and the graph responded.
	Available bool `json:"available"`
	// Files is the number of indexed files in the project.
	Files int `json:"files"`
	// Functions is the number of indexed functions in the project.
	Functions int `json:"functions"`
	// Classes is the number of indexed classes in the project.
	Classes int `json:"classes"`
	// ImportedModules is the number of modules the project imports.
	ImportedModules int `json:"importedModules"`
	// Raw is the untouched cgc stats output (for agents that want the table).
	Raw string `json:"raw,omitempty"`
	// Message explains the outcome (install hint when cgc is missing).
	Message string `json:"message,omitempty"`
}

// statLineRE2 matches a "│ Metric │ Count │" row of the per-repo cgc stats
// table (Files, Functions, Classes, Imported Modules).
var statLineRE2 = regexp.MustCompile(`│\s*([A-Za-z ]+)\s*│\s*(\d+)\s*│`)

// parseProjectStats extracts the per-repo metric counts from a "cgc stats
// <path>" output table.
func parseProjectStats(out string) ProjectStats {
	p := ProjectStats{Available: true, Raw: out}
	for _, m := range statLineRE2.FindAllStringSubmatch(out, -1) {
		n := 0
		for _, r := range m[2] {
			n = n*10 + int(r-'0')
		}
		switch strings.ToLower(strings.TrimSpace(m[1])) {
		case "files":
			p.Files = n
		case "functions":
			p.Functions = n
		case "classes":
			p.Classes = n
		case "imported modules":
			p.ImportedModules = n
		}
	}
	return p
}

// RefreshProject re-indexes one project (cgc index <path>) and returns its
// per-repository statistics. This is the pointed "start --project <name>"
// trigger: cgc reads only that project, not every folder in the database.
// Best effort — a missing cgc yields Available=false with the install hint.
func RefreshProject(root, projectPath, name string) ProjectStats {
	st := Status()
	if !st.Installed {
		return ProjectStats{Name: name, Message: missingCgcMessage}
	}
	if _, err := IndexProject(root, projectPath, false); err != nil {
		return ProjectStats{Name: name, Available: false, Message: "cgc index failed: " + err.Error()}
	}
	res, err := StatsFor(root, projectPath, false)
	if err != nil || res.ExitCode != 0 {
		msg := res.Output
		if msg == "" {
			msg = "cgc stats failed"
		}
		return ProjectStats{Name: name, Available: false, Message: msg}
	}
	p := parseProjectStats(res.Output)
	p.Name = name
	return p
}

// --- v4.9: CodeGraphContext integration ------------------------------------
//
// When cgc is available, Marktrail uses the code graph at three moments:
// before code is created (Context, so the agent knows the whole codebase),
// after code is changed (VerifyChange, so the change is confirmed to have
// landed), and on user request (the "code context" CLI subcommand). All three
// degrade gracefully when cgc is missing.

// GraphStats is the parsed shape of "cgc stats" — the codebase overview an
// agent reads before touching code.
type GraphStats struct {
	// Available reports whether cgc is installed and the graph responded.
	Available bool `json:"available"`
	// Repositories is the number of repositories in the graph.
	Repositories int `json:"repositories"`
	// Files is the number of indexed files.
	Files int `json:"files"`
	// Functions is the number of indexed functions.
	Functions int `json:"functions"`
	// Classes is the number of indexed classes.
	Classes int `json:"classes"`
	// Interfaces is the number of indexed interfaces.
	Interfaces int `json:"interfaces"`
	// Structs is the number of indexed structs.
	Structs int `json:"structs"`
	// Enums is the number of indexed enums.
	Enums int `json:"enums"`
	// Modules is the number of indexed modules.
	Modules int `json:"modules"`
	// Raw is the untouched cgc stats output (for agents that want the table).
	Raw string `json:"raw,omitempty"`
	// Message explains the outcome (install hint when cgc is missing).
	Message string `json:"message,omitempty"`
}

// statLineRE matches a "│ Metric │ Count │" row of the cgc stats table.
var statLineRE = regexp.MustCompile(`│\s*([A-Za-z]+)\s*│\s*(\d+)\s*│`)

// ParseStats extracts the metric counts from a cgc stats output table.
func ParseStats(out string) GraphStats {
	g := GraphStats{Available: true, Raw: out}
	for _, m := range statLineRE.FindAllStringSubmatch(out, -1) {
		n := 0
		for _, r := range m[2] {
			n = n*10 + int(r-'0')
		}
		switch m[1] {
		case "Repositories":
			g.Repositories = n
		case "Files":
			g.Files = n
		case "Functions":
			g.Functions = n
		case "Classes":
			g.Classes = n
		case "Interfaces":
			g.Interfaces = n
		case "Structs":
			g.Structs = n
		case "Enums":
			g.Enums = n
		case "Modules":
			g.Modules = n
		}
	}
	return g
}

// Context returns the codebase overview for root: the graph statistics when
// cgc is available, or an install hint when it is not. It never fails — the
// caller decides how to present the result.
func Context(root string) GraphStats {
	st := Status()
	if !st.Installed {
		return GraphStats{Message: missingCgcMessage}
	}
	res, err := Stats(root, false)
	if err != nil || res.ExitCode != 0 {
		msg := res.Output
		if msg == "" {
			msg = "cgc stats failed"
		}
		return GraphStats{Available: false, Message: msg}
	}
	return ParseStats(res.Output)
}

// VerifyChangeResult is the outcome of the post-change code-graph check.
type VerifyChangeResult struct {
	// Available reports whether the check could run (cgc installed + graph ok).
	Available bool `json:"available"`
	// Passed reports whether the change's files are present in the graph.
	Passed bool `json:"passed"`
	// FilesChecked is the number of entry files looked up.
	FilesChecked int `json:"filesChecked"`
	// FilesFound is the number of those files present in the graph.
	FilesFound int `json:"filesFound"`
	// Missing names the entry files the graph does not know about.
	Missing []string `json:"missing,omitempty"`
	// Stats is the graph overview the check ran against.
	Stats GraphStats `json:"stats"`
	// Message explains the outcome.
	Message string `json:"message"`
}

// IndexFile indexes a single file into the code graph (cgc index <file>).
// It is the per-file presence check the post-change verification uses: a
// file that indexes cleanly is in the graph. Returns the raw cgc output.
func IndexFile(root, file string, asJSON bool) (RunResult, error) {
	return run(root, asJSON, "index", file)
}

// VerifyChange runs the post-change code-graph check for an entry: it looks
// up each file the entry touched in the code graph and confirms the change
// landed as expected (the files are indexed). When cgc is missing or the
// graph is unavailable the check is skipped (Available=false) and the
// message says why — the trusted checks remain the authority.
//
// The check is deliberately strict about an accidentally-completed gate: an
// empty or degenerate graph (0 files) fails the check rather than passing it,
// so a gate can never "complete" against a graph that was never built.
func VerifyChange(root string, files []string) VerifyChangeResult {
	out := VerifyChangeResult{}
	st := Status()
	if !st.Installed {
		out.Message = missingCgcMessage + " — code-graph check skipped"
		return out
	}
	g := Context(root)
	out.Stats = g
	if !g.Available {
		out.Message = "code graph unavailable (" + g.Message + ") — check skipped"
		return out
	}
	// Guard against an accidentally-completed gate: a graph with no indexed
	// files is degenerate (the index was never built or was wiped). Passing
	// the check against it would let a gate "complete" with no real code in
	// the graph, so it fails loudly instead.
	if g.Files == 0 {
		out.Available = true
		out.Passed = false
		out.Message = "code-graph check failed: the code graph is empty (0 indexed files) - the gate cannot complete against an empty graph; run 'marktrail code index' to rebuild, or 'marktrail deps --install cgc' to install code graph context if missing"
		return out
	}
	out.Available = true
	out.FilesChecked = len(files)
	var missing []string
	for _, f := range files {
		// The honest presence check: index the file into the graph. A file
		// that indexes cleanly (exit 0) is in the graph; a failure means the
		// graph does not know it (or the file is gone). This is a presence
		// check, not a content check — the trusted checks own correctness.
		res, err := IndexFile(root, f, false)
		if err != nil || res.ExitCode != 0 {
			missing = append(missing, f)
		} else {
			out.FilesFound++
		}
	}
	out.Missing = missing
	out.Passed = len(missing) == 0
	if out.Passed {
		out.Message = fmt.Sprintf("code-graph check passed: all %d changed file(s) are in the graph", out.FilesChecked)
	} else {
		out.Message = fmt.Sprintf("code-graph check: %d of %d changed file(s) found in the graph; missing: %s",
			out.FilesFound, out.FilesChecked, strings.Join(missing, ", "))
	}
	return out
}

// Dead lists dead-code candidates (cgc analyze dead-code).
func Dead(root string, asJSON bool) (RunResult, error) {
	return run(root, asJSON, "analyze", "dead-code")
}

// Doctor checks the cgc environment (cgc doctor).
func Doctor(root string, asJSON bool) (RunResult, error) {
	return run(root, asJSON, "doctor")
}

// bannerPrefixes are the startup lines cgc prints before its real output
// (config load, database resolution, service init). Marktrail strips them so
// the envelope and the table stay clean; the real output follows.
var bannerPrefixes = []string{
	"Loaded configuration from:",
	"Using database:",
	"Resolving context...",
	"Initializing services and database connection...",
	"Services initialized.",
}

// cleanOutput drops cgc's startup banner lines and trims the result.
func cleanOutput(s string) string {
	lines := strings.Split(s, "\n")
	kept := lines[:0]
	for _, ln := range lines {
		trimmed := strings.TrimSpace(ln)
		skip := false
		for _, p := range bannerPrefixes {
			if strings.HasPrefix(trimmed, p) {
				skip = true
				break
			}
		}
		if !skip {
			kept = append(kept, ln)
		}
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}
