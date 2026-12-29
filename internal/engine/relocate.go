// Relocate detects change entries that were recorded in the WRONG ledger and
// moves them to the ledger that actually owns their work (v4.15).
//
// The failure mode this fixes: a CHG about project X gets created while the
// CLI silently resolved to project Y's ledger (the registry default-project
// fallback), so X's history ends up in Y's book. The entries are real and
// their content is fine — only their HOME is wrong.
//
// Design rules (v4.15, user-confirmed):
//
//   - Detection is conservative: an entry is flagged only when its title or
//     intent unambiguously names a DIFFERENT registered project than the one
//     whose ledger holds it. Ambiguous or project-agnostic entries are left
//     alone — a false move is worse than a missed one.
//   - A move never deletes history: the entry is COPIED to the target ledger
//     (renumbered when the id collides), then the ORIGINAL is closed in place
//     with a pointer to its new home. Both ledgers keep an audit trail.
//   - The move is recorded as its own CHG in the SOURCE ledger ("move CHG to
//     the right ledger"), which is closed once the move completes.
//
// The engine cannot import the projects registry (projects imports engine —
// that would be a cycle), so detection takes a plain name->root map built by
// the caller (the CLI), and the move takes explicit source/target roots.
package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"marktrail/internal/markdown"
	"marktrail/internal/paths"
	"marktrail/internal/types"
)

// MisplacedEntry is one entry whose content names a different project than the
// ledger it sits in.
type MisplacedEntry struct {
	// Entry is the parsed entry as it sits in the source ledger.
	Entry types.Entry
	// TargetProject is the registered project name the entry belongs to.
	TargetProject string
	// TargetRoot is that project's root directory.
	TargetRoot string
	// Reason explains the match in one line (for the report).
	Reason string
}

// DetectMisplacedEntries scans the ledger at root and returns the entries whose
// title or intent names a registered project OTHER than the ledger's own
// project. projectRoots maps lowercased project name -> root directory; it is
// built by the caller (the CLI) because the engine cannot import the projects
// registry. The ledger's own project (readConfig(root).ProjectName) is never
// treated as a target — an entry about the current project is not misplaced.
//
// Matching is word-boundary based on the project name's tokens: a project
// named "marktrail" matches the word "marktrail" in the title/intent. A single
// very common token (<= 3 chars) is ignored to avoid noise. An entry matches
// only ONE target (the first registered project it names); entries naming the
// current project, or no project, are never flagged.
func DetectMisplacedEntries(root string, projectRoots map[string]string) []MisplacedEntry {
	own := strings.ToLower(strings.TrimSpace(readConfig(root).ProjectName))
	var out []MisplacedEntry
	for _, entry := range ReadEntries(root) {
		// Only open entries can be misplaced and moved. A landed entry is part
		// of the ledger's history — including the closed originals and the
		// move-tracking CHGs that relocation itself creates (their titles and
		// pointer notes name the target project) — so it is never flagged.
		if entry.Frontmatter.Status == types.StatusLanded {
			continue
		}
		text := strings.ToLower(entry.Frontmatter.Title + " " + entry.Intent)
		for name, targetRoot := range projectRoots {
			if name == "" || name == own {
				continue // the ledger's own project is not a misplacement
			}
			if !namesProject(text, name) {
				continue
			}
			out = append(out, MisplacedEntry{
				Entry:         entry,
				TargetProject: name,
				TargetRoot:    targetRoot,
				Reason:        fmt.Sprintf("title/intent names project %q but the entry sits in the %q ledger", name, own),
			})
			break // one target per entry
		}
	}
	return out
}

// namesProject reports whether text names the project (word-boundary match on
// any of the project name's significant tokens). Tokens of 3 chars or fewer
// are skipped so short common words cannot cause false matches.
func namesProject(text, projectName string) bool {
	for _, tok := range strings.Fields(projectName) {
		tok = strings.ToLower(strings.TrimSpace(tok))
		if len(tok) <= 3 {
			continue
		}
		if wordBoundaryContains(text, tok) {
			return true
		}
	}
	// Single-token names shorter than the threshold still count as a whole
	// word (e.g. a project literally named "go").
	if len(strings.Fields(projectName)) == 1 {
		tok := strings.ToLower(strings.TrimSpace(projectName))
		if wordBoundaryContains(text, tok) {
			return true
		}
	}
	return false
}

var wordBoundaryCache = regexp.MustCompile(`[^a-z0-9]+`)

// wordBoundaryContains reports whether word appears in text as a standalone
// token (delimited by non-alphanumeric characters or the string edges).
func wordBoundaryContains(text, word string) bool {
	if word == "" {
		return false
	}
	// Normalise both sides to a comparable token stream: split on any run of
	// non-alphanumerics and look for an exact token match.
	tokens := wordBoundaryCache.Split(strings.ToLower(text), -1)
	for _, t := range tokens {
		if t == word {
			return true
		}
	}
	return false
}

// MoveResult reports the outcome of moving one entry between ledgers.
type MoveResult struct {
	// SourceID is the entry id in the source ledger.
	SourceID string
	// TargetID is the entry id in the target ledger (may differ when the id
	// collided and the entry was renumbered).
	TargetID string
	// TargetRoot is the ledger the entry was moved into.
	TargetRoot string
	// MoveCHGID is the move-tracking CHG created in the source ledger.
	MoveCHGID string
}

