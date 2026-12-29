// Engine orchestrator-connection flow (v4.14): the ordered steps an
// orchestrator (agent, IDE, human-driven tool) walks when it connects to a
// project and reviews it. The sequence is a CONTRACT — the same steps for
// every orchestrator — while the identities stay swappable (v4.10 design rule:
// the pipeline records who drove it, never trusts it).
//
// Steps, in order:
//
//  1. quality   — run cgc (the code graph) over the change's files. The graph
//                 result is a signal, never a verdict.
//  2. inbox     — read the project's OWN agent-message mailbox (per-project
//                 message folder, v4.14) and compare the messages against the
//                 cgc result and the user's prompt / feedback.
//  3. decide    — when a conflict is found, decide where it goes: an IDE
//                 orchestrator hands the conflict to the user's inbox via a
//                 plugin (concept — the plugin is not built yet), otherwise
//                 Marktrail asks the user directly.
//
// The conflict detector is deliberately conservative: it flags a message (or
// prompt) only when its own words contradict the cgc signal. A mismatch is a
// question for the human, never a blocker — the human gate (humanOnlyLand) is
// the only authority.
//
// The flow lives in the engine (not ciport) because it needs the ledger
// (config, events), the feedback intake and the ICM context — all engine
// owned. ciport stays the pipeline package and never imports the engine's
// feedback side (no import cycle).
package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"marktrail/internal/codeport"
	"marktrail/internal/feedbackport"
	"marktrail/internal/layout"
	"marktrail/internal/paths"
)

// ConflictSource names the side a conflict is detected on.
type ConflictSource string

const (
	// ConflictSourceMessage: an agent-message report contradicts a signal.
	ConflictSourceMessage ConflictSource = "agent-message"
	// ConflictSourcePrompt: the user's prompt / feedback contradicts a signal.
	ConflictSourcePrompt ConflictSource = "user-prompt"
)

// Conflict is one detected disagreement between signals. It is reported to the
// user for a decision — Marktrail never resolves it on its own.
type Conflict struct {
	// Source is the side the conflict was detected on.
	Source ConflictSource `json:"source"`
	// Detail explains the disagreement in one line.
	Detail string `json:"detail"`
	// MessageID is the SAMP message id when Source is ConflictSourceMessage
	// ("" otherwise).
	MessageID string `json:"messageId,omitempty"`
}

// Orchestrator identifies who is driving the connection. It mirrors
// ciport.Orchestrator (free-form, recorded never trusted) but is defined here
// to keep the engine free of a ciport import (the flow lives in the engine).
type Orchestrator struct {
	// Name is the orchestrator's short identity (e.g. "agent", "human").
	Name string `json:"name"`
	// Detail is the concrete driver (e.g. "claude", "vscode", "michael").
	Detail string `json:"detail,omitempty"`
}

// String renders the orchestrator for logs and events.
func (o Orchestrator) String() string {
	if o.Detail == "" {
		return o.Name
	}
	return o.Name + ":" + o.Detail
}

// ConnectResult is the outcome of one orchestrator connection (ConnectProject).
type ConnectResult struct {
	// Orchestrator is who connected (recorded, never trusted).
	Orchestrator Orchestrator `json:"orchestrator"`
	// Quality is the cgc code-graph stage summary.
	Quality QualitySummary `json:"quality"`
	// Messages are the inbox messages read from the project's mailbox.
	Messages []FeedbackReport `json:"messages"`
	// Conflicts are the detected disagreements (empty when none).
	Conflicts []Conflict `json:"conflicts"`
	// Decision is how the conflicts were routed: "user" (Marktrail asks the
	// user), "ide-inbox" (handed to an IDE plugin inbox — concept, v4.14) or
	// "none" (no conflicts).
	Decision string `json:"decision"`
	// Detail explains the decision in one line.
	Detail string `json:"detail,omitempty"`
}

// QualitySummary is the cgc quality stage's outcome in connection terms.
type QualitySummary struct {
	// Available reports whether cgc could run (installed + graph responded).
	Available bool `json:"available"`
	// Passed reports whether every changed file is in the graph.
	Passed bool `json:"passed"`
	// FilesMissing lists changed files the graph does not know (max 10).
	FilesMissing []string `json:"filesMissing,omitempty"`
	// Message is the one-line outcome.
	Message string `json:"message"`
}

