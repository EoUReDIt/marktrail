// Package feedbackport is the Marktrail v4.13 feedback / bug-report intake
// layer. As a version-control tool Marktrail needs a way to open a bug report
// or piece of feedback — the equivalent of a pull-request discussion — and
// have it become a tracked change (a CHG entry).
//
// Three intake paths, all converging on one CHG:
//
//  1. agent-message (SAMP v1): an external agent (Claude, Cursor, an AI
//     assistant, ...) sends a message addressed to "marktrail" over the
//     file-based SAMP protocol (https://github.com/slima4/agent-message —
//     append-only JSONL logs, no server, no daemon). Marktrail PULLS the
//     inbox on command (no watcher, no daemon — it stays a CLI) and turns each
//     addressed message into a CHG.
//  2. no agent-message: when the tool is not installed, Marktrail still writes
//     the CHG and asks the user to install it. The FIRST yes/no answer is
//     recorded; on "no" Marktrail never re-prompts — it only reports the
//     agent-message situation when the user next asks about agent / AI-agent
//     bug reporting (the answer is remembered until re-prompted on the same
//     topic).
//  3. direct: the user opens a feedback report via the CLI
//     ("marktrail feedback ...") or the web UI; it becomes a CHG.
//
// Like every other port package, feedbackport degrades gracefully when the
// external tool (agent-message) is missing: it reports the install hint instead
// of failing. The SAMP inbox is read by shelling out to the installed
// agent-message wrapper ("inbox raw" → one JSON object per line); Marktrail
// never writes to the SAMP logs (it is a reader here, not a sender).
package feedbackport

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Message is one SAMP v1 inbox message (the fields Marktrail cares about).
// SAMP messages are JSON objects on their own line in log-<from>.jsonl; the
// "inbox raw" mode of the agent-message wrapper prints exactly these.
type Message struct {
	// ID is the content-addressed 16-hex SAMP id.
	ID string `json:"id"`
	// TS is the Unix epoch seconds (UTC).
	TS int64 `json:"ts"`
	// From is the sender alias.
	From string `json:"from"`
	// To is the recipient alias (Marktrail filters on this == Recipient).
	To string `json:"to"`
	// Thread groups related messages.
	Thread string `json:"thread"`
	// Body is the message body (may contain newlines / code fences).
	Body string `json:"body"`
}

// Recipient is the SAMP alias Marktrail listens on. Agents send feedback with
// "to: marktrail" (e.g. echo "bug: ..." | py -3 %USERPROFILE%\.agent-message-cmd
// send marktrail).
const Recipient = "marktrail"

// Status reports whether the agent-message tool is available.
type StatusInfo struct {
	// Installed reports whether the agent-message wrapper is reachable.
	Installed bool `json:"installed"`
	// Version is the wrapper version ("" when not installed).
	Version string `json:"version,omitempty"`
	// Path is the resolved wrapper command ("" when not installed).
	Path string `json:"path,omitempty"`
	// MessageDir is the SAMP message directory ("" when unknown).
	MessageDir string `json:"messageDir,omitempty"`
}

// wrapperCandidates are the known locations of the agent-message wrapper. The
// first one that exists wins. This mirrors the Odin Eyes registration
// (components.agent-message.wrapper).
func wrapperCandidates() []string {
	var cands []string
	if home, err := os.UserHomeDir(); err == nil {
		cands = append(cands, filepath.Join(home, ".agent-message-cmd"))
	}
	// Also allow an explicit override.
	if v := os.Getenv("AGENT_MESSAGE_CMD"); v != "" {
		cands = append([]string{v}, cands...)
	}
	return cands
}

// pythonExe returns the Python launcher to run the wrapper with.
func pythonExe() string {
	if runtime.GOOS == "windows" {
		return "py"
	}
	return "python3"
}

// Status probes the agent-message installation.
func Status() StatusInfo {
	for _, w := range wrapperCandidates() {
		if _, err := os.Stat(w); err != nil {
			continue
		}
		py := pythonExe()
		out, err := exec.Command(py, "-3", w, "--version").Output()
		info := StatusInfo{Installed: true, Path: w, MessageDir: messageDir()}
		if err == nil {
			info.Version = strings.TrimSpace(strings.Split(string(out), "\n")[0])
		}
		return info
	}
	return StatusInfo{MessageDir: messageDir()}
}

// messageDir resolves the SAMP message directory. Resolution order (v4.14):
//
//  1. messageDirOverride — an explicit per-project mailbox (each project owns
//     ONE message folder; Marktrail sets this when reading a project's inbox
//     so the agent-message tool only manages that project's mailbox).
//  2. AGENT_MESSAGE_DIR — the agent-message wrapper's own env override.
//  3. XDG_STATE_HOME/agent-message, else ~/.local/state/agent-message.
//
// The override is resolved by the caller (engine/layout) and passed in; this
// package never writes to it.
var messageDirOverride string

