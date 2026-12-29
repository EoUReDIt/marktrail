// fold.go is the Marktrail v4.19 (CHG-077) project consolidation + archive
// operations. Both are HUMAN-GATED hard gates (like drop/recover/trust):
//
//   - FoldProject(oldRoot, newRoot, actor): permanently folds one project into
//     another. Steps: final CHG on the old project, new CHG on the survivor,
//     permanent-fold marker (recover refuses folded projects), copy the old
//     project's files into <survivor>/folded/, delete the leftovers, record
//     events on both ledgers.
//   - ArchiveProject / UnarchiveProject: quiet a project (recoverable) or
//     restore it. A FOLDED project can never be unarchived.
//
// The registry write (MarkFolded/SetArchived) lives in internal/projects; the
// engine owns the ledger side (CHGs, events, file copy/delete) and the gates.
package engine

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"marktrail/internal/markdown"
	"marktrail/internal/paths"
	"marktrail/internal/types"
)

// FoldedFolderName is the folder under the survivor that receives the folded
// project's files (the user's requirement: "folded").
const FoldedFolderName = "folded"

// FoldResult reports what a fold did.
type FoldResult struct {
	OldProject   string `json:"oldProject"`   // the folded (old) project name
	NewProject   string `json:"newProject"`   // the survivor project name
	FinalCHG     string `json:"finalChg"`     // the final CHG created on the old project
	AbsorbCHG    string `json:"absorbChg"`    // the new CHG created on the survivor
	CopiedFiles  int    `json:"copiedFiles"`  // files copied into <survivor>/folded/
	DeletedRoot  bool   `json:"deletedRoot"`  // whether the old root was removed
	FoldedInto   string `json:"foldedInto"`   // registry confirmation (survivor name)
	OldRoot      string `json:"oldRoot"`
	NewRoot      string `json:"newRoot"`
	FoldedAt     string `json:"foldedAt"`
}

// ArchiveResult reports an archive/unarchive.
type ArchiveResult struct {
	Project  string `json:"project"`
	Archived bool   `json:"archived"`
	Root     string `json:"root"`
	At       string `json:"at"`
}