// ConnectOutcome is the engine-level result of an orchestrator connection.
type ConnectOutcome struct {
	// Connect is the connection-flow result (steps 1-4).
	Connect ConnectResult `json:"connect"`
	// MessageFolder is the project's per-project agent-message mailbox.
	MessageFolder string `json:"messageFolder"`
	// ICMContext is the project's ICM context information (the user's prompt +
	// CHG identifiers attached to the project context). May be empty when the
	// project has no ICM/ folder.
	ICMContext ICMContextInfo `json:"icmContext"`
}

// ICMContextInfo reports the project's ICM context state (v4.14). The ICM
// folder is INFORMATION, never a verdict: it speeds up development when it is
// accurate, but it can be stale, so every agent reads it with that caution.
type ICMContextInfo struct {
	// HasICM reports whether the project has an ICM/ folder.
	HasICM bool `json:"hasICM"`
	// Path is the ICM folder path ("" when absent).
	Path string `json:"path,omitempty"`
	// Files lists the ICM files found (up to 20).
	Files []string `json:"files,omitempty"`
	// ContextText is the concatenated ICM context (truncated, max ~4 KB) for
	// an agent to read before touching code.
	ContextText string `json:"contextText,omitempty"`
}

// EnsureOrRecordMessageFolder creates the project's message folder when it is
// missing and records its location in config.json. Returns the folder path,
// whether it was just created, and any error. Existing folders are reused and
// the config keeps pointing at them (idempotent).
//
// v4.14 design: the message folder is a mailbox for agent feedback — a signal
// source, not the ledger. Nothing is ever deleted from it, and its contents are
// never treated as authoritative.
func EnsureOrRecordMessageFolder(root, actor string) (string, bool, error) {
	dir, created, err := layout.EnsureMessageFolder(root)
	if err != nil {
		return dir, created, err
	}
	cfg := readConfig(root)
	if cfg.MessageFolder != "" && cfg.MessageFolder == dir && !created {
		return dir, false, nil // already recorded and unchanged
	}
	err = paths.WithLedgerLock(root, func() error {
		cfg := readConfig(root)
		cfg.MessageFolder = dir
		return writeConfig(root, cfg)
	})
	if err != nil {
		return dir, created, err
	}
	if created {
		appendEvent(root, "message_folder_created", nil, actorOr(actor),
			fmt.Sprintf("Created the project message folder %s (v4.14: per-project agent-message mailbox)", dir), nil)
	}
	appendEvent(root, "message_folder_recorded", nil, actorOr(actor),
		fmt.Sprintf("Recorded the project message folder location: %s", dir), nil)
	return dir, created, nil
}

// ProjectMessageFolder returns the recorded per-project message folder for the
// ledger ("" when none is recorded — the global mailbox applies). Used by the
// CLI feedback pull to read the project's OWN inbox (v4.14).
func ProjectMessageFolder(root string) string {
	return readConfig(root).MessageFolder
}

// ReadICMContext reads the project's ICM context (if any). It returns the
// folder info plus the concatenated context text. Missing ICM/ is a normal
// state (HasICM=false), not an error.
func ReadICMContext(root string) ICMContextInfo {
	icm := filepath.Join(root, "ICM")
	info := ICMContextInfo{Path: icm}
	entries, err := os.ReadDir(icm)
	if err != nil {
		return info // no ICM/ folder (or unreadable): normal state
	}
	info.HasICM = true
	var sb strings.Builder
	count := 0
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info.Files = append(info.Files, e.Name())
		if len(info.Files) > 20 {
			break
		}
		data, err := os.ReadFile(filepath.Join(icm, e.Name()))
		if err != nil {
			continue
		}
		text := string(data)
		// Truncate the context so a huge ICM tree cannot bloat an agent's
		// context window.
		if len(text) > 4096 {
			text = text[:4096] + "\n…(truncated — read the file directly)\n"
		}
		if sb.Len() > 0 {
			sb.WriteString("\n\n--- " + e.Name() + " ---\n\n")
		}
		sb.WriteString(text)
		count++
		if count >= 5 {
			break
		}
	}
	info.ContextText = sb.String()
	return info
}

