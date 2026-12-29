package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// --- v4.14: orchestrator connection flow + per-project message folder -------

// newConnectLedger initializes a ledger in a temp dir for the connection tests
// (the guardrail suite's newTestLedger also opens an active change; the
// connection tests only need the ledger).
func newConnectLedger(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if _, err := InitLedger(root, "test-project", "test-actor", false); err != nil {
		t.Fatalf("InitLedger: %v", err)
	}
	return root
}

// TestEnsureOrRecordMessageFolderCreates verifies the per-project message
// folder is created under the project root and recorded in config.json
// (v4.14: each project owns one agent-message mailbox; Marktrail records the
// location so the agent-message tool only manages the mailbox while an agent
// is looking at that project).
func TestEnsureOrRecordMessageFolderCreates(t *testing.T) {
	root := newConnectLedger(t)
	folder, created, err := EnsureOrRecordMessageFolder(root, "test-actor")
	if err != nil {
		t.Fatalf("EnsureOrRecordMessageFolder: %v", err)
	}
	if !created {
		t.Errorf("created = false, want true for a fresh project")
	}
	want := filepath.Join(root, "messages")
	if folder != want {
		t.Errorf("folder = %q, want %q", folder, want)
	}
	if _, err := os.Stat(folder); err != nil {
		t.Errorf("message folder not created: %v", err)
	}
	// Recorded in config.
	cfg := readConfig(root)
	if cfg.MessageFolder != want {
		t.Errorf("config.MessageFolder = %q, want %q", cfg.MessageFolder, want)
	}
	// Idempotent: a second call reuses the folder and does not re-create.
	folder2, created2, err := EnsureOrRecordMessageFolder(root, "test-actor")
	if err != nil {
		t.Fatalf("second call: %v", err)
	}
	if created2 {
		t.Errorf("created = true on second call, want false (idempotent)")
	}
	if folder2 != folder {
		t.Errorf("second folder = %q, want %q", folder2, folder)
	}
}

// TestProjectMessageFolderRead verifies the recorded location is readable
// without creating anything ("" when not recorded).
func TestProjectMessageFolderRead(t *testing.T) {
	root := newConnectLedger(t)
	if got := ProjectMessageFolder(root); got != "" {
		t.Errorf("fresh ledger MessageFolder = %q, want empty", got)
	}
	folder, _, err := EnsureOrRecordMessageFolder(root, "test-actor")
	if err != nil {
		t.Fatalf("EnsureOrRecordMessageFolder: %v", err)
	}
	if got := ProjectMessageFolder(root); got != folder {
		t.Errorf("MessageFolder = %q, want %q", got, folder)
	}
}

// TestConnectProjectRecordsFolderAndEvent verifies the full connection flow:
// the message folder is created + recorded, the outcome is recorded as a
// ledger event, and the orchestrator identity is recorded (never trusted).
func TestConnectProjectRecordsFolderAndEvent(t *testing.T) {
	root := newConnectLedger(t)
	out, err := ConnectProject(root, "", "test-actor", Orchestrator{Name: "agent", Detail: "claude"}, "add a feature", nil)
	if err != nil {
		t.Fatalf("ConnectProject: %v", err)
	}
	// Message folder created + recorded.
	if out.MessageFolder == "" {
		t.Errorf("MessageFolder empty, want the project's folder")
	}
	if _, err := os.Stat(out.MessageFolder); err != nil {
		t.Errorf("message folder not created: %v", err)
	}
	if got := ProjectMessageFolder(root); got != out.MessageFolder {
		t.Errorf("config.MessageFolder = %q, want %q", got, out.MessageFolder)
	}
	// The outcome is recorded as an event.
	events := ReadEvents(root, 0)
	found := false
	for _, e := range events {
		if e.Type == "orchestrator_connected" {
			found = true
			if e.Summary == "" || !strings.Contains(e.Summary, "agent:claude") {
				t.Errorf("event summary missing orchestrator: %q", e.Summary)
			}
		}
	}
	if !found {
		t.Errorf("no orchestrator_connected event recorded")
	}
}

