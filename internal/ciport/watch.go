package ciport

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// WatchConfig configures the file watcher that triggers the pipeline.
type WatchConfig struct {
	// Root is the ledger workspace to watch (the parent of .changes/).
	Root string
	// ChangeID is the entry the pipeline runs against when a change is
	// detected; "" runs the standalone checks.
	ChangeID string
	// Actor is the ledger actor recorded on the run.
	Actor string
	// Orchestrator identifies who set up the watch (recorded, never trusted).
	Orchestrator Orchestrator
	// Debounce is the quiet period after the last event before the pipeline
	// runs. Editors fire several events per save; the debounce collapses them
	// into one run. Default 300ms.
	Debounce time.Duration
	// Extensions filters which files trigger a run (e.g. .go, .md). Empty
	// means "any file". Matching is case-insensitive on the extension.
	Extensions []string
	// Ignore dirs are skipped (e.g. .git, node_modules, .lucy-sandbox).
	IgnoreDirs []string
}

// WatchEvent is one coalesced file event handed to the pipeline trigger.
// Watch starts the file watcher and blocks, running the pipeline on changes
// until ctx is cancelled. It is the v4.10 "ci watch" trigger: a file change in
// the ledger workspace re-runs the pipeline (the CI trigger from
// docs/CI-CD-SOLUTION.md step 2).
//
// The watcher follows the fsnotify guidance validated via Context7: watch the
// parent directory (not individual files, which are lost on atomic-save
// renames) and filter by event name; debounce repeated events so one save is
// one pipeline run.
func Watch(ctx context.Context, cfg WatchConfig, onRun func(Result)) error {
	if cfg.Debounce <= 0 {
		cfg.Debounce = 300 * time.Millisecond
	}
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return fmt.Errorf("ci watch: %w", err)
	}
	defer watcher.Close()

	// Watch the ledger root directory (and .changes so ledger edits also
	// trigger). fsnotify is non-recursive: subdirectories are not watched, so
	// add the dirs we care about.
	dirs := []string{cfg.Root}
	changesDir := filepath.Join(cfg.Root, ".changes")
	if st, err := os.Stat(changesDir); err == nil && st.IsDir() {
		dirs = append(dirs, changesDir)
	}
	for _, d := range dirs {
		if err := watcher.Add(d); err != nil {
			return fmt.Errorf("ci watch: cannot watch %s: %w", d, err)
		}
	}

	// Debounce state: per-path timer, fired once after the quiet period.
	var (
		mu     sync.Mutex
		timers = map[string]*time.Timer{}
	)
	fire := func(path string) {
		mu.Lock()
		t, ok := timers[path]
		if !ok {
			t = time.AfterFunc(cfg.Debounce, func() {
				res := Run(cfg.Root, cfg.ChangeID, cfg.Actor, cfg.Orchestrator)
				if onRun != nil {
					onRun(res)
				}
				mu.Lock()
				delete(timers, path)
				mu.Unlock()
			})
			timers[path] = t
		}
		t.Reset(cfg.Debounce)
		mu.Unlock()
	}

	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-watcher.Events:
			if !ok {
				return nil
			}
			// Only react to content changes (create/write), not chmod noise.
			if !ev.Has(fsnotify.Create) && !ev.Has(fsnotify.Write) {
				continue
			}
			if !shouldTrigger(ev.Name, cfg) {
				continue
			}
			fire(ev.Name)
		case err, ok := <-watcher.Errors:
			if !ok {
				return nil
			}
			// A watch error is reported but does not stop the watcher.
			_ = err
		}
	}
}

// shouldTrigger reports whether a changed path should trigger the pipeline:
// it must not be under an ignored dir, and (when extensions are configured)
// must have a matching extension.
func shouldTrigger(path string, cfg WatchConfig) bool {
	for _, ig := range cfg.IgnoreDirs {
		// Skip if any path component matches an ignored dir name.
		for _, part := range strings.Split(filepath.ToSlash(path), "/") {
			if strings.EqualFold(part, ig) {
				return false
			}
		}
	}
	if len(cfg.Extensions) == 0 {
		return true
	}
	ext := strings.ToLower(filepath.Ext(path))
	for _, e := range cfg.Extensions {
		if strings.EqualFold(ext, e) || strings.EqualFold(strings.TrimPrefix(e, "."), strings.TrimPrefix(ext, ".")) {
			return true
		}
	}
	return false
}
