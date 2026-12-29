// Package paths mirrors server/ledger/paths.ts: directory layout, path
// containment, slugs, change IDs and the ledger lock.
package paths

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// WorkspaceRoot returns the explicit root, MARKLINE_ROOT, or the cwd.
func WorkspaceRoot(customRoot string) (string, error) {
	if customRoot != "" {
		return filepath.Abs(customRoot)
	}
	if env := os.Getenv("MARKLINE_ROOT"); env != "" {
		return filepath.Abs(env)
	}
	return os.Getwd()
}

func ChangesDir(root string) string      { return filepath.Join(root, ".changes") }
func EntriesDir(root string) string      { return filepath.Join(ChangesDir(root), "entries") }
func ExportsDir(root string) string      { return filepath.Join(ChangesDir(root), "exports") }
func ConfigPath(root string) string      { return filepath.Join(ChangesDir(root), "config.json") }
func EventsPath(root string) string      { return filepath.Join(ChangesDir(root), "events.jsonl") }
func MapPath(root string) string         { return filepath.Join(ChangesDir(root), "MAP.md") }
func HookLogsPath(root string) string    { return filepath.Join(ChangesDir(root), "hooks.jsonl") }
func LockPath(root string) string        { return filepath.Join(ChangesDir(root), ".lock") }

// ResolveInsideDir joins target onto baseDir and refuses paths that escape.
func ResolveInsideDir(baseDir, target string) (string, error) {
	resolvedBase, err := filepath.Abs(baseDir)
	if err != nil {
		return "", err
	}
	resolvedTarget, err := filepath.Abs(filepath.Join(resolvedBase, target))
	if err != nil {
		return "", err
	}
	if resolvedTarget != resolvedBase &&
		!strings.HasPrefix(resolvedTarget, resolvedBase+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes allowed directory: %s", target)
	}
	return resolvedTarget, nil
}

var slugClean = regexp.MustCompile(`[^a-z0-9]+`)

// Slugify mirrors paths.ts slugify: lowercase, alnum dashes, max 48 chars.
func Slugify(input string) string {
	s := strings.ToLower(strings.TrimSpace(input))
	s = slugClean.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 48 {
		s = s[:48]
		s = strings.Trim(s, "-")
	}
	if s == "" {
		return "change"
	}
	return s
}

var changeIDRe = regexp.MustCompile(`^CHG-\d{3,5}$`)

// SanitizeChangeId validates and normalizes a CHG- id.
func SanitizeChangeId(id string) (string, error) {
	normalized := strings.ToUpper(strings.TrimSpace(id))
	if !changeIDRe.MatchString(normalized) {
		return "", fmt.Errorf("invalid change ID format: %s", id)
	}
	return normalized, nil
}

// NewEventID mirrors the TS evt_<base36-ms>_<6 hex> shape closely enough to
// stay unique and sortable.
func NewEventID() string {
	b := make([]byte, 3)
	rand.Read(b)
	return fmt.Sprintf("evt_%x_%s", time.Now().UnixMilli(), hex.EncodeToString(b))
}

// WithLedgerLock mirrors withLedgerLock: create .changes/.lock exclusively,
// retry 25 x 40ms, steal locks older than 10s, run fn, always remove.
func WithLedgerLock(root string, fn func() error) error {
	changesDir := ChangesDir(root)
	if err := os.MkdirAll(changesDir, 0o755); err != nil {
		return err
	}
	lockFile := LockPath(root)

	maxAttempts := 25
	for attempt := 0; attempt < maxAttempts; attempt++ {
		f, err := os.OpenFile(lockFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			fmt.Fprintf(f, "%d:%d", os.Getpid(), time.Now().UnixMilli())
			f.Close()
			break
		}
		if !os.IsExist(err) {
			return err
		}
		if st, serr := os.Stat(lockFile); serr == nil {
			if time.Since(st.ModTime()) > 10*time.Second {
				os.Remove(lockFile)
				continue
			}
		}
		if attempt == maxAttempts-1 {
			return fmt.Errorf("timed out waiting for .changes/.lock")
		}
		time.Sleep(40 * time.Millisecond)
	}

	err := fn()
	os.Remove(lockFile)
	return err
}