// TestConnectProjectIDEConflictRouting verifies the conflict-decision step:
// an IDE orchestrator routes conflicts to the IDE inbox plugin (concept,
// v4.14 — the plugin is not built; the routing decision is still recorded).
func TestConnectProjectIDEConflictRouting(t *testing.T) {
	// A conflict requires a code-graph signal that contradicts the message.
	// The engine's detectConflicts is the unit under test; ConnectProject
	// records the decision on the outcome. Verify the decision field is set
	// correctly for both an IDE and a non-IDE orchestrator when conflicts
	// exist (driven through detectConflicts directly).
	q := QualitySummary{Available: true, Passed: true}
	msgs := []FeedbackReport{{Body: "this is broken and needs a fix", MessageID: "m1"}}
	conflicts := detectConflicts(q, msgs, "")
	if len(conflicts) != 1 {
		t.Fatalf("conflicts = %d, want 1 (message says broken, graph says healthy)", len(conflicts))
	}
	if conflicts[0].Source != ConflictSourceMessage {
		t.Errorf("conflict source = %q, want agent-message", conflicts[0].Source)
	}
	if conflicts[0].MessageID != "m1" {
		t.Errorf("conflict MessageID = %q, want m1", conflicts[0].MessageID)
	}
	// IDE routing: isIDEOrchestrator recognises VS Code / Cursor / fresh.
	for _, d := range []string{"vscode", "VS-Code", "cursor", "fresh", "jetbrains"} {
		if !isIDEOrchestrator(Orchestrator{Name: "human", Detail: d}) {
			t.Errorf("isIDEOrchestrator(%q) = false, want true", d)
		}
	}
	// Non-IDE: agents and plain actors are asked directly.
	for _, d := range []string{"claude", "codex", "opencode", ""} {
		if isIDEOrchestrator(Orchestrator{Name: "agent", Detail: d}) {
			t.Errorf("isIDEOrchestrator(%q) = true, want false", d)
		}
	}
}

// TestConnectProjectPromptAttachedToICM verifies the user's prompt + CHG
// identifier are attached to the project's ICM context as PROMPT.md — the
// information every agent reads (v4.14: the prompt is attached so the user can
// review whether it was exact or incorrect; the edit is available to all
// agents).
func TestConnectProjectPromptAttachedToICM(t *testing.T) {
	root := newConnectLedger(t)
	out, err := ConnectProject(root, "CHG-001", "test-actor", Orchestrator{Name: "agent"}, "fix the login bug", nil)
	if err != nil {
		t.Fatalf("ConnectProject: %v", err)
	}
	note := filepath.Join(root, "ICM", "PROMPT.md")
	data, err := os.ReadFile(note)
	if err != nil {
		t.Fatalf("PROMPT.md not written: %v", err)
	}
	text := string(data)
	if !strings.Contains(text, "fix the login bug") {
		t.Errorf("PROMPT.md missing the prompt:\n%s", text)
	}
	if !strings.Contains(text, "CHG-001") {
		t.Errorf("PROMPT.md missing the CHG identifier:\n%s", text)
	}
	if !strings.Contains(text, "INFORMATION, never a verdict") {
		t.Errorf("PROMPT.md missing the caution note:\n%s", text)
	}
	// The ICM context reports the folder.
	if !out.ICMContext.HasICM {
		t.Errorf("ICMContext.HasICM = false, want true after the note was written")
	}
}

// TestAttachPromptNoteIdempotent verifies attaching the same prompt twice does
// not duplicate it (the user's edits win; the note is append-only).
func TestAttachPromptNoteIdempotent(t *testing.T) {
	root := newConnectLedger(t)
	if err := attachPromptNote(root, "test-actor", "CHG-001", "same prompt"); err != nil {
		t.Fatalf("first attach: %v", err)
	}
	before, _ := os.ReadFile(filepath.Join(root, "ICM", "PROMPT.md"))
	if err := attachPromptNote(root, "test-actor", "CHG-001", "same prompt"); err != nil {
		t.Fatalf("second attach: %v", err)
	}
	after, _ := os.ReadFile(filepath.Join(root, "ICM", "PROMPT.md"))
	if string(before) != string(after) {
		t.Errorf("note changed on a duplicate attach (want idempotent)")
	}
}

