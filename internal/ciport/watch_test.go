package ciport

import (
  "context"
  "os"
  "path/filepath"
  "sync"
  "testing"
  "time"
)

// TestWatchFiresOnRealFileWrite is the integration test for the ci watch
// trigger: it starts the real fsnotify watcher against a temp dir, writes a
// .go file, and asserts the pipeline callback fires. This proves the watcher
// works end-to-end on Windows (not just the filtering logic).
func TestWatchFiresOnRealFileWrite(t *testing.T) {
  dir := t.TempDir()
  cfg := WatchConfig{
    Root:       dir,
    Debounce:   100 * time.Millisecond,
    Extensions: []string{".go"},
  }
  ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
  defer cancel()

  var (
    mu    sync.Mutex
    fired bool
  )
  done := make(chan struct{})
  go func() {
    _ = Watch(ctx, cfg, func(Result) {
      mu.Lock()
      fired = true
      mu.Unlock()
      close(done)
    })
  }()

  // Give the watcher time to start, then write a .go file.
  time.Sleep(300 * time.Millisecond)
  if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte("package x"), 0o644); err != nil {
    t.Fatal(err)
  }

  select {
  case <-done:
    mu.Lock()
    ok := fired
    mu.Unlock()
    if !ok {
      t.Fatal("watch callback did not fire")
    }
  case <-time.After(6 * time.Second):
    t.Fatal("watch callback never fired within 6s — the fsnotify watcher did not trigger")
  }
}
