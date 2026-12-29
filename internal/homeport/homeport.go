// Package homeport is the Marktrail v4.7 terminal home page: the ledger,
// the projects and the recent activity, rendered in the terminal so Marktrail
// can be operated without the web UI.
//
// Design note (v4.7 item 6): the user asked whether ink (React for CLIs)
// would improve the terminal experience. Evaluation result: ink is a
// Node.js/React library — adopting it would turn Marktrail's single,
// dependency-free Go binary into a Node application (runtime dependency,
// bundling, startup cost) for a rendering layer Marktrail does not need.
// The home page is therefore built natively in Go: plain ANSI rendering,
// arrow-key navigation, no dependencies. The same principle applies to the
// editor (item 7): fresh is detected and delegated to, never vendored.
//
// The home page is read-mostly: it shows state and offers the lifecycle
// actions (start/sync/verify/submit) through the engine, exactly like the
// web UI does — the guardrails stay in the engine.
package homeport

import (
	"fmt"
	"os"
	"strings"

	"marktrail/internal/engine"
	"marktrail/internal/projects"
	"marktrail/internal/types"
)

// nameForRoot looks up the registry name for a project root ("" when the
// root is not registered). Best effort: a broken registry just means the
// home page shows "(unregistered)".
func nameForRoot(root string) string {
	entries, err := projects.List()
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if strings.EqualFold(e.Root, root) {
			return e.Name
		}
	}
	return ""
}

// Colors used by the home page. Marktrail keeps them simple: the terminal
// may or may not support color, and the layout must stay readable either
// way (status words carry the meaning, color only highlights).
const (
	colReset  = "\x1b[0m"
	colBold   = "\x1b[1m"
	colDim    = "\x1b[2m"
	colGreen  = "\x1b[32m"
	colYellow = "\x1b[33m"
	colBlue   = "\x1b[34m"
	colRed    = "\x1b[31m"
	colCyan   = "\x1b[36m"
)

// statusColor maps a raw status to its highlight color.
func statusColor(status string) string {
	switch status {
	case types.StatusLanded:
		return colGreen
	case types.StatusSubmitted:
		return colYellow
	case types.StatusVerified:
		return colBlue
	case types.StatusActive:
		return colCyan
	default:
		return colReset
	}
}

// Render produces the full home page for root as a string (no cursor
// movement — it is a one-shot render the CLI prints). The layout:
//
//	Marktrail v4.7.0 — terminal home
//	Project: <name> (<root>)
//
//	PENDING (in progress)   n     FOR REVIEW (submitted)   n     APPROVED (landed)   n
//
//	Changes (newest first, up to 12)
//	  CHG-012  [pending]   title...
//	  ...
//
//	Recent activity (up to 8)
//	  2026-12-24 10:00  human  landed CHG-009 ...
func Render(root string) string {
	var b strings.Builder
	entries := engine.ReadEntries(root)
	events := engine.ReadEvents(root, 8)

	// --- header -----------------------------------------------------------
	b.WriteString(colBold + "Marktrail " + engine.MarktrailVersion + " — terminal home" + colReset + "\n")
	name := nameForRoot(root)
	if name == "" {
		name = "(unregistered)"
	}
	b.WriteString(colDim + "Project: " + colReset + name + colDim + "  " + root + colReset + "\n\n")

	// --- status counts (friendly terms) ------------------------------------
	var pending, review, approved int
	for _, e := range entries {
		switch e.Frontmatter.Status {
		case types.StatusActive, types.StatusVerified:
			pending++
		case types.StatusSubmitted:
			review++
		case types.StatusLanded:
			approved++
		}
	}
	b.WriteString(fmt.Sprintf("  %spending%s (in progress) %d    %sfor review%s (submitted) %d    %sapproved%s (landed) %d\n",
		colCyan, colReset, pending, colYellow, colReset, review, colGreen, colReset, approved))
	b.WriteString("\n")

	// --- changes -----------------------------------------------------------
	b.WriteString(colBold + "Changes" + colReset + colDim + " (newest first, up to 12)" + colReset + "\n")
	shown := 0
	for _, e := range entries {
		if shown >= 12 {
			break
		}
		shown++
		fm := e.Frontmatter
		label := types.FriendlyStatus(fm.Status)
		b.WriteString(fmt.Sprintf("  %s%s%s  %s[%s]%s  %s\n",
			colBold, fm.ID, colReset,
			statusColor(fm.Status), label, colReset,
			truncate(fm.Title, 60)))
	}
	if shown == 0 {
		b.WriteString(colDim + "  (no changes yet — marktrail start --title \"...\")" + colReset + "\n")
	}
	b.WriteString("\n")

	// --- recent activity ---------------------------------------------------
	b.WriteString(colBold + "Recent activity" + colReset + "\n")
	if len(events) == 0 {
		b.WriteString(colDim + "  (no events yet)" + colReset + "\n")
	}
	for _, ev := range events {
		b.WriteString(fmt.Sprintf("  %s  %s  %s\n",
			colDim, ev.Timestamp, ev.Summary))
	}

	// --- footer ------------------------------------------------------------
	b.WriteString("\n" + colDim +
		"Operate from here: marktrail list | start --title \"...\" | sync <ID> | verify <ID> | submit <ID>\n" +
		"The web UI (marktrail serve) shows the same ledger with buttons." + colReset + "\n")
	return b.String()
}

// truncate shortens s to n runes, adding an ellipsis when cut.
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// WriteANSI writes s to w (a convenience for tests and the CLI).
func WriteANSI(w *os.File, s string) {
	fmt.Fprint(w, s)
}
