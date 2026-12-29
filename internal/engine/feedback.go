// Engine feedback intake (v4.13): the engine side of the feedback / bug-report
// feature. As a version-control tool Marktrail turns a bug report or piece of
// feedback into a tracked change (a CHG entry) through three paths — an
// agent-message (SAMP v1) inbox pull, a direct CLI/UI report, and the
// ask-once install prompt when agent-message is missing. The engine owns the
// ledger writes (StartChange, config, events); feedbackport owns the SAMP read.
package engine

import (
	"fmt"
	"regexp"
	"strings"

	"marktrail/internal/feedbackport"
	"marktrail/internal/paths"
	"marktrail/internal/types"
)

// FeedbackSource is where a feedback report came from.
type FeedbackSource string

const (
	// FeedbackSourceAgentMessage: pulled from the SAMP inbox.
	FeedbackSourceAgentMessage FeedbackSource = "agent-message"
	// FeedbackSourceCLI: opened via "marktrail feedback".
	FeedbackSourceCLI FeedbackSource = "cli"
	// FeedbackSourceUI: opened via the web UI.
	FeedbackSourceUI FeedbackSource = "ui"
)

// FeedbackReport is one incoming bug report / feedback item, normalized from
// any of the three intake paths.
type FeedbackReport struct {
	// Title is a short summary (the first line of the body, or an explicit
	// title for the CLI/UI path).
	Title string
	// Body is the full feedback text.
	Body string
	// Source records where the report came from.
	Source FeedbackSource
	// Sender is the agent-message sender alias ("" for CLI/UI).
	Sender string
	// Thread is the SAMP thread id ("" for CLI/UI).
	Thread string
	// MessageID is the SAMP message id ("" for CLI/UI).
	MessageID string
}

// TitleFrom reports the title for a feedback report: the explicit title when
// set, else the first non-empty line of the body (capped), else a fallback.
// A leading SAMP "[thread:...]" prefix is stripped first (a well-behaved SAMP
// sender removes it, but Marktrail is robust to a sender that does not).
func (f FeedbackReport) TitleFrom() string {
	if t := strings.TrimSpace(f.Title); t != "" {
		return truncateFeedback(t, 80)
	}
	body := stripThreadPrefix(f.Body)
	for _, line := range strings.Split(body, "\n") {
		if s := strings.TrimSpace(line); s != "" {
			return truncateFeedback(s, 80)
		}
	}
	return "Feedback report"
}

// threadPrefixRe matches a leading SAMP "[thread:...]" token (SAMP v1 §4.1).
var threadPrefixRe = regexp.MustCompile(`^\s*\[thread:[^\]]*\]\s*`)

// stripThreadPrefix removes a leading SAMP thread token from a body, so a
// message that still carries it does not leak "[thread:...]" into the title.
func stripThreadPrefix(body string) string {
	return threadPrefixRe.ReplaceAllString(body, "")
}

