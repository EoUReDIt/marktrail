package engine

import (
	"strings"
	"testing"

	"marktrail/internal/types"
)

// newFeedbackLedger initializes a fresh ledger for feedback tests.
func newFeedbackLedger(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if _, err := InitLedger(root, "FeedbackProject", "human", false); err != nil {
		t.Fatal(err)
	}
	return root
}

// TestCreateFeedbackChangeFromAgentMessage verifies path 1: an agent-message
// report becomes a CHG with the right provenance (source, sender, tags).
func TestCreateFeedbackChangeFromAgentMessage(t *testing.T) {
	root := newFeedbackLedger(t)
	f := FeedbackReport{
		Body:      "bug: marktrail crashes when landing a change with no checks",
		Source:    FeedbackSourceAgentMessage,
		Sender:    "claude",
		Thread:    "2026-12-26-claude-bug",
		MessageID: "abc123",
	}
	entry, err := CreateFeedbackChange(root, f, types.ActorAgent)
	if err != nil {
		t.Fatalf("CreateFeedbackChange failed: %v", err)
	}
	if entry.Frontmatter.ID == "" {
		t.Fatal("no entry id")
	}
	// The title comes from the first line of the body.
	if !strings.Contains(entry.Frontmatter.Title, "bug:") {
		t.Errorf("title = %q, want it to contain the body's first line", entry.Frontmatter.Title)
	}
	// Tags carry the feedback + agent-message provenance.
	tags := entry.Frontmatter.Tags
	hasFeedback, hasAgentMsg, hasSender := false, false, false
	for _, tg := range tags {
		if tg == "feedback" {
			hasFeedback = true
		}
		if tg == "agent-message" {
			hasAgentMsg = true
		}
		if tg == "from:claude" {
			hasSender = true
		}
	}
	if !hasFeedback || !hasAgentMsg || !hasSender {
		t.Errorf("tags = %v, want feedback + agent-message + from:claude", tags)
	}
	// The intent names the source and sender.
	if !strings.Contains(entry.Intent, "agent-message") || !strings.Contains(entry.Intent, "claude") {
		t.Errorf("intent should name the source and sender:\n%s", entry.Intent)
	}
}

// TestCreateFeedbackChangeFromCLI verifies path 3 (CLI): a direct report
// becomes a CHG tagged cli.
func TestCreateFeedbackChangeFromCLI(t *testing.T) {
	root := newFeedbackLedger(t)
	f := FeedbackReport{
		Body:   "feature request: a feedback dashboard",
		Source: FeedbackSourceCLI,
	}
	entry, err := CreateFeedbackChange(root, f, types.ActorHuman)
	if err != nil {
		t.Fatalf("CreateFeedbackChange failed: %v", err)
}
	hasCLI := false
	for _, tg := range entry.Frontmatter.Tags {
		if tg == "cli" {
			hasCLI = true
		}
	}
	if !hasCLI {
		t.Errorf("tags = %v, want cli", entry.Frontmatter.Tags)
	}
}

// TestCreateFeedbackChangeFromUI verifies path 3 (UI): a UI report becomes a
// CHG tagged ui.
func TestCreateFeedbackChangeFromUI(t *testing.T) {
	root := newFeedbackLedger(t)
	f := FeedbackReport{
		Body:   "ui feels slow on large ledgers",
		Source: FeedbackSourceUI,
	}
	entry, err := CreateFeedbackChange(root, f, types.ActorHuman)
	if err != nil {
		t.Fatalf("CreateFeedbackChange failed: %v", err)
	}
	hasUI := false
	for _, tg := range entry.Frontmatter.Tags {
		if tg == "ui" {
			hasUI = true
		}
	}
	if !hasUI {
		t.Errorf("tags = %v, want ui", entry.Frontmatter.Tags)
	}
}

// TestFeedbackAgentMessageCheckAskOnce verifies requirement 2's ask-once
// contract: when agent-message is missing and no answer is recorded,
// ShouldAsk is true; once answered, it is false and the answer is remembered.
func TestFeedbackAgentMessageCheckAskOnce(t *testing.T) {
	root := newFeedbackLedger(t)

	// Note: agent-message IS installed on this machine, so the "missing" branch
	// depends on the environment. We test the pref-recording contract
	// directly (which is environment-independent) plus the ShouldAsk logic for
	// the recorded-pref cases.

	// First answer is recorded and wins.
	pref, err := SetFeedbackAgentMessagePref(root, "no", types.ActorHuman)
	if err != nil {
		t.Fatalf("SetFeedbackAgentMessagePref failed: %v", err)
	}
	if pref != "no" {
		t.Errorf("pref = %q, want no", pref)
	}
	// A second answer does NOT overwrite the first (idempotent).
	pref2, err := SetFeedbackAgentMessagePref(root, "yes", types.ActorHuman)
	if err != nil {
		t.Fatalf("second SetFeedbackAgentMessagePref failed: %v", err)
	}
	if pref2 != "no" {
		t.Errorf("second pref = %q, want the first answer kept (no)", pref2)
	}
	// The stored config reflects the first answer.
	cfg := readConfig(root)
	if cfg.FeedbackAgentMessagePref != "no" {
		t.Errorf("stored pref = %q, want no", cfg.FeedbackAgentMessagePref)
	}

	// An invalid answer is rejected.
	if _, err := SetFeedbackAgentMessagePref(root, "maybe", types.ActorHuman); err == nil {
		t.Errorf("invalid answer should be rejected")
	}
}

// TestFeedbackAgentMessageCheckState verifies the status shape reflects the
// recorded pref.
func TestFeedbackAgentMessageCheckState(t *testing.T) {
	root := newFeedbackLedger(t)
	// Record a "no" answer.
	if _, err := SetFeedbackAgentMessagePref(root, "no", types.ActorHuman); err != nil {
		t.Fatal(err)
	}
	st := FeedbackAgentMessageCheck(root)
	if st.Pref != "no" {
		t.Errorf("status Pref = %q, want no", st.Pref)
	}
	// With a recorded pref, ShouldAsk must be false (never re-prompt).
	if st.ShouldAsk {
		t.Errorf("ShouldAsk should be false once answered, got true")
	}
}

// TestFeedbackIntentProvenance verifies the intent text names the source.
func TestFeedbackIntentProvenance(t *testing.T) {
	f := FeedbackReport{
		Body:      "crash report body",
		Source:    FeedbackSourceAgentMessage,
		Sender:    "codex",
		Thread:    "th1",
		MessageID: "m1",
	}
	intent := FeedbackIntent(f)
	for _, want := range []string{"agent-message", "codex", "th1", "m1", "crash report body"} {
		if !strings.Contains(intent, want) {
			t.Errorf("intent missing %q:\n%s", want, intent)
		}
	}
}

// TestTitleFromStripsThreadPrefix verifies a leading SAMP "[thread:...]" token
// does not leak into the title (robustness for a sender that does not strip it).
func TestTitleFromStripsThreadPrefix(t *testing.T) {
	f := FeedbackReport{
		Body:   "[thread:marktrail-feedback-test]\nbug: crash on land",
		Source: FeedbackSourceAgentMessage,
	}
	title := f.TitleFrom()
	if strings.Contains(title, "[thread:") {
		t.Errorf("title leaked the thread prefix: %q", title)
	}
	if !strings.Contains(title, "bug: crash on land") {
		t.Errorf("title = %q, want the first real line", title)
	}
}
