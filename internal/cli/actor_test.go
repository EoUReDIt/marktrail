package cli

import (
	"io"
	"os"
	"strings"
	"testing"

	"marktrail/internal/types"
)

// captureStderr captures writes to os.Stderr for one function call.
func captureStderr(fn func()) string {
	r, w, err := os.Pipe()
	if err != nil {
		panic(err)
	}
	old := os.Stderr
	os.Stderr = w
	fn()
	os.Stderr = old
	w.Close()
	data, _ := io.ReadAll(r)
	r.Close()
	return string(data)
}

// TestParseActorNeverDefaultsToHuman verifies the v4.19 fix: a missing or
// unrecognized --actor resolves to "agent", never "human", and reports whether
// an explicit valid actor was supplied so Run can print the soft warning.
func TestParseActorNeverDefaultsToHuman(t *testing.T) {
	for _, raw := range []string{"", "", "unknown", "agent:", "human:claude"} {
		actor, explicit := parseActor(raw)
		if actor != types.ActorAgent {
			t.Errorf("parseActor(%q) actor = %q, want agent", raw, actor)
		}
		if explicit {
			t.Errorf("parseActor(%q) explicit = true, want false", raw)
		}
	}
	for _, raw := range []string{"human", "claude", "codex", "agent", "agent:opencode", "agent:claude"} {
		actor, explicit := parseActor(raw)
		if actor != raw || !explicit {
			t.Errorf("parseActor(%q) = (%q, %v), want (%q, true)", raw, actor, explicit, raw)
		}
	}
}

// TestWarnAgentActorMentionsAgentAndAppName verifies the soft warning tells
// agents to pass --actor with "agent" and their app name, and that it is not a
// hard gate.
func TestWarnAgentActorMentionsAgentAndAppName(t *testing.T) {
	for _, raw := range []string{"", "bogus"} {
		capture := captureStderr(func() { warnAgentActor(raw, false) })
		for _, want := range []string{"defaulting to 'agent'", "All agents", "--actor with 'agent' and their app name", "agent:opencode"} {
			if !strings.Contains(capture, want) {
				t.Errorf("warnAgentActor(%q) missing %q: %s", raw, want, capture)
			}
		}
		if strings.Contains(capture, "guardrail blocked") {
			t.Errorf("actor warning must be soft (no hard gate): %s", capture)
		}
	}
	if capture := captureStderr(func() { warnAgentActor("", true) }); capture != "" {
		t.Errorf("--json should suppress the actor warning, got: %s", capture)
	}
}
