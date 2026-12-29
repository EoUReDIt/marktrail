// Package procutil is the Marktrail v4.7.1 shared child-process helpers.
//
// Before v4.7.1, three packages each carried their own copy of the same tiny
// helpers (codeport and nanolizeport had firstLine, bomport and cli had
// versionSuffix, shortcuts and termport had their own quoting). This package
// is the single home for them, so the four packages stay in sync and the
// duplication cannot drift.
//
// Everything here is deliberately small and dependency-free: it is used by
// the code-graph reader (cgc), the dependency registry (syft/nanolize), the
// terminal launcher, and the shortcut writer.
package procutil

import (
	"os"
	"strings"
)

// FirstLine returns the first non-empty line of s with the surrounding
// whitespace trimmed, or "" when s has none. Used to pull a version string
// out of "tool --version" output.
func FirstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		return s[:i]
	}
	return s
}

// VersionSuffix renders " v1.2.3" for a non-empty version, or "" for an
// empty one, so messages read "cgc 0.6.15 is installed" / "cgc is installed".
func VersionSuffix(v string) string {
	if v == "" {
		return ""
	}
	return " " + v
}

// Quote wraps s in double quotes when it contains whitespace (spaces or
// tabs), so a command line survives the cmd.exe /c parse. Strings without
// whitespace are returned unchanged.
func Quote(s string) string {
	if strings.ContainsAny(s, " \t") {
		return `"` + s + `"`
	}
	return s
}

// QuoteArgs joins parts into a command line, quoting each part that needs
// it (Quote). Used to build the arguments string for a .lnk whose target is
// cmd.exe.
func QuoteArgs(parts ...string) string {
	quoted := make([]string, len(parts))
	for i, p := range parts {
		quoted[i] = Quote(p)
	}
	return strings.Join(quoted, " ")
}

// SplitCSV splits a comma-separated list into trimmed, non-empty parts.
// v4.8: this was copied in both the CLI and the server; procutil is now the
// single home so the two can never drift.
func SplitCSV(raw string) []string {
	if raw == "" {
		return nil
	}
	var out []string
	for _, s := range strings.Split(raw, ",") {
		s = strings.TrimSpace(s)
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// ChildEnv returns the environment for a child process Marktrail spawns for
// the user (terminal, shortcut, tray), with MARKTRAIL_HOME removed.
//
// MARKTRAIL_HOME is a TEST-ISOLATION override (it redirects appsettings and
// the project registry to a temp folder). It must never leak into the
// user-facing processes Marktrail spawns: an inherited override made a tray
// started from a test shell resolve the wrong registry (friction report,
// v4.7 item 4). Tests still set it explicitly via t.Setenv in-process, so
// stripping it from spawned children is safe.
func ChildEnv() []string {
	return stripEnv(os.Environ(), "MARKTRAIL_HOME")
}

// stripEnv removes the named variables from env (case-sensitive names).
func stripEnv(env []string, names ...string) []string {
	out := make([]string, 0, len(env))
	for _, e := range env {
		name := e
		if i := strings.IndexByte(e, '='); i >= 0 {
			name = e[:i]
		}
		drop := false
		for _, n := range names {
			if name == n {
				drop = true
				break
			}
		}
		if !drop {
			out = append(out, e)
		}
	}
	return out
}