// ConnectProject is the full orchestrator connection flow (v4.14):
//
//  1. ensure + record the project's message folder (config.json).
//  2. run the connection flow (cgc quality → inbox read → compare → decide).
//  3. read the project's ICM context (information, never a verdict).
//  4. record the outcome as a ledger event (the orchestrator identity is
//     recorded, never trusted).
//
// changeID may be "" (standalone connection: no entry). prompt is the user's
// instruction / feedback for this connection; it is compared against the other
// signals and attached to the project's ICM context (PROMPT.md) so the user can
// review it (v4.14: the prompt + CHG identifier live in the ICM workspace for
// all agents to see).
//
// projectRoots is the lowercased project-name → root map from the registry,
// used by the misplaced-entry check (step 0). The engine cannot import the
// projects registry (projects imports engine), so the caller (the CLI) builds
// it and hands it over — an empty map simply skips the check.
func ConnectProject(root, changeID, actor string, orchestrator Orchestrator, prompt string, projectRoots map[string]string) (ConnectOutcome, error) {
	out := ConnectOutcome{}

	// Step 1: ensure + record the project's message folder.
	folder, _, err := EnsureOrRecordMessageFolder(root, actor)
	if err != nil {
		return out, err
	}
	out.MessageFolder = folder
	// Point the feedback reader at the project's mailbox for this connection
	// (the per-project override; cleared when the connection ends).
	feedbackport.SetMessageDirOverride(folder)
	defer feedbackport.SetMessageDirOverride("")

	// Step 2: the connection flow (cgc → inbox → compare → decide).
	out.Connect = connectFlow(root, changeID, actor, orchestrator, prompt, projectRoots)

	// Step 3: read the ICM context (information, never a verdict).
	out.ICMContext = ReadICMContext(root)

	// v4.14: attach the user's prompt to the project's ICM context. The prompt
	// + CHG identifier become information every agent reads — never a verdict.
	// When the project has no ICM/ workspace, scaffold the recommended layout
	// first (the note needs a home, and the layout is well-shaped from the
	// start).
	if !out.ICMContext.HasICM {
		// No ICM folder (or empty): scaffold the recommended folders so the
		// note has a home and the project layout is well-shaped.
		if _, _, serr := layout.Scaffold(root); serr == nil {
			out.ICMContext = ReadICMContext(root)
		}
	}
	if err := attachPromptNote(root, actor, changeID, prompt); err != nil {
		// A failed note write never breaks the connection.
		appendEvent(root, "orchestrator_connected", nil, actorOr(actor),
			"Could not attach the prompt note to the ICM context: "+err.Error(), nil)
	} else if !out.ICMContext.HasICM {
		// The note was written but the context was read before it existed —
		// re-read so the outcome reports the fresh ICM state.
		out.ICMContext = ReadICMContext(root)
	}

	// Step 4: record the outcome. The orchestrator identity is recorded, never
	// trusted (v4.10 design rule).
	meta := map[string]interface{}{
		"orchestrator": orchestrator.String(),
		"changeId":     changeID,
		"decision":     out.Connect.Decision,
		"conflicts":    len(out.Connect.Conflicts),
		"messages":     len(out.Connect.Messages),
	}
	appendEvent(root, "orchestrator_connected", nil, actorOr(actor),
		fmt.Sprintf("Orchestrator %s connected (change %q): decision=%s, conflicts=%d, messages=%d",
			orchestrator.String(), changeID, out.Connect.Decision, len(out.Connect.Conflicts), len(out.Connect.Messages)),
		meta)
	return out, nil
}

