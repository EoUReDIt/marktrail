package memoryport

import (
	"strings"
	"testing"
)

// TestDefaultProviders verifies the default set: aletheia (main, 0),
// obsidian (fallback, 1), notion (cloud, 2), icm (session, 3).
func TestDefaultProviders(t *testing.T) {
	ps := DefaultProviders()
	if len(ps) != 4 {
		t.Fatalf("expected 4 default providers, got %d", len(ps))
	}
	if ps[0].Name != "aletheia" || ps[0].Kind != KindMain || ps[0].Precedence != 0 {
		t.Errorf("first provider = %+v, want aletheia/main/0", ps[0])
	}
	if ps[3].Name != "icm" || ps[3].Kind != KindSession {
		t.Errorf("last provider = %+v, want icm/session", ps[3])
	}
}

// TestIsProvider verifies the recognized provider names.
func TestIsProvider(t *testing.T) {
	for _, name := range []string{"aletheia", "obsidian", "notion", "icm"} {
		if !IsProvider(name) {
			t.Errorf("IsProvider(%q) = false, want true", name)
		}
	}
	if IsProvider("agentmemory") {
		t.Error("IsProvider(agentmemory) = true, want false (replaced by icm)")
	}
	if IsProvider("") {
		t.Error("IsProvider(\"\") = true, want false")
	}
}

// TestResolveProvider verifies precedence resolution and disabled skipping.
func TestResolveProvider(t *testing.T) {
	// Default set resolves to aletheia (precedence 0).
	if got := ResolveProvider(DefaultProviders()); got != "aletheia" {
		t.Errorf("ResolveProvider(default) = %q, want aletheia", got)
	}
	// aletheia disabled -> obsidian (next precedence).
	ps := []Provider{
		{Name: "aletheia", Kind: KindMain, Precedence: 0, Enabled: false},
		{Name: "obsidian", Kind: KindFallback, Precedence: 1, Enabled: true},
		{Name: "notion", Kind: KindCloud, Precedence: 2, Enabled: true},
	}
	if got := ResolveProvider(ps); got != "obsidian" {
		t.Errorf("ResolveProvider(aletheia disabled) = %q, want obsidian", got)
	}
	// Empty set resolves to "".
	if got := ResolveProvider(nil); got != "" {
		t.Errorf("ResolveProvider(nil) = %q, want \"\"", got)
	}
	// Out-of-order input is sorted by precedence.
	unordered := []Provider{
		{Name: "notion", Kind: KindCloud, Precedence: 2, Enabled: true},
		{Name: "aletheia", Kind: KindMain, Precedence: 0, Enabled: true},
	}
	if got := ResolveProvider(unordered); got != "aletheia" {
		t.Errorf("ResolveProvider(unordered) = %q, want aletheia", got)
	}
}

// TestICMReplacesAgentMemory verifies icm replaces agentmemory.
func TestICMReplacesAgentMemory(t *testing.T) {
	if !ICMReplacesAgentMemory() {
		t.Error("icm should replace agentmemory")
	}
}

// TestGuidanceNamesProviders verifies the guidance names the environment's
// providers and the precedence order.
func TestGuidanceNamesProviders(t *testing.T) {
	g := Guidance()
	for _, want := range []string{"aletheia", "obsidian", "notion", "icm", "agentmemory"} {
		if !strings.Contains(g, want) {
			t.Errorf("guidance should mention %q, got: %q", want, g)
		}
	}
}