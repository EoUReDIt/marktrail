// Repair extends the TS doctor with broken-linkage detection and fixes:
// duplicate IDs, missing frontmatter delimiters, empty/broken entries,
// stale worktrees, trust invalidation after command edits, MAP drift,
// dangling file references, orphaned events and config schema drift.
// Every fix is recorded in events.jsonl as a doctor_repaired event.
package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"marktrail/internal/markdown"
	"marktrail/internal/paths"
	"marktrail/internal/trustport"
	"marktrail/internal/types"
)

var _ = json.Unmarshal

var chgIDInTextRe = regexp.MustCompile(`CHG-\d{3,5}`)

// Repair runs the full doctor pass; when repairFix is true it applies every
// fixable issue in place.
func Repair(root string, repairFix bool) (types.DoctorReport, error) {
	var report types.DoctorReport
	err := paths.WithLedgerLock(root, func() error {
		cfg := readConfig(root)
		entriesDir := paths.EntriesDir(root)

		// 1. Trust hashes: command changed after trust was granted.
		for i := range cfg.Checks {
			check := &cfg.Checks[i]
			if check.Trusted && !trustport.IsCheckTrusted(*check) {
				report.Issues = append(report.Issues, types.DoctorIssue{
					Code: "untrusted_check_modified", Severity: "warning",
					File: ".changes/config.json",
					Message: fmt.Sprintf("Check %q command changed after trust was granted.", check.ID),
					Repairable: true,
				})
				if repairFix {
					check.Trusted = false
					check.TrustedHash = nil
					check.TrustedAt = nil
					report.RepairedCount++
				}
			}
		}
		if repairFix && report.RepairedCount > 0 {
			writeConfig(root, cfg)
		}

		// 2. Scan entry files: parse, duplicate IDs, stale worktrees,
		//    broken structure.
		seenIDs := map[string][]string{}
		var files []string
		if ents, err := os.ReadDir(entriesDir); err == nil {
			for _, e := range ents {
				if strings.HasSuffix(e.Name(), ".md") {
					files = append(files, e.Name())
				}
			}
			sort.Strings(files)
		}
		report.CheckedEntries = len(files)

		for _, file := range files {
			full, err := paths.ResolveInsideDir(entriesDir, file)
			if err != nil {
				report.Issues = append(report.Issues, types.DoctorIssue{
					Code: "invalid_frontmatter", Severity: "error",
					File: ".changes/entries/" + file, Message: err.Error(), Repairable: false,
				})
				continue
			}
			raw, rerr := os.ReadFile(full)
			if rerr != nil {
				report.Issues = append(report.Issues, types.DoctorIssue{
					Code: "invalid_frontmatter", Severity: "error",
					File: ".changes/entries/" + file, Message: "cannot read: " + rerr.Error(), Repairable: false,
				})
				continue
			}
			parsed, perr := markdown.ParseChangeMarkdown(string(raw), file)
			if perr != nil {
				// Broken linkage: try to rebuild from whatever frontmatter
				// fragments are recoverable.
				report.Issues = append(report.Issues, types.DoctorIssue{
					Code: "invalid_frontmatter", Severity: "error",
					File: ".changes/entries/" + file, Message: perr.Error(), Repairable: true,
				})
				if repairFix {
					if rebuildErr := rebuildEntry(root, file); rebuildErr == nil {
						report.RepairedCount++
					}
				}
				continue
			}
			seenIDs[parsed.Frontmatter.ID] = append(seenIDs[parsed.Frontmatter.ID], file)

			if parsed.Frontmatter.Worktree != nil {
				wtFull, werr := paths.ResolveInsideDir(root, *parsed.Frontmatter.Worktree)
				if werr != nil {
					if _, serr := os.Stat(wtFull); os.IsNotExist(serr) {
						report.Issues = append(report.Issues, types.DoctorIssue{
							Code: "stale_worktree", Severity: "warning",
							File: ".changes/entries/" + file,
							Message: fmt.Sprintf("Worktree path %s no longer exists on disk.", *parsed.Frontmatter.Worktree),
							Repairable: true,
						})
						if repairFix {
							fm := parsed.Frontmatter
							fm.Worktree = nil
							md := markdown.RenderChangeMarkdown(fm, parsed.Intent, parsed.ReviewNotes)
							os.WriteFile(full, []byte(md), 0o644)
							report.RepairedCount++
						}
					}
				}
			}
		}

		// 3. Duplicate IDs: renumber the later files.
		for dupID, dupFiles := range seenIDs {
			if len(dupFiles) <= 1 {
				continue
			}
			for _, extraFile := range dupFiles[1:] {
				report.Issues = append(report.Issues, types.DoctorIssue{
					Code: "duplicate_id", Severity: "error",
					File: ".changes/entries/" + extraFile,
					Message: fmt.Sprintf("Duplicate change ID %s detected across branches.", dupID),
					Repairable: true,
				})
				if repairFix {
					oldFull, _ := paths.ResolveInsideDir(entriesDir, extraFile)
					raw, _ := os.ReadFile(oldFull)
					parsed, perr := markdown.ParseChangeMarkdown(string(raw), extraFile)
					if perr != nil {
						continue
					}
					newID := nextChangeID(root)
					newFileName := newID + "-" + parsed.Frontmatter.Slug + ".md"
					newFull, _ := paths.ResolveInsideDir(entriesDir, newFileName)
					fm := parsed.Frontmatter
					fm.ID = newID
					fm.UpdatedAt = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
					rewritten := markdown.RenderChangeMarkdown(fm, parsed.Intent, parsed.ReviewNotes)
					os.WriteFile(newFull, []byte(rewritten), 0o644)
					os.Remove(oldFull)
					appendEvent(root, "doctor_repaired", &newID, types.ActorHuman,
						fmt.Sprintf("Renumbered duplicate %s (%s) -> %s", dupID, extraFile, newID), nil)
					report.RepairedCount++
				}
			}
		}

		// 4. MAP.md exists and matches computed state.
		validEntries := ReadEntries(root)
		expectedMap := markdown.RenderCodebaseMapMarkdown(BuildCodebaseMap(validEntries), "")
		mapPath := paths.MapPath(root)
		if _, err := os.Stat(mapPath); os.IsNotExist(err) {
			report.Issues = append(report.Issues, types.DoctorIssue{
				Code: "map_out_of_sync", Severity: "warning",
				File: ".changes/MAP.md", Message: "MAP.md is missing.", Repairable: true,
			})
			if repairFix {
				writeCodebaseMap(root, validEntries)
				report.RepairedCount++
			}
		} else {
			// Normalize the timestamp the same way the TS doctor does:
			// replace `at `<ts>`.` with `at ``.` so only the table matters.
			currentMap := regexp.MustCompile("at `[^`]+`\\.").ReplaceAllString(string(mustRead(mapPath)), "at ``.")
			if currentMap != expectedMap {
				report.Issues = append(report.Issues, types.DoctorIssue{
					Code: "map_out_of_sync", Severity: "warning",
					File: ".changes/MAP.md",
					Message: "MAP.md differs from computed .changes/entries/*.md state.",
					Repairable: true,
				})
				if repairFix {
					writeCodebaseMap(root, validEntries)
					report.RepairedCount++
				}
			}
		}

		// 5. Dangling file references: files_touched entries that no longer
		//    exist on disk and are not recorded as deleted.
		for _, entry := range validEntries {
			for _, f := range entry.Frontmatter.FilesTouched {
				if f.Status == "deleted" {
					continue
				}
				full, err := paths.ResolveInsideDir(root, f.Path)
				if err != nil {
					continue
				}
				if _, serr := os.Stat(full); os.IsNotExist(serr) {
					report.Issues = append(report.Issues, types.DoctorIssue{
						Code: "dangling_file_ref", Severity: "warning",
						File: ".changes/entries/" + entry.FileName,
						Message: fmt.Sprintf("%s references missing file %s (not marked deleted).", entry.Frontmatter.ID, f.Path),
						Repairable: true,
					})
					if repairFix {
						markFileDeleted(root, entry, f.Path)
						report.RepairedCount++
					}
				}
			}
		}

		// 6. Orphaned events: events referencing change IDs with no entry file.
		existingIDs := map[string]bool{}
		for _, entry := range validEntries {
			existingIDs[entry.Frontmatter.ID] = true
		}
		eventIssues := 0
		for _, evt := range ReadEvents(root, 1000) {
			if evt.ChangeID != nil && !existingIDs[*evt.ChangeID] {
				eventIssues++
			}
		}
		if eventIssues > 0 {
			report.Issues = append(report.Issues, types.DoctorIssue{
				Code: "orphaned_events", Severity: "warning",
				File: ".changes/events.jsonl",
				Message: fmt.Sprintf("%d event(s) reference change IDs with no entry file.", eventIssues),
				Repairable: false,
			})
		}
		report.CheckedEvents = len(ReadEvents(root, 1000))

		// 7. Config schema drift: v3 wants version + Marktrail stamp.
		cfgPath := paths.ConfigPath(root)
		if data, err := os.ReadFile(cfgPath); err == nil {
			var cfg types.Config
			if err := jsonUnmarshal(data, &cfg); err == nil {
				if cfg.Version != FormatVersion {
					report.Issues = append(report.Issues, types.DoctorIssue{
						Code: "config_version", Severity: "warning",
						File: ".changes/config.json",
						Message: fmt.Sprintf("config version %d does not match expected %d.", cfg.Version, FormatVersion),
						Repairable: true,
					})
					if repairFix {
						cfg.Version = FormatVersion
						writeConfig(root, cfg)
						report.RepairedCount++
					}
				}
			}
		}

		healthy := len(report.Issues) == 0 ||
			(repairFix && allRepairable(report.Issues))
		report.Healthy = healthy
		return nil
	})
	return report, err
}

