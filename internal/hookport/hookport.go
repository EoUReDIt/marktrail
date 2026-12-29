// Package hookport mirrors server/ledger/hooks.ts: the obsidian export, the
// aletheia JSONL bridge and the trust-gated custom CLI hook.
package hookport

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"marktrail/internal/paths"
	"marktrail/internal/trustport"
	"marktrail/internal/types"
)

var (
	secretRe1 = regexp.MustCompile(`\b(sk-[A-Za-z0-9_-]{12,}|ghp_[A-Za-z0-9]{12,}|AIza[A-Za-z0-9_-]{16,})\b`)
	secretRe2 = regexp.MustCompile(`(?i)(bearer\s+)[A-Za-z0-9._-]{12,}`)
	chgFileRe = regexp.MustCompile(`^CHG-\d+\.md$`)
)

// RedactSecrets mirrors redactSecrets.
func RedactSecrets(input string) string {
	s := secretRe1.ReplaceAllString(input, "[REDACTED_SECRET]")
	s = secretRe2.ReplaceAllString(s, "$1[REDACTED_TOKEN]")
	return s
}

func appendHookLog(root string, record types.HookDispatchRecord) {
	logPath := paths.HookLogsPath(root)
	os.MkdirAll(filepath.Dir(logPath), 0o755)
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s\n", marshalJSON(record))
}

// ReadHookLogs mirrors readHookLogs (newest first).
func ReadHookLogs(root string, limit int) []types.HookDispatchRecord {
	data, err := os.ReadFile(paths.HookLogsPath(root))
	if err != nil {
		return nil
	}
	var parsed []types.HookDispatchRecord
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var rec types.HookDispatchRecord
		if unmarshalJSON(line, &rec) == nil {
			parsed = append(parsed, rec)
		}
	}
	if limit > 0 && len(parsed) > limit {
		parsed = parsed[len(parsed)-limit:]
	}
	// reverse
	for i, j := 0, len(parsed)-1; i < j; i, j = i+1, j-1 {
		parsed[i], parsed[j] = parsed[j], parsed[i]
	}
	return parsed
}

func renderObsidianNote(entry types.Entry, eventName string) string {
	fm := entry.Frontmatter
	refs := "[[Codebase/Unlinked]]"
	if len(fm.MemoryRefs) > 0 {
		refs = strings.Join(fm.MemoryRefs, ", ")
	}
	filesList := "- _None recorded_"
	if len(fm.FilesTouched) > 0 {
		var lines []string
		for _, f := range fm.FilesTouched {
			lines = append(lines, fmt.Sprintf("- `%s` (%s, +%d/-%d)", f.Path, f.Status, f.Insertions, f.Deletions))
		}
		filesList = strings.Join(lines, "\n")
	}

	return fmt.Sprintf(`---
type: change-record
change_id: %s
status: %s
actor: %s
branch: %s
head_sha: %s
event: %s
updated_at: %s
tags:
  - markline
  - change-ledger
---

# %s — %s

Linked Memory: %s

## Intent
%s

## Files Touched
%s

## Review Notes
%s
`, fm.ID, fm.Status, fm.Actor, fm.Branch, fm.HeadSHA, eventName, fm.UpdatedAt,
		fm.ID, fm.Title, refs,
		RedactSecrets(orDefault(entry.Intent, "_No intent provided._")),
		filesList,
		RedactSecrets(orDefault(entry.ReviewNotes, "_None_")))
}