func truncateFeedback(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

// FeedbackIntent builds the CHG intent text for a feedback report. It names
// the source and (for agent-message) the sender + thread so the ledger records
// the provenance of the report.
func FeedbackIntent(f FeedbackReport) string {
	var b strings.Builder
	b.WriteString("Feedback / bug report opened as a tracked change.\n\n")
	switch f.Source {
	case FeedbackSourceAgentMessage:
		fmt.Fprintf(&b, "Source: agent-message (SAMP v1), from %q", f.Sender)
		if f.Thread != "" {
			fmt.Fprintf(&b, ", thread %q", f.Thread)
		}
		if f.MessageID != "" {
			fmt.Fprintf(&b, ", message %s", f.MessageID)
		}
		b.WriteString(".\n\n")
	default:
		fmt.Fprintf(&b, "Source: %s.\n\n", f.Source)
	}
	b.WriteString("## Report\n\n")
	b.WriteString(strings.TrimSpace(f.Body))
	b.WriteString("\n")
	return b.String()
}

// CreateFeedbackChange turns a FeedbackReport into a CHG entry. It is the
// single implementation behind all three intake paths: the agent-message pull,
// the CLI, and the UI all call it. The actor is the feedback source's actor
// (agent-message messages are attributed to their sender; CLI/UI to the acting
// user). Returns the created entry.
func CreateFeedbackChange(root string, f FeedbackReport, actor string) (types.Entry, error) {
	title := f.TitleFrom()
	intent := FeedbackIntent(f)
	tags := []string{"feedback"}
	switch f.Source {
	case FeedbackSourceAgentMessage:
		tags = append(tags, "agent-message")
		if f.Sender != "" {
			tags = append(tags, "from:"+sanitizeTag(f.Sender))
		}
	case FeedbackSourceCLI:
		tags = append(tags, "cli")
	case FeedbackSourceUI:
		tags = append(tags, "ui")
	}
	entry, err := StartChange(root, title, actor, intent, nil, tags, false, "", nil)
	if err != nil {
		return entry, err
	}
	// Record the provenance as a ledger event (append-only audit trail).
	appendEvent(root, "feedback_opened", &entry.Frontmatter.ID, actorOr(actor),
		fmt.Sprintf("Opened feedback CHG %s from %s", entry.Frontmatter.ID, f.Source),
		map[string]interface{}{
			"source":    string(f.Source),
			"sender":    f.Sender,
			"thread":    f.Thread,
			"messageId": f.MessageID,
		})
	return entry, nil
}

// sanitizeTag makes a SAMP alias safe as a ledger tag (tags are free-form but
// should not carry spaces or control characters).
func sanitizeTag(s string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.', r == ':':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	return b.String()
}

// FeedbackAgentMessageStatus is the ask-once install-prompt state for the
// current ledger.
type FeedbackAgentMessageStatus struct {
	// Installed reports whether agent-message is on this machine.
	Installed bool `json:"installed"`
	// Pref is the recorded first answer: "" (not asked), "yes", or "no".
	Pref string `json:"pref"`
	// ShouldAsk reports whether Marktrail should prompt the user to install
	// agent-message. True only when: not installed AND no answer recorded yet
	// (Pref == ""). Once the user answers (yes or no), Marktrail stops asking
	// on this topic.
	ShouldAsk bool `json:"shouldAsk"`
	// Hint is the install guidance (when not installed).
	Hint string `json:"hint,omitempty"`
}

// FeedbackAgentMessageCheck reports the install-prompt state and records the
// user's first answer when one is supplied. It implements requirement 2:
//
//   - agent-message present: nothing to ask; Installed=true.
//   - agent-message missing, not yet asked (Pref==""): ShouldAsk=true — the
//     caller prompts the user and then records the answer via
//     SetFeedbackAgentMessagePref.
//   - agent-message missing, already answered: ShouldAsk=false. On "no", the
//     caller only REPORTS the agent-message situation when the user next asks
//     about agent / AI-agent bug reporting (it never re-prompts).
func FeedbackAgentMessageCheck(root string) FeedbackAgentMessageStatus {
	st := feedbackport.Status()
	cfg := readConfig(root)
	pref := cfg.FeedbackAgentMessagePref
	status := FeedbackAgentMessageStatus{
		Installed: st.Installed,
		Pref:      pref,
		ShouldAsk: !st.Installed && pref == "",
	}
	if !st.Installed {
		status.Hint = feedbackport.InstallHint()
	}
	return status
}

// SetFeedbackAgentMessagePref records the user's first yes/no answer to the
// install prompt (requirement 2). It is idempotent: the FIRST answer wins —
// later calls do not overwrite it (the user said "record the first yes or
// no"). Returns the stored pref.
func SetFeedbackAgentMessagePref(root string, answer string, actor string) (string, error) {
	answer = strings.ToLower(strings.TrimSpace(answer))
	if answer != "yes" && answer != "no" {
		return "", fmt.Errorf("answer must be \"yes\" or \"no\", got %q", answer)
	}
	// The FIRST answer wins (idempotent): read the stored pref under the lock
	// and only write when none is recorded yet.
	var stored string
	err := paths.WithLedgerLock(root, func() error {
		cfg := readConfig(root)
		if cfg.FeedbackAgentMessagePref != "" {
			// First answer already recorded — keep it, do not overwrite.
			stored = cfg.FeedbackAgentMessagePref
			return nil
		}
		cfg.FeedbackAgentMessagePref = answer
		stored = answer
		return writeConfig(root, cfg)
	})
	if err != nil {
		return "", err
	}
	appendEvent(root, "feedback_agent_message_pref", nil, actorOr(actor),
		fmt.Sprintf("Recorded agent-message install preference: %s", stored), nil)
	return stored, nil
}

// PullAgentMessageFeedback pulls the SAMP inbox and turns every message
// addressed to Marktrail into a CHG. Returns the created entries and the inbox
// status. When agent-message is missing, no CHGs are created and the result
// carries the install hint (the caller then runs the ask-once prompt).
func PullAgentMessageFeedback(root string) ([]types.Entry, feedbackport.InboxResult, error) {
	inbox, err := feedbackport.PullInbox()
	if err != nil {
		return nil, inbox, err
	}
	var entries []types.Entry
	for _, m := range inbox.Messages {
		f := FeedbackReport{
			Body:      m.Body,
			Source:    FeedbackSourceAgentMessage,
			Sender:    m.From,
			Thread:    m.Thread,
			MessageID: m.ID,
		}
		actor := types.ActorAgent
		if m.From != "" {
			actor = types.ActorAgent
		}
		entry, err := CreateFeedbackChange(root, f, actor)
		if err != nil {
			return entries, inbox, err
		}
		entries = append(entries, entry)
	}
	return entries, inbox, nil
}
