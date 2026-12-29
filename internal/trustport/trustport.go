// Package trustport mirrors server/ledger/trust.ts: command hashing, the
// token splitter with its shell-operator ban, and trusted-check execution.
package trustport

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os/exec"
	"strings"
	"time"
	"unicode"

	"marktrail/internal/diaglog"
	"marktrail/internal/types"
)

// HashCommand mirrors hashCommand: sha256 of the trimmed command.
func HashCommand(command string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(command)))
	return fmt.Sprintf("%x", sum)
}

// IsCheckTrusted mirrors isCheckTrusted.
func IsCheckTrusted(check types.TrustedCheckConfig) bool {
	if !check.Trusted || check.TrustedHash == nil {
		return false
	}
	return *check.TrustedHash == HashCommand(check.Command)
}

type ParsedCommand struct {
	Executable string
	Args       []string
}

// TokenizeCommand mirrors tokenizeCommand: quote-aware split, shell operators
// rejected.
func TokenizeCommand(command string) (ParsedCommand, error) {
	var pc ParsedCommand
	trimmed := strings.TrimSpace(command)
	if trimmed == "" {
		return pc, fmt.Errorf("command cannot be empty")
	}
	for _, r := range trimmed {
		switch r {
		case ';', '&', '|', '`', '$', '<', '>', '(', ')', '\r', '\n':
			return pc, fmt.Errorf("command contains disallowed shell operators (;|&`$<>). Use a direct binary and arguments.")
		}
	}

	var tokens []string
	var cur strings.Builder
	quote := rune(0)
	for _, r := range trimmed {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote = r
		case unicode.IsSpace(r):
			if cur.Len() > 0 {
				tokens = append(tokens, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if quote != 0 {
		return pc, fmt.Errorf("unterminated quote in command string")
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	if len(tokens) == 0 {
		return pc, fmt.Errorf("command cannot be empty")
	}
	pc.Executable = tokens[0]
	pc.Args = tokens[1:]
	return pc, nil
}

// ExecuteTrustedCheck mirrors executeTrustedCheck.
func ExecuteTrustedCheck(root string, check types.TrustedCheckConfig) types.CheckResult {
	cmdHash := HashCommand(check.Command)
	ranAt := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")

	if !check.Trusted || check.TrustedHash == nil || *check.TrustedHash != cmdHash {
		return types.CheckResult{
			ID: check.ID, Name: check.Name, Command: check.Command,
			CommandHash: cmdHash, Status: "untrusted",
			DurationMs: 0,
			Output:     "Blocked by Markline Command Trust Gate: human approval required before execution (hash mismatch or untrusted).",
			RanAt:      ranAt,
		}
	}

	parsed, err := TokenizeCommand(check.Command)
	if err != nil {
		return types.CheckResult{
			ID: check.ID, Name: check.Name, Command: check.Command,
			CommandHash: cmdHash, Status: "failed",
			ExitCode: intPtr(1), DurationMs: 0, Output: err.Error(), RanAt: ranAt,
		}
	}

	start := time.Now()
	// v4.4: per-check timeout override (config "timeoutMs"); default 30s.
	timeout := 30 * time.Second
	if check.TimeoutMs > 0 {
		timeout = time.Duration(check.TimeoutMs) * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, parsed.Executable, parsed.Args...)
	cmd.Dir = root
	cmd.Env = append(cmd.Environ(), "MARKLINE_CHECK=1")
	rr := diaglog.RunCmd(ctx, root, diaglog.Event{
		Kind:    "process_start",
		Flow:    "system",
		Source:  "trustport.ExecuteTrustedCheck",
		Action:  "check:" + check.ID,
		Trigger: "verify",
		Root:    root,
		Command: append([]string{parsed.Executable}, parsed.Args...),
		Cwd:     root,
		Detail:  map[string]any{"checkId": check.ID, "checkName": check.Name, "timeoutMs": timeout.Milliseconds()},
	}, cmd)
	out, runErr := rr.Output, rr.Err
	duration := rr.Duration.Milliseconds()
	_ = start

	output := string(out)
	if len(output) > 2000 {
		output = output[:2000]
	}

	if runErr != nil {
		// A context timeout is not a command failure — it means the check
		// ran out of time. Report it as such (status "timeout", exit code
		// -1) instead of a bare FAIL, so an honest-but-slow suite is not
		// recorded as broken. (v4.7.1: the go test suite needs more than the
		// default 30s; a timeout now says so instead of hiding behind a
		// truncated "Command failed.")
		if ctx.Err() == context.DeadlineExceeded {
			exitCode := -1
			return types.CheckResult{
				ID: check.ID, Name: check.Name, Command: check.Command,
				CommandHash: cmdHash, Status: "timeout",
				ExitCode: &exitCode, DurationMs: duration,
				Output: fmt.Sprintf("Timed out after %s — the check did not finish in time. Increase timeoutMs in .changes/config.json for this check if the suite legitimately needs longer.", timeout),
				RanAt: ranAt,
			}
		}
		exitCode := 1
		if ee, ok := runErr.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		}
		combined := strings.TrimSpace(output)
		if combined == "" {
			combined = "Command failed."
		}
		return types.CheckResult{
			ID: check.ID, Name: check.Name, Command: check.Command,
			CommandHash: cmdHash, Status: "failed",
			ExitCode: &exitCode, DurationMs: duration, Output: combined, RanAt: ranAt,
		}
	}

	if output == "" {
		output = "Passed with exit code 0."
	}
	return types.CheckResult{
		ID: check.ID, Name: check.Name, Command: check.Command,
		CommandHash: cmdHash, Status: "passed",
		ExitCode: intPtr(0), DurationMs: duration, Output: output, RanAt: ranAt,
	}
}

func intPtr(v int) *int { return &v }