func orDefault(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

// DispatchLifecycleHooks mirrors dispatchLifecycleHooks.
func DispatchLifecycleHooks(root string, hooks types.HookTargetConfig, entry types.Entry, event string) []types.HookDispatchRecord {
	var records []types.HookDispatchRecord
	timestamp := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")

	if event == "on_submit" && !hooks.TriggerOnSubmit {
		return records
	}
	if event == "on_land" && !hooks.TriggerOnLand {
		return records
	}

	fm := entry.Frontmatter

	// 1. Obsidian Vault Markdown Drop
	if hooks.ObsidianExportEnabled {
		exportDir := hooks.ObsidianExportDir
		if exportDir == "" {
			exportDir = ".changes/exports/obsidian"
		}
		dir, err := paths.ResolveInsideDir(root, exportDir)
		if err == nil {
			os.MkdirAll(dir, 0o755)
			notePath := filepath.Join(dir, fm.ID+".md")
			err = os.WriteFile(notePath, []byte(renderObsidianNote(entry, event)), 0o644)

			// Lightweight index note
			if err == nil {
				ents, _ := os.ReadDir(dir)
				var names []string
				for _, e := range ents {
					if chgFileRe.MatchString(e.Name()) {
						names = append(names, e.Name())
					}
				}
				sort.Sort(sort.Reverse(sort.StringSlice(names)))
				var indexLines []string
				indexLines = append(indexLines, "# Markline Obsidian Change Index", "", "Updated: "+timestamp, "")
				for _, n := range names {
					indexLines = append(indexLines, "- [["+strings.TrimSuffix(n, ".md")+"]]")
				}
				indexLines = append(indexLines, "")
				os.WriteFile(filepath.Join(dir, "Ledger Index.md"), []byte(strings.Join(indexLines, "\n")), 0o644)
			}

			detail := fmt.Sprintf("Exported %s.md to %s", fm.ID, exportDir)
			rec := types.HookDispatchRecord{Timestamp: timestamp, Event: event, ChangeID: fm.ID, Target: "obsidian_export"}
			if err != nil {
				rec.Status = "error"
				rec.Detail = err.Error()
			} else {
				rec.Status = "ok"
				rec.Detail = detail
			}
			appendHookLog(root, rec)
			records = append(records, rec)
		}
	}

	// 2. Aletheia JSONL Memory Bridge (redacted, append-only)
	if hooks.AletheiaJsonlEnabled {
		target := hooks.AletheiaJsonlPath
		if target == "" {
			target = ".changes/exports/aletheia-memory.jsonl"
		}
		targetPath, err := paths.ResolveInsideDir(root, target)
		if err == nil {
			os.MkdirAll(filepath.Dir(targetPath), 0o755)
			checksPassed := true
			for _, c := range fm.Checks {
				if c.Status != "passed" {
					checksPassed = false
					break
				}
			}
			filePaths := make([]string, 0, len(fm.FilesTouched))
			for _, f := range fm.FilesTouched {
				filePaths = append(filePaths, f.Path)
			}
			payload := map[string]interface{}{
				"source": "markline", "event": event, "timestamp": timestamp,
				"change_id": fm.ID, "title": RedactSecrets(fm.Title),
				"status": fm.Status, "actor": fm.Actor, "branch": fm.Branch,
				"head_sha": fm.HeadSHA, "files_touched": filePaths,
				"checks_passed": checksPassed, "memory_refs": fm.MemoryRefs,
				"intent": RedactSecrets(entry.Intent),
			}
			f, werr := os.OpenFile(targetPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
			if werr == nil {
				fmt.Fprintf(f, "%s\n", marshalJSON(payload))
				f.Close()
			}
			rec := types.HookDispatchRecord{Timestamp: timestamp, Event: event, ChangeID: fm.ID, Target: "aletheia_jsonl"}
			if werr != nil {
				rec.Status = "error"
				rec.Detail = werr.Error()
			} else {
				rec.Status = "ok"
				rec.Detail = "Appended redacted memory summary to " + target
			}
			appendHookLog(root, rec)
			records = append(records, rec)
		}
	}

	// 3. Custom Local CLI Hook (requires SHA-256 trust gate)
	if hooks.CustomHookEnabled && strings.TrimSpace(hooks.CustomHookCommand) != "" {
		expectedHash := trustport.HashCommand(hooks.CustomHookCommand)
		trusted := hooks.CustomHookTrusted && hooks.CustomHookTrustedHash != nil && *hooks.CustomHookTrustedHash == expectedHash
		if !trusted {
			rec := types.HookDispatchRecord{
				Timestamp: timestamp, Event: event, ChangeID: fm.ID, Target: "custom_cli",
				Status: "skipped",
				Detail: "Blocked by Command Trust Gate: custom hook command requires human trust approval.",
			}
			appendHookLog(root, rec)
			records = append(records, rec)
		} else {
			parsed, perr := trustport.TokenizeCommand(hooks.CustomHookCommand)
			rec := types.HookDispatchRecord{Timestamp: timestamp, Event: event, ChangeID: fm.ID, Target: "custom_cli"}
			if perr != nil {
				rec.Status = "error"
				rec.Detail = perr.Error()
			} else {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				cmd := exec.CommandContext(ctx, parsed.Executable, parsed.Args...)
				cmd.Dir = root
				cmd.Env = append(os.Environ(),
					"MARKLINE_EVENT="+event,
					"MARKLINE_CHANGE_ID="+fm.ID,
					"MARKLINE_STATUS="+fm.Status,
					"MARKLINE_FILE_PATH="+entry.RelativePath,
				)
				if rerr := cmd.Run(); rerr != nil {
					rec.Status = "error"
					rec.Detail = rerr.Error()
				} else {
					rec.Status = "ok"
					rec.Detail = fmt.Sprintf("Executed trusted hook command (%s).", parsed.Executable)
				}
				cancel()
			}
			appendHookLog(root, rec)
			records = append(records, rec)
		}
	}

	return records
}