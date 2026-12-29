package trustport

import (
	"strings"
	"testing"

	"marktrail/internal/types"
)

// TestHashCommand verifies the trust hash is the sha256 of the trimmed
// command (the guard that binds trust to an exact command).
func TestHashCommand(t *testing.T) {
	h := HashCommand("  go test ./...  ")
	if h != HashCommand("go test ./...") {
		t.Error("HashCommand should trim before hashing")
	}
	if h == HashCommand("go test ./... 2") {
		t.Error("different commands must hash differently")
	}
}

// TestTokenizeCommandRejectsOperators verifies the shell-operator ban.
func TestTokenizeCommandRejectsOperators(t *testing.T) {
	for _, bad := range []string{"a; b", "a | b", "a && b", "a `b`", "a > b"} {
		if _, err := TokenizeCommand(bad); err == nil {
			t.Errorf("TokenizeCommand(%q) should be rejected", bad)
		}
	}
	if _, err := TokenizeCommand("go test ./..."); err != nil {
		t.Errorf("a plain command should tokenize: %v", err)
	}
}

// TestExecuteTrustedCheckTimeout verifies v4.7.1: a check that runs out of
// time is reported as "timeout" (not a bare "failed"), with an actionable
// message naming timeoutMs. (We use a command that sleeps longer than the
// override; `ping -n` is the portable slow command on Windows and needs no
// shell operators — the tokenizer bans >|& etc.)
func TestExecuteTrustedCheckTimeout(t *testing.T) {
	check := types.TrustedCheckConfig{
		ID: "slow", Name: "Slow check", Command: "ping -n 6 127.0.0.1",
		TimeoutMs: 500, // 0.5s; ping -n 6 takes ~5s
	}
	// Trust it so the gate lets it run.
	check.Trusted = true
	hash := HashCommand(check.Command)
	check.TrustedHash = &hash

	res := ExecuteTrustedCheck(t.TempDir(), check)
	if res.Status != "timeout" {
		t.Errorf("status = %q, want timeout", res.Status)
	}
	if !strings.Contains(res.Output, "timeoutMs") {
		t.Errorf("output should name timeoutMs, got: %q", res.Output)
	}
}

// TestExecuteTrustedCheckUntrusted verifies an untrusted check is blocked
// before it runs (the guardrail).
func TestExecuteTrustedCheckUntrusted(t *testing.T) {
	check := types.TrustedCheckConfig{
		ID: "u", Name: "Untrusted", Command: "go test ./...",
		Trusted: false,
	}
	res := ExecuteTrustedCheck(t.TempDir(), check)
	if res.Status != "untrusted" {
		t.Errorf("status = %q, want untrusted", res.Status)
	}
}