// connectFlow runs the ordered connection steps (cgc → inbox → compare →
// decide). It is the core of ConnectProject, split out for clarity and
// testability. projectRoots is the registry's name → root map (empty = skip
// the misplaced-entry check); the engine cannot import the projects registry.
func connectFlow(root, changeID, actor string, orchestrator Orchestrator, prompt string, projectRoots map[string]string) ConnectResult {
	res := ConnectResult{Orchestrator: orchestrator}

	// Step 0: detect if the change entry is in the wrong ledger/project.
	// This can happen when a CHG about project X was created while the CLI
	// silently resolved to project Y's ledger, putting X's history in Y's book.
	if changeID != "" && len(projectRoots) > 0 {
		misplaced := DetectMisplacedEntries(root, projectRoots)
		if len(misplaced) > 0 {
			for _, m := range misplaced {
				res.Conflicts = append(res.Conflicts, Conflict{
					Source:    "misplaced_entry",
					Detail:    m.Reason,
					MessageID: m.Entry.Frontmatter.ID,
				})
			}
			res.Decision = "user"
			res.Detail = fmt.Sprintf("%d misplaced entry/entries detected — the change entry is in the wrong ledger. Use 'marktrail repair' or 'marktrail chg move' to fix.", len(misplaced))
			return res
		}
	}

	// Step 1: cgc quality over the change's files.
	qc := codeport.Status()
	if !qc.Installed {
		res.Quality = QualitySummary{Available: false, Message: "cgc not installed — quality signal unavailable (advisory)"}
	} else if changeID == "" {
		res.Quality = QualitySummary{Available: false, Message: "no change id — quality signal skipped (advisory)"}
	} else {
		files, _ := EntryFilesForCI(root, changeID)
		vr := codeport.VerifyChange(root, files)
		res.Quality = QualitySummary{
			Available:    vr.Available,
			Passed:       vr.Passed,
			FilesMissing: qualityFilesMissing(vr),
			Message:      vr.Message,
		}
	}

	// Step 2: read the project's OWN agent-message mailbox (the per-project
	// override was set by ConnectProject). PullAgentMessageFeedback returns the
	// created CHG entries plus the raw inbox result (which carries the messages).
	_, inbox, err := PullAgentMessageFeedback(root)
	if err != nil {
		// A broken inbox read is never a failure of the connection: report it
		// and continue with the remaining steps.
		res.Conflicts = append(res.Conflicts, Conflict{
			Source: ConflictSourceMessage,
			Detail: "inbox read failed: " + err.Error(),
		})
	} else {
		for _, m := range inbox.Messages {
			res.Messages = append(res.Messages, FeedbackReport{
				Body:      m.Body,
				Title:     FeedbackReport{Body: m.Body}.TitleFrom(),
				Source:    FeedbackSourceAgentMessage,
				Sender:    m.From,
				Thread:    m.Thread,
				MessageID: m.ID,
			})
		}
	}

	// Step 3: compare the three signals (messages, cgc, prompt).
	res.Conflicts = append(res.Conflicts, detectConflicts(res.Quality, res.Messages, prompt)...)

	// Step 4: route the conflicts. An IDE orchestrator (VS Code & friends)
	// would hand the conflict to the user's inbox via a plugin (v4.14 concept —
	// the plugin is not built; flagged here so a future plugin can pick it up).
	// Everyone else (agents, CLIs, humans) is asked directly.
	if len(res.Conflicts) == 0 {
		res.Decision = "none"
		res.Detail = "no conflicts — signals agree"
		return res
	}
	if isIDEOrchestrator(orchestrator) {
		res.Decision = "ide-inbox"
		res.Detail = "conflicts recorded for the IDE inbox plugin (concept, v4.14: the plugin is not built yet — the conflicts are still reported to the user)"
		return res
	}
	res.Decision = "user"
	res.Detail = "conflicts need the user's decision (Marktrail never resolves them on its own)"
	return res
}

// isIDEOrchestrator reports whether the orchestrator is a human-based IDE
// (VS Code, Cursor, fresh, ...). Only IDE orchestrators route conflicts to the
// IDE-inbox plugin; everything else is asked directly.
func isIDEOrchestrator(o Orchestrator) bool {
	if o.Detail == "" {
		return false
	}
	d := strings.ToLower(o.Detail)
	for _, ide := range []string{"vscode", "vs-code", "cursor", "fresh", "ide", "jetbrains", "intellij", "windsurf", "zed"} {
		if strings.Contains(d, ide) {
			return true
		}
	}
	return false
}

// qualityFilesMissing extracts the missing-file list from a VerifyChangeResult
// message (best effort — the message is the only place the files are named).
func qualityFilesMissing(vr codeport.VerifyChangeResult) []string {
	var out []string
	idx := strings.Index(vr.Message, "missing: ")
	if idx == -1 {
		return out
	}
	rest := vr.Message[idx+len("missing: "):]
	for _, f := range strings.Split(rest, ", ") {
		f = strings.TrimSpace(f)
		if f != "" {
			out = append(out, f)
		}
		if len(out) >= 10 {
			break
		}
	}
	return out
}