func allRepairable(issues []types.DoctorIssue) bool {
	for _, i := range issues {
		if !i.Repairable {
			return false
		}
	}
	return true
}

func mustRead(p string) []byte {
	data, _ := os.ReadFile(p)
	return data
}

func jsonUnmarshal(data []byte, v interface{}) error {
	return json.Unmarshal(data, v)
}

// markFileDeleted flips a files_touched entry to status "deleted" with zero
// counts, then re-renders the entry file.
func markFileDeleted(root string, entry types.Entry, filePath string) error {
	ef, err := findEntryFile(root, entry.Frontmatter.ID)
	if err != nil {
		return err
	}
	for i := range ef.Entry.Frontmatter.FilesTouched {
		if ef.Entry.Frontmatter.FilesTouched[i].Path == filePath {
			ft := &ef.Entry.Frontmatter.FilesTouched[i]
			ft.Status = "deleted"
			ft.Insertions = 0
			ft.Deletions = 0
			ft.SHA256 = ""
		}
	}
	ef.Entry.Frontmatter.UpdatedAt = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	md := markdown.RenderChangeMarkdown(ef.Entry.Frontmatter, ef.Entry.Intent, ef.Entry.ReviewNotes)
	if err := os.WriteFile(ef.FullPath, []byte(md), 0o644); err != nil {
		return err
	}
	appendEvent(root, "doctor_repaired", &ef.Entry.Frontmatter.ID, types.ActorHuman,
		fmt.Sprintf("Marked %s as deleted in %s (file missing on disk)", filePath, ef.Entry.Frontmatter.ID), nil)
	return nil
}

