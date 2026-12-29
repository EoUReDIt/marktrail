// Package editorport is the Marktrail v4.7 editor integration: one command
// ("marktrail edit") that opens the project for humans and agents alike,
// using the best editor available on the machine.
//
// Detection order (first hit wins):
//
//  1. fresh — the terminal IDE (sinelaw/fresh). Chosen because it works for
//     both audiences: the human clicks/keys through it, the agent can drive
//     it from the CLI, and it is a real editor with a file tree.
//  2. $EDITOR / $VISUAL — the user's own choice when set.
//  3. "code" — VS Code, when installed (the human's familiar GUI).
//  4. notepad — the guaranteed-present fallback on Windows.
//
// Marktrail never vendors an editor (v4.7 item 7 decision: detect +
// delegate). The editor is an optional install; "marktrail deps" reports
// whether fresh is present and how to install it.
//
// Headless rule (v4.7 item 2): when Marktrail launches the editor itself
// (the web UI's edit button, an agent's `marktrail edit --json`), the launch
// goes through termport so no stray console window appears from Marktrail's
// process tree.
package editorport

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"marktrail/internal/termport"
)

// Candidate is one editor Marktrail knows how to launch.
type Candidate struct {
	// Name is the short key ("fresh", "editor", "vscode", "notepad").
	Name string `json:"name"`
	// Title is the human name.
	Title string `json:"title"`
	// Exe is the command probed on PATH ("" for the $EDITOR case).
	Exe string `json:"exe,omitempty"`
	// Installed reports whether the candidate is available.
	Installed bool `json:"installed"`
	// Command is the full command line Marktrail would run (filled when
	// Installed).
	Command string `json:"command,omitempty"`
}

// Detect walks the detection order and returns every candidate with its
// availability, plus the winner (the first installed one).
func Detect(root string) ([]Candidate, Candidate) {
	cands := []Candidate{
		{Name: "fresh", Title: "fresh (terminal IDE)", Exe: "fresh"},
		{Name: "editor", Title: "$EDITOR / $VISUAL", Exe: ""},
		{Name: "vscode", Title: "VS Code", Exe: "code"},
		{Name: "notepad", Title: "Notepad", Exe: "notepad"},
	}
	for i := range cands {
		c := &cands[i]
		switch c.Name {
		case "editor":
			// $EDITOR wins over the GUI editors when set.
			if v := strings.TrimSpace(os.Getenv("EDITOR")); v != "" {
				c.Exe = v
				c.Installed = true
				c.Command = v
			} else if v := strings.TrimSpace(os.Getenv("VISUAL")); v != "" {
				c.Exe = v
				c.Installed = true
				c.Command = v
			}
		default:
			if _, err := exec.LookPath(c.Exe); err == nil {
				c.Installed = true
				c.Command = buildCommand(c.Name, root)
			}
		}
	}
	winner := Candidate{}
	for _, c := range cands {
		if c.Installed {
			winner = c
			break
		}
	}
	return cands, winner
}

// buildCommand assembles the launch command for a candidate at root.
func buildCommand(name, root string) string {
	switch name {
	case "fresh":
		// fresh opens a file tree at the given directory.
		return "fresh " + root
	case "vscode":
		return "code " + root
	case "notepad":
		// notepad wants a file, not a directory; open a marker file so the
		// human lands somewhere useful.
		marker := filepath.Join(root, "README.md")
		if _, err := os.Stat(marker); err != nil {
			marker = root
		}
		return "notepad " + marker
	default:
		return name
	}
}

// Open launches the winner (or the named candidate) at root. When headless
// is true the launch goes through termport.OpenTerminal (no stray console
// from Marktrail's process); otherwise the editor inherits this process's
// console (the normal CLI case, where the user is already in a terminal).
func Open(root, name string, headless bool) (Candidate, error) {
	cands, winner := Detect(root)
	var target Candidate
	if name != "" {
		for _, c := range cands {
			if c.Name == name {
				target = c
				break
			}
		}
		if !target.Installed {
			return target, fmt.Errorf("editor %q is not installed (see: marktrail deps)", name)
		}
	} else {
		target = winner
		if !target.Installed {
			return target, fmt.Errorf("no editor found (install fresh, or set $EDITOR)")
		}
	}

	if headless {
		_, err := termport.OpenTerminal(root, target.Command)
		if err != nil {
			return target, err
		}
		return target, nil
	}

	// Interactive case: run in the current terminal. Split the command on
	// spaces (editors take simple argv here); the first token is the exe.
	parts := strings.Fields(target.Command)
	cmd := exec.Command(parts[0], parts[1:]...)
	cmd.Dir = root
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return target, fmt.Errorf("%s exited: %w", target.Title, err)
	}
	return target, nil
}

// PlatformNote returns the OS-specific hint shown after a launch.
func PlatformNote() string {
	if runtime.GOOS == "windows" {
		return "Windows: fresh runs in the terminal it was launched from."
	}
	return ""
}
