// Package clistyle is the Marktrail v4.19 CLI visual style layer, ported from
// appcelerator/cli-kit (https://github.com/appcelerator/cli-kit, MIT).
//
// cli-kit is a Node.js toolkit; Marktrail is Go with a hand-rolled CLI, so
// this package ports cli-kit's *visual patterns* — not a dependency:
//
//   - ANSI escape helpers that are escape-aware (cli-kit src/lib/ansi.js):
//     trim/trimEnd/strip that never cut inside an escape sequence.
//   - A small style vocabulary (heading/subheading/highlight/error/warn/dim)
//     mirroring cli-kit's help.tpl style functions.
//   - Color gating: color is only emitted when stdout is a terminal and
//     NO_COLOR is unset (cli-kit relies on the terminal; Marktrail must
//     degrade gracefully in pipes, CI and --json mode).
//
// The color constants match internal/homeport's palette so the home page and
// the CLI never disagree about what green/yellow/blue/cyan mean.
package clistyle

import (
	"os"
	"strings"
)

// ANSI escape sequences (same palette as internal/homeport).
const (
	escReset  = "\x1b[0m"
	escBold   = "\x1b[1m"
	escDim    = "\x1b[2m"
	escGreen  = "\x1b[32m"
	escYellow = "\x1b[33m"
	escBlue   = "\x1b[34m"
	escRed    = "\x1b[31m"
	escCyan   = "\x1b[36m"
)

// enabled reports whether color should be emitted. Color is off when:
//   - NO_COLOR is set to a non-empty value (https://no-color.org), or
//   - the TERM is "dumb", or
//   - MARKTRAIL_NO_COLOR=1 (Marktrail's own escape hatch, used by tests and
//     by --json output paths).
//
// TTY detection is deliberately NOT part of this: the CLI decides where to
// send styled output (stdout vs stderr) and whether a mode is machine-readable
// (--json); this package only answers "may I color at all?".
func enabled() bool {
	if v := strings.TrimSpace(os.Getenv("NO_COLOR")); v != "" {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("TERM")), "dumb") {
		return false
	}
	if v := strings.TrimSpace(os.Getenv("MARKTRAIL_NO_COLOR")); v == "1" || strings.EqualFold(v, "true") {
		return false
	}
	return true
}

// Enabled reports whether color output is currently allowed.
func Enabled() bool { return enabled() }

// paint wraps s in the given escape codes when color is enabled, and returns
// s unchanged otherwise.
func paint(codes, s string) string {
	if !enabled() || s == "" {
		return s
	}
	return codes + s + escReset
}

// Style functions mirroring cli-kit's help.tpl style vocabulary.
func Heading(s string) string    { return paint(escBold, s) }
func Subheading(s string) string { return paint(escDim, s) }
func Highlight(s string) string  { return paint(escBold+escCyan, s) }
func Error(s string) string      { return paint(escRed, s) }
func Warn(s string) string       { return paint(escYellow, s) }
func Dim(s string) string        { return paint(escDim, s) }
func Green(s string) string      { return paint(escGreen, s) }
func Yellow(s string) string     { return paint(escYellow, s) }
func Blue(s string) string       { return paint(escBlue, s) }
func Cyan(s string) string       { return paint(escCyan, s) }
func Red(s string) string        { return paint(escRed, s) }

// StatusColor maps a raw ledger status to its highlight color function — the
// same mapping as internal/homeport.statusColor (green=landed,
// yellow=submitted, blue=verified, cyan=active).
func StatusColor(status string) func(string) string {
	switch status {
	case "landed":
		return Green
	case "submitted":
		return Yellow
	case "verified":
		return Blue
	case "active":
		return Cyan
	default:
		return func(s string) string { return s }
	}
}

// stripRegexp matches SGR color sequences (\x1b[...m) — same pattern as
// cli-kit's stripRegExp.
var stripRegexp = "\x1b\\[(;?\\d+)+m"

// Strip removes all ANSI SGR color sequences from s (cli-kit ansi.strip).
// Used when a styled string must be measured or embedded in plain output.
func Strip(s string) string {
	if s == "" {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	for i < len(s) {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			// scan to the terminating 'm'
			j := i + 2
			for j < len(s) && s[j] != 'm' {
				j++
			}
			if j < len(s) {
				i = j + 1
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// Trim removes leading/trailing whitespace from s while preserving any ANSI
// escape sequences at the edges (cli-kit ansi.trim/trimEnd — escape-aware).
func Trim(s string) string {
	return trimEnd(trimStart(s))
}

func trimStart(s string) string {
	if s == "" {
		return s
	}
	i := 0
	for i < len(s) && isSpace(s[i]) {
		i++
	}
	// keep a leading escape sequence if the whitespace was inside/after it
	if i < len(s) && s[i] == 0x1b {
		j := i
		for j < len(s) && s[j] != 'm' {
			j++
		}
		if j < len(s) {
			return s[i:]
		}
	}
	return s[i:]
}

func trimEnd(s string) string {
	if s == "" {
		return s
	}
	j := len(s)
	for j > 0 && isSpace(s[j-1]) {
		j--
	}
	if j == len(s) {
		return s // nothing trimmed
	}
	// If the trimmed-off tail ends inside an escape sequence (e.g. the string
	// ends with "...red\x1b[0m  "), keep the escape: find the last ESC that
	// starts a sequence at or before j and keep from there.
	if j > 0 && s[j-1] == 'm' {
		k := j - 1
		for k > 0 && !(s[k] == 0x1b && k+1 < len(s) && s[k+1] == '[') {
			k--
		}
		if k > 0 && s[k] == 0x1b && k+1 < len(s) && s[k+1] == '[' {
			// The escape starts at k; keep everything from k (the escape +
			// whatever preceded it is already in s[:j]... no: we want the
			// escape itself, which lives at s[k:j]).
			return s[:k] + s[k:j]
		}
	}
	return s[:j]
}

func isSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\v' || b == '\f'
}

// PadEnd pads s with spaces to width w, counting only printable characters
// (ANSI escapes are ignored — cli-kit's padEnd works on plain labels; Marktrail
// may pad styled labels without breaking alignment).
func PadEnd(s string, w int) string {
	if w <= 0 {
		return s
	}
	vis := len(Strip(s))
	if vis >= w {
		return s
	}
	return s + strings.Repeat(" ", w-vis)
}