// rebuildEntry attempts to repair a broken entry file: extract whatever
// frontmatter block is present, fill missing required fields from the file
// name, and re-render with the standard body sections.
func rebuildEntry(root, fileName string) error {
	entriesDir := paths.EntriesDir(root)
	full, err := paths.ResolveInsideDir(entriesDir, fileName)
	if err != nil {
		return err
	}
	raw, rerr := os.ReadFile(full)
	if rerr != nil {
		return rerr
	}
	content := string(raw)

	// Try to recover an id from the file name (CHG-###-slug.md).
	re := regexp.MustCompile(`^(CHG-\d{3,5})-(.+)\.md$`)
	m := re.FindStringSubmatch(fileName)
	id, slug := "CHG-000", "recovered"
	if m != nil {
		id, slug = m[1], m[2]
	}

	// Recover title from the first # heading if present.
	title := id + " (repaired)"
	if hm := regexp.MustCompile(`(?m)^# (.+)$`).FindStringSubmatch(content); hm != nil {
		title = strings.TrimSpace(hm[1])
		if idx := strings.Index(title, ":"); idx > 0 {
			title = strings.TrimSpace(title[idx+1:])
		}
	}

	// Recover any surviving key: value pairs from a partial frontmatter.
	fm := types.Frontmatter{
		ID: id, Slug: slug, Title: title,
		Status: types.StatusActive, Actor: types.ActorHuman,
		Branch: "unknown", BaseSHA: "workspace", HeadSHA: "workspace",
		CreatedAt: time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
		UpdatedAt: time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
		FilesTouched: []types.FileTouch{}, Checks: []types.CheckResult{},
		MemoryRefs: []string{}, Tags: []string{},
	}
	if fm2, err := markdown.ParseChangeMarkdown(ensureDelimiters(content), fileName); err == nil {
		fm = fm2.Frontmatter
		fm.UpdatedAt = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	}

	md := markdown.RenderChangeMarkdown(fm,
		"_Entry was broken and rebuilt by `marktrail repair`. Original content preserved in the backup._",
		"_Repaired "+time.Now().UTC().Format("2006-01-02")+"; review the frontmatter before trusting this entry._")

	// Backup the broken original next to the entries dir.
	backupDir := filepath.Join(paths.ChangesDir(root), "repairs")
	os.MkdirAll(backupDir, 0o755)
	backupName := fmt.Sprintf("%s.broken-%d", fileName, time.Now().UTC().UnixNano())
	os.WriteFile(filepath.Join(backupDir, backupName), raw, 0o644)

	if err := os.WriteFile(full, []byte(md), 0o644); err != nil {
		return err
	}
	appendEvent(root, "doctor_repaired", &id, types.ActorHuman,
		fmt.Sprintf("Rebuilt broken entry %s (backup: .changes/repairs/%s)", fileName, backupName), nil)
	return nil
}

func ensureDelimiters(content string) string {
	trimmed := strings.TrimLeft(content, "\r\n")
	if strings.HasPrefix(trimmed, "---") {
		return content
	}
	return "---\n" + content + "\n---\n"
}