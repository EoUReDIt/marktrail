// Package memoryport is the Marktrail v4.20 memory provider registry
// (CHG-086): users register one or more memory providers, and agents
// resolve memory by walking the registered providers in precedence order.
//
// For this environment (defined previously from AI ECO), the memory context
// is:
//
//   - aletheia  — the main memory area (precedence 0)
//   - obsidian  — the fallback / DR mirror (precedence 1)
//   - notion    — the cloud store (precedence 2)
//   - icm       — per-session context artifacts, replaces agentmemory
//                 (precedence 3)
//
// The registry mirrors blood/design.blood (proved with blood check + blood
// test): MemoryProvider, DefaultProviders, IsProvider, ResolveProvider.
package memoryport

import (
	"fmt"
	"sort"
	"strings"
)

// Provider kinds.
const (
	KindMain     = "main"     // the primary memory area
	KindFallback = "fallback" // the DR mirror / fallback
	KindCloud    = "cloud"    // the cloud store
	KindSession  = "session"  // per-session context artifacts (ICM)
)

// Provider is one registered memory provider.
type Provider struct {
	Name       string `json:"name"`       // aletheia | obsidian | notion | icm
	Kind       string `json:"kind"`       // main | fallback | cloud | session
	Precedence int    `json:"precedence"` // lower = checked first
	Enabled    bool   `json:"enabled"`
}

// DefaultProviders returns the default provider set for this environment
// (the AI ECO definition): aletheia (main, 0), obsidian (fallback, 1),
// notion (cloud, 2), icm (session, replaces agentmemory, 3).
func DefaultProviders() []Provider {
	return []Provider{
		{Name: "aletheia", Kind: KindMain, Precedence: 0, Enabled: true},
		{Name: "obsidian", Kind: KindFallback, Precedence: 1, Enabled: true},
		{Name: "notion", Kind: KindCloud, Precedence: 2, Enabled: true},
		{Name: "icm", Kind: KindSession, Precedence: 3, Enabled: true},
	}
}

// IsProvider reports whether name is a recognized memory provider.
func IsProvider(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "aletheia", "obsidian", "notion", "icm":
		return true
	}
	return false
}

// ResolveProvider walks the registered providers in precedence order and
// returns the first enabled one. Returns "" when none is available.
func ResolveProvider(providers []Provider) string {
	sorted := make([]Provider, len(providers))
	copy(sorted, providers)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].Precedence < sorted[j].Precedence
	})
	for _, p := range sorted {
		if p.Enabled {
			return p.Name
		}
	}
	return ""
}

// ICMReplacesAgentMemory reports whether ICM replaces agentmemory as the
// session memory mechanism (CHG-002 / CHG-086: agentmemory dropped,
// per-session ICM adopted).
func ICMReplacesAgentMemory() bool { return true }

// Guidance returns the human-readable rule the registry enforces — the
// agent-facing text printed by `marktrail memory guidance`.
func Guidance() string {
	return "Memory provider registry (v4.20, CHG-086): register one or more memory providers and " +
		"resolve memory by walking them in precedence order. For this environment: aletheia (main) " +
		"-> obsidian (fallback / DR mirror) -> notion (cloud) -> icm (per-session context, replaces " +
		"agentmemory). ICM is the session context mechanism: agents create context files under ICM/ " +
		"per the ICM framework (see ICM/README.md and the icm-architect skill)."
}

// Status reports the registry state for `marktrail memory status`.
type Status struct {
	Providers    []Provider `json:"providers"`
	Resolved     string     `json:"resolved"`
	ICMReplaces  bool       `json:"icmReplacesAgentMemory"`
	Guidance     string     `json:"guidance"`
}

// BuildStatus assembles the status report for the CLI.
func BuildStatus(providers []Provider) Status {
	if len(providers) == 0 {
		providers = DefaultProviders()
	}
	return Status{
		Providers:   providers,
		Resolved:    ResolveProvider(providers),
		ICMReplaces: ICMReplacesAgentMemory(),
		Guidance:    Guidance(),
	}
}

// FormatStatus renders the status report as human-readable text.
func FormatStatus(st Status) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Memory provider registry (resolved: %s)\n", st.Resolved)
	for _, p := range st.Providers {
		state := "disabled"
		if p.Enabled {
			state = "enabled"
		}
		fmt.Fprintf(&b, "  %-10s %-9s precedence=%d  %s\n", p.Name, p.Kind, p.Precedence, state)
	}
	if st.ICMReplaces {
		b.WriteString("  icm replaces agentmemory (per-session context)\n")
	}
	b.WriteString("\n" + st.Guidance)
	return b.String()
}