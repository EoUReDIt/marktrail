// Migration moves legacy ledger layouts into the v3 .changes/ layout:
//
//  1. Legacy Go-stub layout:  .markline/changes/CHG-###.md
//  2. TS v1 layout:           .changes/entries/CHG-###-slug.md  (already v3)
//
// Legacy entries get: a slug from the title, the four body sections (empty
// placeholders), and normalization through the v3 renderer. The original
// files are moved to .changes/migration-backup/<timestamp>/ so nothing is
// ever destroyed. A migration report is printed and appended to events.jsonl.
package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"marktrail/internal/markdown"
	"marktrail/internal/paths"
	"marktrail/internal/types"
)

// MigrationReport summarizes one migration run.
type MigrationReport struct {
	Source       string   `json:"source"`
	Migrated     []string `json:"migrated"`
	Skipped      []string `json:"skipped"`
	BackupDir    string   `json:"backupDir"`
	Conflicts    []string `json:"conflicts"`
	TotalFound   int      `json:"totalFound"`
	// NoLegacy marks the "nothing to migrate" outcome: no legacy
	// .markline/changes/ directory exists (v4.12: this is a successful
	// no-op, not an error — a beginner who never had Markline should not
	// see a red failure).
	NoLegacy bool `json:"noLegacy"`
}

var legacyIDRe = regexp.MustCompile(`^CHG-(\d{3,5})`)

// Migrate scans the legacy .markline/changes/ directory and moves every
// entry into .changes/entries/, normalizing each through the v3 renderer.
// When dryRun is true nothing is written. When there is no legacy directory
// at all, the result is a successful no-op (report.NoLegacy = true), not an
// error.
func Migrate(root string, dryRun bool) (MigrationReport, error) {
	var report MigrationReport
	report.Source = ".markline/changes/"

	err := paths.WithLedgerLock(root, func() error {
		legacyDir := filepath.Join(root, ".markline", "changes")
		ents, err := os.ReadDir(legacyDir)
		if err != nil {
			// v4.12: no legacy directory is a successful no-op, not an
			// error. The caller prints the no-op message.
			report.NoLegacy = true
			return nil
		}

		var files []string
		for _, e := range ents {
			if strings.HasSuffix(e.Name(), ".md") {
				files = append(files, e.Name())
			}
		}
		sort.Strings(files)
		report.TotalFound = len(files)
		if len(files) == 0 {
			// v4.12: an empty legacy directory is also a successful no-op.
			report.NoLegacy = true
			return nil
		}

		// Ensure the v3 ledger exists first (config, events, MAP).
		if !EnsureInitialized(root) {
			if _, err := InitLedger(root, "", types.ActorHuman, false); err != nil {
				return err
			}
		}

		backupDir := ""
		if !dryRun {
			backupDir = filepath.Join(paths.ChangesDir(root), "migration-backup",
				time.Now().UTC().Format("20060102-150405"))
			os.MkdirAll(backupDir, 0o755)
		}
		report.BackupDir = backupDir

		// Collect existing v3 IDs to detect conflicts.
		existing := map[string]string{} // id -> fileName
		for _, e := range ReadEntries(root) {
			existing[e.Frontmatter.ID] = e.FileName
		}

		for _, name := range files {
			src := filepath.Join(legacyDir, name)
			raw, err := os.ReadFile(src)
			if err != nil {
				report.Skipped = append(report.Skipped, name+" (unreadable)")
				continue
			}

			// Parse the legacy frontmatter (stub format: no slug, no body).
			fm, legacyIntent, parseErr := parseLegacyFrontmatter(string(raw), name)
			if parseErr != nil {
				report.Skipped = append(report.Skipped, name+" ("+parseErr.Error()+")")
				continue
			}

			// Conflict: an entry with the same ID already exists in v3.
			if _, clash := existing[fm.ID]; clash {
				report.Conflicts = append(report.Conflicts,
					fmt.Sprintf("%s: %s already exists in .changes/entries/ (kept as-is)", name, fm.ID))
				report.Skipped = append(report.Skipped, name)
				continue
			}

			// Normalize: slug from title, defaults for missing fields.
			fm.Slug = paths.Slugify(fm.Title)
			if fm.Slug == "" {
				fm.Slug = "migrated"
			}
			if fm.Branch == "" {
				fm.Branch = "unknown"
			}
			if fm.BaseSHA == "" {
				fm.BaseSHA = "workspace"
			}
			if fm.HeadSHA == "" {
				fm.HeadSHA = "workspace"
			}
			if fm.FilesTouched == nil {
				fm.FilesTouched = []types.FileTouch{}
			}
			if fm.Checks == nil {
				fm.Checks = []types.CheckResult{}
			}
			if fm.MemoryRefs == nil {
				fm.MemoryRefs = []string{}
			}
			if fm.Tags == nil {
				fm.Tags = []string{}
			}

			newName := fm.ID + "-" + fm.Slug + ".md"
			dest, err := paths.ResolveInsideDir(paths.EntriesDir(root), newName)
			if err != nil {
				report.Skipped = append(report.Skipped, name+" (path escape)")
				continue
			}

			// Legacy stub files have no body sections; the legacy frontmatter
			// "intent:" key was parsed into legacyIntent by the caller below.
			intentText := strings.TrimSpace(legacyIntent)
			if intentText == "" {
				intentText = "_Migrated from the legacy ledger; no intent recorded._"
			}
			review := "_Migrated " + time.Now().UTC().Format("2006-01-02") +
				" from .markline/changes/" + name + " by Marktrail v3._"
			md := markdown.RenderChangeMarkdown(fm, intentText, review)

			if dryRun {
				report.Migrated = append(report.Migrated, name+" -> "+newName+" (dry run)")
				continue
			}

			// Backup original, write normalized entry, remove legacy file.
			os.WriteFile(filepath.Join(backupDir, name), raw, 0o644)
			if err := os.WriteFile(dest, []byte(md), 0o644); err != nil {
				report.Skipped = append(report.Skipped, name+" (write failed: "+err.Error()+")")
				continue
			}
			os.Remove(src)
			report.Migrated = append(report.Migrated, name+" -> "+newName)
			appendEvent(root, "migrated", &fm.ID, types.ActorHuman,
				fmt.Sprintf("Migrated legacy entry %s -> %s (backup: .changes/migration-backup/)", name, newName), nil)
			existing[fm.ID] = newName
		}

		// Remove the legacy dir if now empty, and refresh the MAP.
		if !dryRun {
			remaining, _ := os.ReadDir(legacyDir)
			if len(remaining) == 0 {
				os.Remove(legacyDir)
				os.Remove(filepath.Join(root, ".markline"))
			}
			writeCodebaseMap(root, ReadEntries(root))
		}
		return nil
	})
	return report, err
}