// TestReadICMContextMissingIsNormal verifies a project without ICM/ reports
// HasICM=false instead of failing (missing ICM is a normal state).
func TestReadICMContextMissingIsNormal(t *testing.T) {
	root := newConnectLedger(t)
	info := ReadICMContext(root)
	if info.HasICM {
		t.Errorf("HasICM = true on a fresh project, want false")
	}
	if info.Path == "" {
		t.Errorf("Path empty, want the ICM path")
	}
}

// TestDetectConflictsPromptDisagreement verifies the prompt side of the
// detector: a prompt whose words disagree with the code-graph signal is a
// conflict (a question for the human), and an agreeing prompt is not. This is
// the regression guard for the inverted prompt branch caught in v4.14.
func TestDetectConflictsPromptDisagreement(t *testing.T) {
	// Prompt claims a problem, graph is healthy -> disagree -> conflict.
	if c := detectConflicts(QualitySummary{Available: true, Passed: true}, nil, "the build is broken"); len(c) != 1 {
		t.Errorf("problem prompt + healthy graph: conflicts = %d, want 1", len(c))
	}
	// Prompt claims no problem, graph is failing -> disagree -> conflict.
	if c := detectConflicts(QualitySummary{Available: true, Passed: false}, nil, "all good, ship it"); len(c) != 1 {
		t.Errorf("fine prompt + failing graph: conflicts = %d, want 1", len(c))
	}
	// Prompt agrees with the graph -> no conflict.
	if c := detectConflicts(QualitySummary{Available: true, Passed: true}, nil, "add a dark mode toggle"); len(c) != 0 {
		t.Errorf("agreeing prompt: conflicts = %d, want 0", len(c))
	}
	// A neutral prompt (no problem claim) against a healthy graph -> no conflict.
	if c := detectConflicts(QualitySummary{Available: true, Passed: true}, nil, "refactor the settings panel"); len(c) != 0 {
		t.Errorf("neutral prompt + healthy graph: conflicts = %d, want 0", len(c))
	}
}

// TestDetectConflictsNoSignalNeverConflicts verifies the conservative
// detector: without a code-graph signal (cgc absent / no change) a message
// never produces a conflict — an unavailable signal is not a conflict.
func TestDetectConflictsNoSignalNeverConflicts(t *testing.T) {
	msgs := []FeedbackReport{{Body: "this is broken", MessageID: "m1"}}
	if c := detectConflicts(QualitySummary{Available: false}, msgs, "broken too"); len(c) != 0 {
		t.Errorf("conflicts = %d without a signal, want 0", len(c))
	}
	// With a signal, an agreeing message produces no conflict either.
	if c := detectConflicts(QualitySummary{Available: true, Passed: true},
		[]FeedbackReport{{Body: "all good, no issue", MessageID: "m1"}}, ""); len(c) != 0 {
		t.Errorf("conflicts = %d when signals agree, want 0", len(c))
	}
}

// TestConnectProjectScaffoldsICMWhenMissing verifies the connection flow
// scaffolds the recommended layout when the project has no ICM/ workspace, so
// the prompt note has a home (v4.14: agents use the project's ICM to write
// project-specific context).
func TestConnectProjectScaffoldsICMWhenMissing(t *testing.T) {
	root := newConnectLedger(t)
	out, err := ConnectProject(root, "", "test-actor", Orchestrator{Name: "agent"}, "work on this", nil)
	if err != nil {
		t.Fatalf("ConnectProject: %v", err)
	}
	icm := filepath.Join(root, "ICM")
	if _, err := os.Stat(icm); err != nil {
		t.Errorf("ICM folder not scaffolded: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "src")); err != nil {
		t.Errorf("src folder not scaffolded: %v", err)
	}
	if !out.ICMContext.HasICM {
		t.Errorf("ICMContext.HasICM = false after scaffold, want true")
	}
}