// SetMessageDirOverride records the per-project message folder for the next
// PullInbox call (empty clears it). The engine sets it from the ledger config
// (config.json messageFolder) so the agent-message wrapper reads the mailbox
// of the project being looked at — not the global shared mailbox.
func SetMessageDirOverride(dir string) {
	messageDirOverride = strings.TrimSpace(dir)
}

// messageDir resolves the SAMP message directory (see SetMessageDirOverride).
func messageDir() string {
	if messageDirOverride != "" {
		return messageDirOverride
	}
	if v := os.Getenv("AGENT_MESSAGE_DIR"); v != "" {
		return v
	}
	if v := os.Getenv("XDG_STATE_HOME"); v != "" {
		return filepath.Join(v, "agent-message")
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".local", "state", "agent-message")
	}
	return ""
}

const missingMessage = "agent-message is not installed — install it for cross-tool agent feedback: git clone https://github.com/slima4/agent-message && bash install.sh  (see the Odin Eyes registry, components.agent-message)"

// InstallHint is the guidance shown when agent-message is missing.
func InstallHint() string {
	return missingMessage
}

// InboxResult is the outcome of an inbox pull.
type InboxResult struct {
	// Installed reports whether agent-message was available to read.
	Installed bool `json:"installed"`
	// Messages are the inbox messages addressed to Marktrail (Recipient).
	Messages []Message `json:"messages"`
	// Output is the raw wrapper output (for diagnostics / the install hint).
	Output string `json:"output,omitempty"`
	// ExitCode is the wrapper's exit status (127 when not installed).
	ExitCode int `json:"exitCode"`
}

// PullInbox reads the SAMP inbox via the agent-message wrapper ("inbox raw")
// and returns the messages addressed to Marktrail. When agent-message is
// missing, the result carries the install hint instead of an error. Other
// recipients' messages are filtered out — Marktrail only consumes feedback
// addressed to it.
func PullInbox() (InboxResult, error) {
	st := Status()
	if !st.Installed {
		return InboxResult{Installed: false, Output: missingMessage, ExitCode: 127}, nil
	}
	py := pythonExe()
	// The wrapper resolves the reader alias from a .agent-message file in the
	// current directory (else the directory's basename). Marktrail's alias is
	// "marktrail", so run the wrapper from a temp dir whose .agent-message says
	// "marktrail" — otherwise the wrapper filters the inbox to the wrong alias
	// and returns nothing addressed to Marktrail. (The wrapper's inbox only
	// shows messages addressed to the CALLER's alias.)
	aliasDir, err := os.MkdirTemp("", "marktrail-am-")
	if err != nil {
		return InboxResult{}, err
	}
	defer os.RemoveAll(aliasDir)
	if err := os.WriteFile(filepath.Join(aliasDir, ".agent-message"), []byte(Recipient), 0o644); err != nil {
		return InboxResult{}, err
	}
	// Bound the read so a slow or hung wrapper can never stall the command
	// (the v4.9 hang-fix pattern). The wrapper is a local file scan; it should
	// never take long.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, py, "-3", st.Path, "inbox", "raw")
	cmd.Dir = aliasDir
	// v4.14: point the wrapper at the project's OWN message folder when one is
	// set (the engine records it in config.json messageFolder). Without this the
	// wrapper would read the global shared mailbox; with it, agent-message only
	// manages the mailbox of the project being looked at.
	if md := messageDir(); md != "" {
		cmd.Env = append(os.Environ(), "AGENT_MESSAGE_DIR="+md)
	}
	out, err := cmd.Output()
	res := InboxResult{Installed: true, Output: strings.TrimSpace(string(out))}
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			res.ExitCode = -1
			res.Output = "agent-message inbox read timed out after 15s"
			return res, nil
		}
		if ee, ok := err.(*exec.ExitError); ok {
			res.ExitCode = ee.ExitCode()
		} else {
			return res, err
		}
	}
	// Parse each JSON line; keep only messages addressed to Marktrail.
	res.Messages = parseInboxMessages(res.Output)
	return res, nil
}

// parseInboxMessages parses the "inbox raw" output (one JSON object per line)
// and returns only the messages addressed to Recipient. Non-JSON lines (status
// banners) and messages for other recipients are skipped. Extracted so the
// filtering is unit-testable without a real agent-message install.
func parseInboxMessages(output string) []Message {
	var msgs []Message
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var m Message
		if json.Unmarshal([]byte(line), &m) != nil {
			continue // not a JSON message line (e.g. a status banner) — skip
		}
		if m.To != Recipient {
			continue // addressed to someone else — not Marktrail feedback
		}
		msgs = append(msgs, m)
	}
	return msgs
}
