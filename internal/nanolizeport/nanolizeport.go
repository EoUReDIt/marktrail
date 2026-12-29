// Package nanolizeport is the Marktrail v4.7 integration with nanolize
// (NVlabs/nanolize, https://github.com/NVlabs/nanolize): the "start nano,
// stay nano" repo simplifier.
//
// What nanolize is: a Python CLI + agent plugin that rewrites an existing
// repository into a leaner one (fewer tokens, smaller code) while verifying
// the behaviors you choose to preserve. It ships two useful pieces for
// Marktrail:
//
//   - the nano-coding SKILL.md — general coding rules agents follow to write
//     lean code from the first pass (no daemon required);
//   - the nanolize CLI — "nanolize doctor <repo>" checks the prerequisites
//     for a rewrite, and the rewrite itself runs in an isolated worktree.
//
// Marktrail does not vendor nanolize and does not run rewrites itself: the
// repo is the user's, the rewrite is a big operation, and nanolize is an
// optional install. Marktrail's job is detection, doctor delegation, and
// pointing agents at the skill file. When nanolize is missing, every command
// here degrades to an install hint (see internal/bomport).
package nanolizeport

import (
	"context"
	"os/exec"
	"strings"
	"time"

	"marktrail/internal/diaglog"
	"marktrail/internal/procutil"
)

// Status reports whether nanolize is available.
type StatusInfo struct {
	// Installed reports whether the nanolize executable is on PATH.
	Installed bool `json:"installed"`
	// Version is the probed version ("" when not installed or unparseable).
	Version string `json:"version,omitempty"`
	// Path is the resolved executable ("" when not installed).
	Path string `json:"path,omitempty"`
}

// Status probes the nanolize installation.
func Status() StatusInfo {
	path, err := exec.LookPath("nanolize")
	if err != nil {
		return StatusInfo{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	rr := diaglog.RunCommand(ctx, ".", diaglog.Event{Kind: "process_start", Flow: "system", Source: "nanolizeport.Status", Action: "nanolize --version", Trigger: "nanolizeport"}, path, "--version")
	if rr.Err != nil {
		return StatusInfo{Installed: true, Path: path}
	}
	return StatusInfo{Installed: true, Version: procutil.FirstLine(string(rr.Output)), Path: path}
}

const missingMessage = "nanolize is not installed — run: uv tool install --python 3.12 git+https://github.com/NVlabs/nanolize.git  (or: marktrail deps --install nanolize)"

// DoctorResult is the outcome of a nanolize doctor run.
type DoctorResult struct {
	// Installed reports whether nanolize was available to run.
	Installed bool `json:"installed"`
	// Root is the repo checked.
	Root string `json:"root"`
	// Output is nanolize's doctor output (or the install hint).
	Output string `json:"output"`
	// ExitCode is nanolize's exit status (127 when not installed).
	ExitCode int `json:"exitCode"`
}

// Doctor runs "nanolize doctor <root>" and captures the result. When
// nanolize is missing, the result carries the install hint instead of an
// error.
func Doctor(root string) (DoctorResult, error) {
	path, err := exec.LookPath("nanolize")
	if err != nil {
		return DoctorResult{Installed: false, Root: root, Output: missingMessage, ExitCode: 127}, nil
	}
	out, err := exec.Command(path, "doctor", root).CombinedOutput()
	res := DoctorResult{Installed: true, Root: root, Output: strings.TrimSpace(string(out))}
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			res.ExitCode = ee.ExitCode()
		} else {
			return res, err
		}
	}
	return res, nil
}

// SkillSnippet is the pointer Marktrail gives agents: where the nano-coding
// skill lives and what it is for. Marktrail never copies it into a ledger —
// the skill belongs to the agent's own skills folder.
func SkillSnippet() string {
	return "nano-coding skill (write lean code from the first pass):\n" +
		"  https://github.com/NVlabs/nanolize/blob/main/nano-skill/SKILL.md\n" +
		"Install it into your agent's skills directory (e.g. ~/.claude/skills/nano-coding/).\n" +
		"To simplify an existing repo: nanolize doctor <repo>, then follow the run page.\n" +
		"Marktrail stays the ledger; nanolize rewrites the source, markdown stays primary."
}

// RunResult is the raw outcome of a nanolize CLI invocation.
type RunResult struct {
	// Command is the nanolize subcommand that ran.
	Command string `json:"command"`
	// ExitCode is nanolize's exit status (127 when not installed).
	ExitCode int `json:"exitCode"`
	// Output is nanolize's stdout+stderr, trimmed.
	Output string `json:"output"`
}

// Run executes an arbitrary nanolize subcommand against root. Used for
// passthrough commands Marktrail does not model (e.g. "nanolize stop").
func Run(root string, args ...string) (RunResult, error) {
	path, err := exec.LookPath("nanolize")
	if err != nil {
		return RunResult{Command: strings.Join(args, " "), ExitCode: 127, Output: missingMessage}, nil
	}
	out, err := exec.Command(path, args...).CombinedOutput()
	res := RunResult{Command: strings.Join(args, " "), Output: strings.TrimSpace(string(out))}
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			res.ExitCode = ee.ExitCode()
		} else {
			return res, err
		}
	} else {
		res.ExitCode = 0
	}
	return res, nil
}
