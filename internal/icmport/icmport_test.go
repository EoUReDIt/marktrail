package icmport

import (
	"strings"
	"testing"
)

// TestICMEntryAndContractFiles verifies the entry + contract file names.
func TestICMEntryAndContractFiles(t *testing.T) {
	if ICMEntryFile != "AGENTS.md" {
		t.Errorf("ICMEntryFile = %q, want AGENTS.md", ICMEntryFile)
	}
	if ICMContractFile != "CONTEXT.md" {
		t.Errorf("ICMContractFile = %q, want CONTEXT.md", ICMContractFile)
	}
}

// TestICMNamingValid verifies the ICM naming convention.
func TestICMNamingValid(t *testing.T) {
	valid := []string{
		"AGENTS.md", "CONTEXT.md",       // entry + contract
		"01_research", "02_script",       // stage folders
		"_shared", "_templates",          // workspace folders
		"my-record",                      // kebab-case slug
		"data-customer-list.md",          // typed content file
		"My Record",                      // Title Case record
	}
	for _, name := range valid {
		if !ICMNamingValid(name) {
			t.Errorf("ICMNamingValid(%q) = false, want true", name)
		}
	}
	invalid := []string{
		"my record", // lowercase with space (not kebab, not Title Case)
		"a/b",       // path separator
		"a\\b",      // path separator
	}
	for _, name := range invalid {
		if ICMNamingValid(name) {
			t.Errorf("ICMNamingValid(%q) = true, want false", name)
		}
	}
}

// TestICMContextFile verifies ICM context-file detection.
func TestICMContextFile(t *testing.T) {
	if !ICMContextFile("ICM/01_research/output/research.md") {
		t.Error("ICM/ path should be an ICM context file")
	}
	if !ICMContextFile("icm/AGENTS.md") {
		t.Error("icm/ (lowercase) path should be an ICM context file")
	}
	if ICMContextFile("src/main.go") {
		t.Error("src/ path should not be an ICM context file")
	}
}

// TestICMEnforcementDirective verifies the directive names the framework.
func TestICMEnforcementDirective(t *testing.T) {
	d := ICMEnforcementDirective()
	for _, want := range []string{"AGENTS.md", "CONTEXT.md", "icm-architect"} {
		if !strings.Contains(d, want) {
			t.Errorf("directive should mention %q, got: %q", want, d)
		}
	}
}

// TestGuidanceNamesFramework verifies the guidance names the ICM framework.
func TestGuidanceNamesFramework(t *testing.T) {
	g := Guidance()
	for _, want := range []string{"ICM", "AGENTS.md", "CONTEXT.md", "icm-architect"} {
		if !strings.Contains(g, want) {
			t.Errorf("guidance should mention %q, got: %q", want, g)
		}
	}
}