// parseLegacyFrontmatter reads the stub-format frontmatter (id, status,
// title, actor, intent, refs, tags, branch, created_at, updated_at,
// files_touched) into a Frontmatter with safe defaults.
func parseLegacyFrontmatter(content, fileName string) (types.Frontmatter, string, error) {
	var fm types.Frontmatter
	fm.FilesTouched = []types.FileTouch{}
	fm.Checks = []types.CheckResult{}
	fm.MemoryRefs = []string{}
	fm.Tags = []string{}
	intent := ""

	m := regexp.MustCompile(`(?s)^---\r?\n(.*?)\r?\n---`).FindStringSubmatch(content)
	if m == nil {
		return fm, intent, fmt.Errorf("missing frontmatter")
	}
	block := m[1]

	get := func(key string) string {
		for _, ln := range strings.Split(block, "\n") {
			trimmed := strings.TrimSpace(ln)
			if strings.HasPrefix(trimmed, key+":") {
				return strings.TrimSpace(strings.TrimPrefix(trimmed, key+":"))
			}
		}
		return ""
	}

	fm.ID = strings.ToUpper(strings.TrimSpace(get("id")))
	if !legacyIDRe.MatchString(fm.ID) {
		// Fall back to the file name.
		if mm := legacyIDRe.FindStringSubmatch(fileName); mm != nil {
			fm.ID = "CHG-" + mm[1]
		} else {
			return fm, intent, fmt.Errorf("no valid change id")
		}
	}
	fm.Title = strings.Trim(get("title"), "\"")
	if fm.Title == "" {
		fm.Title = fileName
	}
	fm.Status = strings.Trim(get("status"), "\"")
	if !types.ValidStatus(fm.Status) {
		fm.Status = types.StatusActive
	}
	fm.Actor = strings.Trim(get("actor"), "\"")
	if !types.ValidActor(fm.Actor) {
		fm.Actor = types.ActorHuman
	}
	intent = strings.Trim(get("intent"), "\"")
	fm.Branch = strings.Trim(get("branch"), "\"")
	fm.CreatedAt = strings.Trim(get("created_at"), "\"")
	fm.UpdatedAt = strings.Trim(get("updated_at"), "\"")
	if fm.CreatedAt == "" {
		fm.CreatedAt = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	}
	if fm.UpdatedAt == "" {
		fm.UpdatedAt = fm.CreatedAt
	}

	// refs: comma or space separated note list.
	if refs := strings.Trim(get("refs"), "\""); refs != "" {
		for _, r := range strings.FieldsFunc(refs, func(r rune) bool { return r == ',' || r == ' ' }) {
			if r != "" {
				fm.MemoryRefs = append(fm.MemoryRefs, r)
			}
		}
	}
	// tags: comma separated.
	if tags := strings.Trim(get("tags"), "\""); tags != "" {
		for _, t := range strings.Split(tags, ",") {
			t = strings.TrimSpace(t)
			if t != "" {
				fm.Tags = append(fm.Tags, t)
			}
		}
	}
	// files_touched: stub wrote "[]" only; non-empty lists are ignored.
	if ft := strings.Trim(get("files_touched"), "\""); ft != "[]" && ft != "" {
		fm.FilesTouched = []types.FileTouch{}
	}

	return fm, intent, nil
}