// detectConflicts compares the three signals and reports disagreements. The
// detector is conservative: it flags a message (or prompt) only when its own
// words contradict the cgc signal. A signal that cannot be computed (cgc
// absent, no change) never produces a conflict.
func detectConflicts(quality QualitySummary, messages []FeedbackReport, prompt string) []Conflict {
	var out []Conflict
	if !quality.Available {
		// No code-graph signal: nothing to contradict. (A cgc failure is not a
		// conflict — it is an unavailable signal.)
		return out
	}
	for _, m := range messages {
		// The message and the graph AGREE when the message's claim matches the
		// graph verdict: a problem-claiming message agrees with a failing
		// graph (Passed=false), a fine-claiming message agrees with a healthy
		// graph (Passed=true). Disagreement is a conflict.
		if saysProblem(m.Body) == !quality.Passed {
			continue // message and graph agree — no conflict
		}
		out = append(out, Conflict{
			Source:    ConflictSourceMessage,
			MessageID: m.MessageID,
			Detail:    conflictDetail(m.Body, quality),
		})
	}
	// The prompt side mirrors the message loop: a prompt disagrees with the
	// graph when its problem claim does not match the graph verdict (a
	// problem-claiming prompt disagrees with a healthy graph; a fine-claiming
	// prompt disagrees with a failing graph). Disagreement is a conflict.
	if prompt != "" && saysProblem(prompt) == quality.Passed {
		out = append(out, Conflict{
			Source: ConflictSourcePrompt,
			Detail: conflictDetail(prompt, quality),
		})
	}
	return out
}

// conflictDetail renders the one-line disagreement explanation.
func conflictDetail(text string, quality QualitySummary) string {
	low := strings.ToLower(strings.TrimSpace(text))
	if len(low) > 60 {
		low = low[:57] + "…"
	}
	if quality.Passed {
		return "the report says a problem exists, but the code graph reports the change healthy — which is right? (report: \"" + low + "\")"
	}
	missing := "the report says no problem, but the code graph reports missing files"
	if len(quality.FilesMissing) > 0 {
		missing += " (" + strings.Join(quality.FilesMissing, ", ") + ")"
	}
	return missing + " — which is right? (report: \"" + low + "\")"
}

// saysProblem reports whether text claims a problem exists. It is intentionally
// coarse: a conflict is a question for the human, never a verdict. The word
// list is deliberately narrow — "issue" and "problem" are ambiguous (people
// say "no issue" and "no problem"), so they are NOT treated as problem claims.
func saysProblem(lowered string) bool {
	problem := []string{"broken", "crash", "fails", "failed", "bug", "error", "wrong", "doesn't work", "does not work", "fix ", "broken build", "missing"}
	for _, w := range problem {
		if strings.Contains(lowered, w) {
			return true
		}
	}
	return false
}

// attachPromptNote writes the user's prompt + CHG identifier into the ICM
// workspace as a note (PROMPT.md). The note is information for every agent:
// the user can review whether their prompt was exact or incorrect and edit it,
// and the edit is available to all agents. Never overwrites a PROMPT.md that
// already carries a different prompt (the user's edits win).
func attachPromptNote(root, actor, changeID, prompt string) error {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return nil // nothing to attach
	}
	icmDir := filepath.Join(root, "ICM")
	notePath := filepath.Join(icmDir, "PROMPT.md")
	header := fmt.Sprintf("# Project prompt (attached by the orchestrator connection, v4.14)\n\n" +
		"Change: %s\nAttached: %s\n\n" +
		"> This file is INFORMATION, never a verdict: it records the user's\n" +
		"> instruction at connection time. If the prompt was not exact or is\n" +
		"> stale, edit it — the edit is available to every agent.\n\n", changeID, "orchestrator connection")
	body := "## Prompt\n\n" + prompt + "\n"
	existing, err := os.ReadFile(notePath)
	if err == nil {
		// A note already exists: append a new section (append-only, the user's
		// edits are never overwritten).
		if strings.Contains(string(existing), prompt) {
			return nil // same prompt already attached — idempotent
		}
		f, aerr := os.OpenFile(notePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if aerr != nil {
			return aerr
		}
		defer f.Close()
		_, werr := f.WriteString("\n---\n\n" + header + body)
		return werr
	}
	if os.IsNotExist(err) {
		// Make sure the ICM folder exists (the note needs it).
		if err := os.MkdirAll(icmDir, 0o755); err != nil {
			return err
		}
		return os.WriteFile(notePath, []byte(header+body), 0o644)
	}
	return err
}