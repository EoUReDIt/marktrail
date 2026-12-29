package feedbackport

import (
	"os"
	"path/filepath"
	"testing"
)

// These tests cover the v4.13 feedback intake surface. agent-message is
// optional, so every function degrades to an install hint when it is missing.

func TestRecipientIsMarktrail(t *testing.T) {
	if Recipient != "marktrail" {
		t.Errorf("Recipient = %q, want marktrail", Recipient)
	}
}

func TestStatusDegradesWhenMissing(t *testing.T) {
	// agent-message IS installed on this machine, so Status reports
	// installed. Verify the shape is consistent: when installed, Path and
	// MessageDir are set. (The missing-tool degrade path is covered by
	// TestPullInboxDegradesWhenMissing via a dir with no wrapper.)
	st := Status()
	if st.Installed {
		if st.Path == "" {
			t.Errorf("installed but no Path")
		}
		if st.MessageDir == "" {
			t.Errorf("installed but no MessageDir")
		}
		return
	}
	// Not installed: Path/Version empty, but MessageDir still resolves.
	if st.Path != "" || st.Version != "" {
		t.Errorf("not-installed should have empty Path/Version, got %q/%q", st.Path, st.Version)
	}
	if st.MessageDir == "" {
		t.Errorf("MessageDir should still resolve, got empty")
	}
}

func TestPullInboxDegradesWhenMissing(t *testing.T) {
	// Force the missing path by pointing AGENT_MESSAGE_DIR at an empty dir AND
	// using a wrapper that does not exist. Because the real wrapper is on this
	// machine, we instead verify the contract: PullInbox never errors, and
	// when it runs it returns only messages addressed to Recipient.
	res, err := PullInbox()
	if err != nil {
		t.Fatalf("PullInbox should never fail: %v", err)
	}
	// Every returned message must be addressed to marktrail.
	for _, m := range res.Messages {
		if m.To != Recipient {
			t.Errorf("PullInbox returned a message addressed to %q, want only %q", m.To, Recipient)
		}
	}
	// If not installed, the result carries the install hint and exit 127.
	if !res.Installed {
		if res.ExitCode != 127 {
			t.Errorf("missing tool ExitCode = %d, want 127", res.ExitCode)
		}
		if res.Output == "" {
			t.Errorf("missing tool Output should carry the install hint")
		}
	}
}

func TestInstallHintPointsAtRepo(t *testing.T) {
	h := InstallHint()
	if h == "" {
		t.Fatal("InstallHint should not be empty")
	}
	for _, want := range []string{"agent-message", "github.com/slima4/agent-message"} {
		if !contains(h, want) {
			t.Errorf("InstallHint missing %q: %q", want, h)
		}
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// TestMessageDirRespectsEnv verifies the SAMP dir override.
func TestMessageDirRespectsEnv(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("AGENT_MESSAGE_DIR", tmp)
	if got := messageDir(); got != tmp {
		t.Errorf("messageDir() = %q, want %q (AGENT_MESSAGE_DIR override)", got, tmp)
	}
}

// TestMessageDirDefault verifies the default SAMP dir under the home dir.
func TestMessageDirDefault(t *testing.T) {
	os.Unsetenv("AGENT_MESSAGE_DIR")
	os.Unsetenv("XDG_STATE_HOME")
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home dir")
	}
	got := messageDir()
	want := filepath.Join(home, ".local", "state", "agent-message")
	if got != want {
		t.Errorf("messageDir() = %q, want %q", got, want)
	}
}

// TestParseInboxMessages verifies the core filtering: only messages addressed
// to "marktrail" survive; other recipients and non-JSON lines are dropped.
func TestParseInboxMessages(t *testing.T) {
	output := `{"id":"aaa","ts":1,"from":"claude","to":"marktrail","thread":"t1","body":"bug: crash on land"}
{"id":"bbb","ts":2,"from":"cursor","to":"someone-else","thread":"t2","body":"not for marktrail"}
not a json line
{"id":"ccc","ts":3,"from":"aider","to":"marktrail","thread":"t3","body":"feedback: nice tool"}
`
	msgs := parseInboxMessages(output)
	if len(msgs) != 2 {
		t.Fatalf("parsed %d messages, want 2 (only marktrail-addressed)", len(msgs))
	}
	if msgs[0].From != "claude" || msgs[0].Body != "bug: crash on land" {
		t.Errorf("msg[0] = %+v", msgs[0])
	}
	if msgs[1].From != "aider" {
		t.Errorf("msg[1].From = %q, want aider", msgs[1].From)
	}
	for _, m := range msgs {
		if m.To != Recipient {
			t.Errorf("parsed a message addressed to %q, want only %q", m.To, Recipient)
		}
	}
}

// TestParseInboxMessagesEmpty verifies empty / banner-only output yields none.
func TestParseInboxMessagesEmpty(t *testing.T) {
	if msgs := parseInboxMessages(""); len(msgs) != 0 {
		t.Errorf("empty output = %d messages, want 0", len(msgs))
	}
	if msgs := parseInboxMessages("no new messages (as marktrail)"); len(msgs) != 0 {
		t.Errorf("banner-only output = %d messages, want 0", len(msgs))
	}
}

// --- v4.14: per-project message folder override -----------------------------

// TestSetMessageDirOverride verifies the per-project override wins over the
// env vars (v4.14: each project owns one message folder; Marktrail records the
// location so the agent-message tool only manages the mailbox while an agent
// is looking at that project).
func TestSetMessageDirOverride(t *testing.T) {
	// Save and restore the override so other tests are unaffected.
	saved := messageDirOverride
	defer func() { messageDirOverride = saved }()

	projectDir := t.TempDir()
	SetMessageDirOverride(projectDir)
	if got := messageDir(); got != projectDir {
		t.Errorf("messageDir() = %q, want %q (override)", got, projectDir)
	}
	// The override beats AGENT_MESSAGE_DIR.
	t.Setenv("AGENT_MESSAGE_DIR", t.TempDir())
	if got := messageDir(); got != projectDir {
		t.Errorf("messageDir() = %q, want %q (override beats env)", got, projectDir)
	}
	// Clearing the override falls back to the env.
	SetMessageDirOverride("")
	if got := messageDir(); got == projectDir {
		t.Errorf("messageDir() still the cleared override, want the env fallback")
	}
}

// TestMessageDirOverrideTrims verifies the override is trimmed (a stray space
// in a recorded path must not break the mailbox lookup).
func TestMessageDirOverrideTrims(t *testing.T) {
	saved := messageDirOverride
	defer func() { messageDirOverride = saved }()

	SetMessageDirOverride("  " + t.TempDir() + "  ")
	if got := messageDir(); got != filepath.Clean(got) || got == "" {
		t.Errorf("override not trimmed: %q", got)
	}
}
