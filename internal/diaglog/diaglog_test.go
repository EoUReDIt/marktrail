package diaglog

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLogWritesJSONLRelativePath(t *testing.T) {
	root := t.TempDir()
	t.Setenv(envPath, "")
	t.Setenv(envDisable, "")
	p := PathForRoot(root)
	want := filepath.Join(root, filepath.FromSlash(DefaultRelPath))
	if p != want {
		t.Fatalf("PathForRoot = %q, want %q", p, want)
	}
	Log(root, Event{Kind: "info", Flow: "cli", Actor: "agent:opencode", Source: "test", Action: "unit", Status: "ok"})
	f, err := os.Open(p)
	if err != nil {
		t.Fatalf("open log: %v", err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		t.Fatalf("expected one log line")
	}
	var got Event
	if err := json.Unmarshal(sc.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.Timestamp == "" || got.Action != "unit" || got.Actor != "agent:opencode" || got.Flow != "cli" {
		t.Fatalf("unexpected event: %+v", got)
	}
}

func TestStartLogsEndEvent(t *testing.T) {
	root := t.TempDir()
	t.Setenv(envPath, "")
	t.Setenv(envDisable, "")
	end := Start(root, Event{Kind: "action_start", Flow: "ui", Actor: "human", Source: "server", Action: "verify", Target: "CHG-001"})
	end("ok", nil, map[string]any{"x": 1})
	b, err := os.ReadFile(PathForRoot(root))
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	lines := 0
	var sawEnd bool
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	for sc.Scan() {
		lines++
		var e Event
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if e.Kind == "action_end" && e.Status == "ok" && e.Action == "verify" {
			sawEnd = e.DurationMS >= 0
		}
	}
	if lines < 2 || !sawEnd {
		t.Fatalf("expected start+end events, lines=%d sawEnd=%v log=%s", lines, sawEnd, string(b))
	}
}
