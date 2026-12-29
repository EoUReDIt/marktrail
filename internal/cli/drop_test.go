package cli

import (
	"io"
	"os"
	"strings"
	"testing"

	"marktrail/internal/engine"
	"marktrail/internal/types"
)

// runDropWithInput invokes the CLI's drop command with injected stdin and
// captures its stdout+stderr, so the soft-gate warning and confirmation can be
// tested without a terminal.
func runDropWithInput(t *testing.T, input string, args ...string) (string, int) {
	t.Helper()
	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(inW, input); err != nil {
		t.Fatal(err)
	}
	inW.Close()

	oldIn, oldOut, oldErr := os.Stdin, os.Stdout, os.Stderr
	os.Stdin, os.Stdout, os.Stderr = inR, outW, outW
	code := Run(args)
	os.Stdin, os.Stdout, os.Stderr = oldIn, oldOut, oldErr
	outW.Close()
	inR.Close()
	data, err := io.ReadAll(outR)
	if err != nil {
		t.Fatal(err)
	}
	outR.Close()
	return string(data), code
}

func newDropTestLedger(t *testing.T) (root, id string) {
	t.Helper()
	root = t.TempDir()
	if _, err := engine.InitLedger(root, "DropTest", "human", false); err != nil {
		t.Fatal(err)
	}
	// InitLedger seeds CHG-001 in active status.
	return root, "CHG-001"
}

func entryStatus(t *testing.T, root, id string) string {
	t.Helper()
	for _, e := range engine.ReadEntries(root) {
		if e.Frontmatter.ID == id {
			return e.Frontmatter.Status
		}
	}
	t.Fatalf("entry %s not found in %s", id, root)
	return ""
}

// TestDropSoftGateWarnsAndRequiresConfirmation verifies the CLI warns what
// dropping does and cancels when the user does not confirm.
func TestDropSoftGateWarnsAndRequiresConfirmation(t *testing.T) {
	root, id := newDropTestLedger(t)

	out, code := runDropWithInput(t, "no\n", "--root", root, "drop", id, "--actor", "human")
	if code != 1 {
		t.Fatalf("exit = %d, want 1 (cancelled)", code)
	}
	if !strings.Contains(out, "WARNING") || !strings.Contains(out, "will not be implemented") {
		t.Errorf("expected the discard warning, got: %s", out)
	}
	if !strings.Contains(out, "drop cancelled") {
		t.Errorf("expected cancellation message, got: %s", out)
	}

	if got := entryStatus(t, root, id); got != types.StatusActive {
		t.Fatalf("cancelled drop must leave the entry active, got %q", got)
	}
}

// TestDropYesAndConfirmBothDiscard verifies --yes and an typed confirmation
// both discard the CHG after printing the warning.
func TestDropYesAndConfirmBothDiscard(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input string
		yes   bool
	}{
		{"--yes", "", true},
		{"typed yes", "yes\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, id := newDropTestLedger(t)
			args := []string{"--root", root, "drop", id, "--actor", "human"}
			if tc.yes {
				args = append(args, "--yes")
			}
			out, code := runDropWithInput(t, tc.input, args...)
			if code != 0 {
				t.Fatalf("exit = %d, want 0; output: %s", code, out)
			}
			if !strings.Contains(out, "WARNING") {
				t.Errorf("expected the discard warning even when confirmed, got: %s", out)
			}
			if got := entryStatus(t, root, id); got != types.StatusDiscarded {
				t.Fatalf("entry should be discarded, got %q", got)
			}
		})
	}
}

// TestDropAndRecoverHardGateForAgents verifies the hard gate sits at the drop
// and recover actions, not at actor parsing: an agent that omits --actor now
// defaults to "agent" (with the soft agent warning) and is refused at both
// actions with the warning that only the user should do them.
func TestDropAndRecoverHardGateForAgents(t *testing.T) {
	root, id := newDropTestLedger(t)

	// Drop with omitted --actor: soft actor warning + hard gate refusal.
	out, code := runDropWithInput(t, "", "--root", root, "drop", id, "--yes")
	if code != 1 {
		t.Fatalf("drop without --actor: exit = %d, want 1; output: %s", code, out)
	}
	for _, want := range []string{
		"defaulting to 'agent'",
		"All agents should use --actor with 'agent' and their app name",
		"should only be done by the user (human)",
		"autonomous agents",
	} {
		if !strings.Contains(strings.ToLower(out), strings.ToLower(want)) {
			t.Errorf("expected %q in output: %s", want, out)
		}
	}
	if got := entryStatus(t, root, id); got != types.StatusActive {
		t.Fatalf("refused drop must leave entry active, got %q", got)
	}

	// Explicit qualified agent identity is also refused.
	out, code = runDropWithInput(t, "", "--root", root, "drop", id, "--yes", "--actor", "agent:opencode")
	if code != 1 || !strings.Contains(out, "should only be done by the user") {
		t.Fatalf("drop by agent:opencode should be refused; exit %d, output: %s", code, out)
	}

	// Discard as the human, then test recover's hard gate for agents.
	out, code = runDropWithInput(t, "", "--root", root, "drop", id, "--yes", "--actor", "human")
	if code != 0 {
		t.Fatalf("human drop: exit = %d, want 0; output: %s", code, out)
	}
	if got := entryStatus(t, root, id); got != types.StatusDiscarded {
		t.Fatalf("entry should be discarded, got %q", got)
	}

	for _, actorArgs := range [][]string{{}, {"--actor", "agent:opencode"}} {
		args := append([]string{"--root", root, "recover", id}, actorArgs...)
		out, code := runDropWithInput(t, "", args...)
		if code != 1 || !strings.Contains(out, "should only be done by the user") {
			t.Errorf("recover with %v should be refused; exit %d, output: %s", actorArgs, code, out)
		}
	}
	if got := entryStatus(t, root, id); got != types.StatusDiscarded {
		t.Fatalf("refused recover must leave entry discarded, got %q", got)
	}

	// The human can recover it back to active.
	out, code = runDropWithInput(t, "", "--root", root, "recover", id, "--actor", "human")
	if code != 0 {
		t.Fatalf("human recover: exit = %d, want 0; output: %s", code, out)
	}
	if got := entryStatus(t, root, id); got != types.StatusActive {
		t.Fatalf("recovered entry should be active, got %q", got)
	}
}