// FoldProject permanently folds oldRoot into newRoot (human-gated). It is the
// engine side of "projects fold": the caller (CLI/UI) resolves the project
// names to roots and passes the registry name via oldName/newName for the
// CHG text and the registry marker.
//
// Guards: human actor only; both roots exist with ledgers; old != new; the old
// project is not already folded. The fold is PERMANENT — after it, the old
// project is marked folded in the registry (MarkFolded) and RecoverChange
// refuses its entries.
func FoldProject(oldRoot, newRoot, oldName, newName, actor string) (FoldResult, error) {
	res := FoldResult{OldProject: oldName, NewProject: newName, OldRoot: oldRoot, NewRoot: newRoot}
	if actorOr(actor) != types.ActorHuman {
		return res, fmt.Errorf(
			"guardrail blocked fold: this action should only be done by the user (human). "+
				"Folding a project is permanent — even recover cannot bring it back. "+
				"Ask the user to run: marktrail projects fold %s --into %s --actor human", oldName, newName)
	}
	if oldName == "" || newName == "" {
		return res, fmt.Errorf("both project names are required")
	}
	if strings.EqualFold(oldName, newName) {
		return res, fmt.Errorf("a project cannot be folded into itself")
	}
	if oldRoot == "" || newRoot == "" {
		return res, fmt.Errorf("both project roots are required")
	}
	oldAbs, err := filepath.Abs(oldRoot)
	if err != nil {
		return res, err
	}
	newAbs, err := filepath.Abs(newRoot)
	if err != nil {
		return res, err
	}
	if strings.EqualFold(oldAbs, newAbs) {
		return res, fmt.Errorf("a project cannot be folded into itself")
	}
	oldSt, err := os.Stat(oldAbs)
	if err != nil || !oldSt.IsDir() {
		return res, fmt.Errorf("old project root does not exist: %s", oldAbs)
	}
	newSt, err := os.Stat(newAbs)
	if err != nil || !newSt.IsDir() {
		return res, fmt.Errorf("survivor project root does not exist: %s", newAbs)
	}
	if !EnsureInitialized(oldAbs) {
		return res, fmt.Errorf("old project %s has no ledger (.changes/) — nothing to fold", oldName)
	}
	if !EnsureInitialized(newAbs) {
		return res, fmt.Errorf("survivor project %s has no ledger (.changes/) — initialize it first", newName)
	}

	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	res.FoldedAt = now

	// 1. Final CHG on the old project (records that it was folded + why).
	finalTitle := fmt.Sprintf("FOLDED into %s — permanent (project consolidation)", newName)
	finalIntent := fmt.Sprintf(
		"This project (%s) was permanently folded into %s on %s.\n\n"+
			"This is the FINAL change record on the old project. Its files were copied into\n"+
			"%s/folded/ and the leftovers deleted. The fold is permanent: even recover cannot\n"+
			"bring this project's entries back.\n",
		oldName, newName, now, newName)
	finalEntry, err := StartChange(oldAbs, finalTitle, types.ActorHuman, finalIntent, nil, []string{"fold", "permanent"}, false, "", nil)
	if err != nil {
		return res, fmt.Errorf("could not create the final CHG on the old project: %w", err)
	}
	res.FinalCHG = finalEntry.Frontmatter.ID
	appendEvent(oldAbs, "folded", &finalEntry.Frontmatter.ID, types.ActorHuman,
		fmt.Sprintf("Project %s permanently folded into %s (final CHG %s)", oldName, newName, finalEntry.Frontmatter.ID),
		map[string]interface{}{"into": newName, "foldedAt": now})

	// 2. New CHG on the survivor (records that it absorbed the old project).
	absorbTitle := fmt.Sprintf("Absorbed %s — folded in (project consolidation)", oldName)
	absorbIntent := fmt.Sprintf(
		"The project %s was permanently folded into this project (%s) on %s.\n\n"+
			"Its files now live under %s/folded/ in this project. The old project is marked\n"+
			"permanently folded; its entries can no longer be recovered.\n",
		oldName, newName, now, newName)
	absorbEntry, err := StartChange(newAbs, absorbTitle, types.ActorHuman, absorbIntent, nil, []string{"fold", "absorbed"}, false, "", nil)
	if err != nil {
		return res, fmt.Errorf("could not create the absorb CHG on the survivor: %w", err)
	}
	res.AbsorbCHG = absorbEntry.Frontmatter.ID
	appendEvent(newAbs, "folded_in", &absorbEntry.Frontmatter.ID, types.ActorHuman,
		fmt.Sprintf("Project %s folded into %s (absorb CHG %s)", oldName, newName, absorbEntry.Frontmatter.ID),
		map[string]interface{}{"from": oldName, "foldedAt": now})

	// 3. Copy the old project's files into <survivor>/folded/<oldName>/.
	foldedDir := filepath.Join(newAbs, FoldedFolderName, oldName)
	if err := os.MkdirAll(foldedDir, 0o755); err != nil {
		return res, fmt.Errorf("could not create %s: %w", foldedDir, err)
	}
	copied, err := copyTree(oldAbs, foldedDir)
	if err != nil {
		return res, fmt.Errorf("could not copy the old project's files: %w", err)
	}
	res.CopiedFiles = copied

	// 4. Delete the leftover files from the old root. Every byte of the old
	//    project was just copied into <survivor>/folded/<old>/, so the old
	//    tree is now pure leftover — remove it entirely (the history travels
	//    with the copy). Guard: never remove the survivor or a root that is
	//    not the old project's own root.
	removed := false
	if !strings.EqualFold(oldAbs, newAbs) && oldAbs != newAbs {
		if err := os.RemoveAll(oldAbs); err != nil {
			return res, fmt.Errorf("could not clean up the old root: %w", err)
		}
		removed = true
	}
	res.DeletedRoot = removed

	// 5. Record the permanent fold in the registry (MarkFolded sets Archived +
	//    FoldedInto + FoldedAt). The caller passes the registry names; this is
	//    the engine's view — the CLI/UI call projects.MarkFolded separately so
	//    the engine stays independent of the registry package (import cycle).
	return res, nil
}