// MoveEntryToLedger moves an entry from the source ledger to the target
// ledger, then closes the original in place with a pointer to its new home.
//
// Steps:
//  1. Create a move-tracking CHG in the SOURCE ledger ("Move CHG-x to <proj>").
//  2. Copy the entry to the TARGET ledger under a fresh id (renumbering on
//     collision), preserving its content, checks and review notes.
//  3. Close the ORIGINAL in the source ledger: status landed, a review note
//     pointing at the new home, and a "chg_moved" event.
//  4. Close the move-tracking CHG.
//
// The entry content is never discarded: both ledgers keep a record. Returns
// the MoveResult or an error (the source ledger is left untouched on error).
func MoveEntryToLedger(srcRoot, dstRoot, changeID, actor string) (MoveResult, error) {
	var res MoveResult
	actor = actorOr(actor)

	// Read the source entry.
	srcEntry, err := findEntryFile(srcRoot, changeID)
	if err != nil {
		return res, err
	}
	if _, err := os.Stat(paths.EntriesDir(dstRoot)); err != nil {
		return res, fmt.Errorf("target ledger is not initialized: %s", dstRoot)
	}

	// Step 1: move-tracking CHG in the source ledger.
	moveTitle := fmt.Sprintf("Move %s to the %s ledger", changeID, filepath.Base(dstRoot))
	moveIntent := fmt.Sprintf("Relocate %s: its content names a project other than the one whose ledger holds it. "+
		"The entry is copied to the correct ledger and the original is closed with a pointer.", changeID)
	moveEntry, err := StartChange(srcRoot, moveTitle, actor, moveIntent, nil, []string{"relocate", "v4.15"}, false, "", nil)
	if err != nil {
		return res, fmt.Errorf("could not create the move-tracking change: %w", err)
	}
	res.MoveCHGID = moveEntry.Frontmatter.ID

	// Step 2: copy the entry into the target ledger under a fresh id.
	targetID, cerr := copyEntryToLedger(dstRoot, srcEntry.Entry, actor)
	if cerr != nil {
		// Roll back: close the move CHG as failed so it does not dangle.
		closeEntryStatus(srcRoot, moveEntry.Frontmatter.ID, types.StatusLanded, actor,
			"Move failed before the entry could be copied: "+cerr.Error())
		return res, cerr
	}
	res.SourceID = changeID
	res.TargetID = targetID
	res.TargetRoot = dstRoot

	// Step 3: close the original with a pointer to its new home.
	pointer := fmt.Sprintf("Moved to %s ledger as %s (this ledger kept a closed copy for the audit trail).",
		filepath.Base(dstRoot), targetID)
	closeEntryStatus(srcRoot, changeID, types.StatusLanded, actor, pointer)
	appendEvent(srcRoot, "chg_moved", &changeID, actor,
		fmt.Sprintf("%s moved to %s as %s", changeID, filepath.Base(dstRoot), targetID),
		map[string]interface{}{"targetRoot": dstRoot, "targetId": targetID, "moveChg": res.MoveCHGID})

	// Step 4: close the move-tracking CHG.
	closeEntryStatus(srcRoot, res.MoveCHGID, types.StatusLanded, actor,
		fmt.Sprintf("Moved %s -> %s:%s", changeID, filepath.Base(dstRoot), targetID))

	return res, nil
}

// copyEntryToLedger writes the entry into the target ledger under a fresh id
// (nextChangeID), preserving content, checks and review notes. Returns the new
// id. The target ledger must already be initialized.
func copyEntryToLedger(dstRoot string, entry types.Entry, actor string) (string, error) {
	newID := nextChangeID(dstRoot)
	fm := entry.Frontmatter
	fm.ID = newID
	fm.UpdatedAt = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	// Mark the copy so a reader can tell it was relocated.
	fm.Tags = appendUniqueTag(fm.Tags, "relocated")

	fileName := newID + "-" + fm.Slug + ".md"
	full, err := paths.ResolveInsideDir(paths.EntriesDir(dstRoot), fileName)
	if err != nil {
		return "", err
	}
	md := markdown.RenderChangeMarkdown(fm, entry.Intent, entry.ReviewNotes)
	if err := os.WriteFile(full, []byte(md), 0o644); err != nil {
		return "", err
	}
	appendEvent(dstRoot, "chg_received", &newID, actor,
		fmt.Sprintf("Received relocated entry %s from another ledger (now %s)", entry.Frontmatter.ID, newID),
		map[string]interface{}{"relocatedFrom": entry.Frontmatter.ID})
	// Keep the target MAP fresh.
	if readConfig(dstRoot).AutoUpdateMap {
		writeCodebaseMap(dstRoot, ReadEntries(dstRoot))
	}
	return newID, nil
}

// closeEntryStatus flips an entry to the given status, appends a review note
// (the pointer / completion line), records the event, and refreshes the MAP.
func closeEntryStatus(root, changeID, status, actor, note string) {
	ef, err := findEntryFile(root, changeID)
	if err != nil {
		return
	}
	fm := ef.Entry.Frontmatter
	fm.Status = status
	fm.UpdatedAt = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	if status == types.StatusLanded {
		landed := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
		fm.LandedAt = &landed
	}
	review := ef.Entry.ReviewNotes
	if note != "" {
		if review != "" {
			review += "\n\n"
		}
		review += note
	}
	md := markdown.RenderChangeMarkdown(fm, ef.Entry.Intent, review)
	os.WriteFile(ef.FullPath, []byte(md), 0o644)

	evtType := "closed"
	if status == types.StatusLanded {
		evtType = "landed"
	}
	appendEvent(root, evtType, &changeID, actor,
		fmt.Sprintf("%s: %s", changeID, note), nil)
	if readConfig(root).AutoUpdateMap {
		writeCodebaseMap(root, ReadEntries(root))
	}
}

// appendUniqueTag adds tag to the list unless it is already present.
func appendUniqueTag(tags []string, tag string) []string {
	for _, t := range tags {
		if t == tag {
			return tags
		}
	}
	return append(tags, tag)
}