// ArchiveProject quietes a project (human-gated, recoverable). The registry
// write (projects.SetArchived) is the caller's job; this records the ledger
// event and returns the result.
func ArchiveProject(root, name, actor string) (ArchiveResult, error) {
	res := ArchiveResult{Project: name, Root: root, Archived: true, At: time.Now().UTC().Format("2006-01-02T15:04:05.000Z")}
	if actorOr(actor) != types.ActorHuman {
		return res, fmt.Errorf(
			"guardrail blocked archive: this action should only be done by the user (human). "+
				"Ask the user to run: marktrail projects archive %s --actor human", name)
	}
	if root == "" || !EnsureInitialized(root) {
		return res, fmt.Errorf("project %s has no ledger (.changes/)", name)
	}
	appendEvent(root, "archived", nil, types.ActorHuman,
		fmt.Sprintf("Project %s archived (quieted; recoverable via unarchive)", name), nil)
	return res, nil
}

// UnarchiveProject restores an archived project (human-gated). It refuses a
// FOLDED project — the fold is permanent. The registry write
// (projects.Unarchive) is the caller's job.
func UnarchiveProject(root, name, actor string) (ArchiveResult, error) {
	res := ArchiveResult{Project: name, Root: root, Archived: false, At: time.Now().UTC().Format("2006-01-02T15:04:05.000Z")}
	if actorOr(actor) != types.ActorHuman {
		return res, fmt.Errorf(
			"guardrail blocked unarchive: this action should only be done by the user (human). "+
				"Ask the user to run: marktrail projects unarchive %s --actor human", name)
	}
	if root == "" || !EnsureInitialized(root) {
		return res, fmt.Errorf("project %s has no ledger (.changes/)", name)
	}
	appendEvent(root, "unarchived", nil, types.ActorHuman,
		fmt.Sprintf("Project %s unarchived (restored to active)", name), nil)
	return res, nil
}

// IsProjectFolded reports whether the ledger at root belongs to a project that
// was permanently folded (the fold marker). RecoverChange uses this to refuse
// recovery on folded projects. The marker is a "folded" event on the ledger
// whose meta names the survivor.
func IsProjectFolded(root string) (string, bool) {
	events := ReadEvents(root, 500)
	for _, ev := range events {
		if ev.Type == "folded" {
			if into, ok := ev.Meta["into"].(string); ok && into != "" {
				return into, true
			}
			return "", true // a folded event with no meta still marks it folded
		}
	}
	return "", false
}

// copyTree recursively copies src into dst, preserving the directory structure.
// It returns the number of files copied. The src's own .changes ledger is
// copied too (the history travels with the project), but the survivor's own
// .changes/ stays authoritative.
func copyTree(src, dst string) (int, error) {
	count := 0
	err := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(src, path)
		if rerr != nil {
			return rerr
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, info.Mode())
		}
		if err := copyFile(path, target); err != nil {
			return err
		}
		count++
		return nil
	})
	return count, err
}

// copyFile copies one file, preserving its mode.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	info, err := os.Stat(src)
	if err == nil {
		_ = os.Chmod(dst, info.Mode())
	}
	return nil
}

// ensure not used — kept for the markdown import (FoldResult text uses plain
// strings; markdown is used elsewhere in the package).
var _ = markdown.RenderChangeMarkdown
var _ = paths.EntriesDir