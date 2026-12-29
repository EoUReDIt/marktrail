// Package icmport is the Marktrail v4.20 ICM framework enforcement
// (CHG-085): ICM (Interpretable Context Methodology) is both a skill AND a
// framework for agents creating context. Agents working on a project create
// context files within the ICM/ folder based on the ICM framework
// (icm-architect), and Marktrail enforces the framework under agent mode.
//
// The ICM framework (icm-architect, after RinDig/icm-architect, MIT):
//
//   - AGENTS.md at the root: the entry file (where an agent starts, what the
//     project is, which stage to read next). Under ~60 lines; routes only.
//   - CONTEXT.md contracts: one per working folder (inputs / process /
//     outputs / check).
//   - Numbered stage folders (01_research, 02_script, ...): numbering
//     encodes order.
//   - Factory vs product: _shared/ (stable references) vs output/ (per-run
//     artifacts).
//   - One check per step: each output ends at a check (person, script, or
//     small model); a fail stops the run.
//   - Load only what the step needs (< ~8000 tokens).
//
// The naming convention for files under ICM/ (icm-architect
// references/core.md):
//
//   - the entry file is AGENTS.md (a tool that reads another name gets a
//     one-line pointer, never a second copy);
//   - stage folders are NN_kebab-name (01_research);
//   - underscore folders are workspace-level (_shared, _templates, _tools,
//     _meta, _archive);
//   - records/nodes are kebab-case slugs (machine-facing) or Title Case
//     (person-browsed);
//   - typed content files may prefix their type (data-customer-list.md);
//   - templates are blank, named for what they produce, in _templates/.
//
// The enforcement mirrors blood/design.blood (proved with blood check +
// blood test): ICMEntryFile, ICMContractFile, ICMNamingValid,
// ICMContextFile, ICMEnforcementDirective.
package icmport

import (
	"strings"
)

// ICMEntryFile is the ICM entry file name (the agent's starting point).
const ICMEntryFile = "AGENTS.md"

// ICMContractFile is the ICM contract file name (one per working folder).
const ICMContractFile = "CONTEXT.md"

// ICMFolder is the ICM workspace folder name (case-insensitive alias "icm").
const ICMFolder = "ICM"

// ICMNamingValid reports whether a file name follows the ICM naming
// convention (see the package doc). It accepts the entry/contract files,
// NN_kebab-name stage folders, underscore workspace folders, and kebab-case
// or Title Case records (no spaces, no path separators).
func ICMNamingValid(name string) bool {
	name = strings.TrimSpace(name)
	if name == ICMEntryFile || name == ICMContractFile {
		return true
	}
	// Stage folders: NN_kebab-name (two-digit ordinal prefix).
	if len(name) >= 3 && isDigit(name[0]) && isDigit(name[1]) && name[2] == '_' {
		return true
	}
	// Underscore workspace folders.
	if strings.HasPrefix(name, "_") {
		return true
	}
	// Records/nodes: kebab-case slugs (machine-facing, no spaces) or Title
	// Case (person-browsed, spaces allowed, words capitalized). Neither may
	// contain path separators.
	if strings.Contains(name, "/") || strings.Contains(name, "\\") {
		return false
	}
	if !strings.Contains(name, " ") {
		return true // kebab-case slug
	}
	return isTitleCase(name) // Title Case record
}

// isTitleCase reports whether name is Title Case: each space-separated word
// starts with an uppercase letter (e.g. "My Record", "Agent Context").
func isTitleCase(name string) bool {
	for _, word := range strings.Fields(name) {
		if word == "" {
			return false
		}
		r := []rune(word)[0]
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

// ICMContextFile reports whether a path is an ICM context file (a file
// under ICM/). Used to decide whether the ICM enforcement applies.
func ICMContextFile(path string) bool {
	lower := strings.ToLower(path)
	return strings.Contains(lower, "icm/") || strings.HasPrefix(lower, "icm")
}

// ICMEnforcementDirective is the directive printed when an agent creates a
// context file under ICM/ without following the framework.
func ICMEnforcementDirective() string {
	return "ICM framework: context files under ICM/ must follow the ICM framework (icm-architect). " +
		"The entry file is AGENTS.md; each working folder carries a CONTEXT.md contract " +
		"(inputs / process / outputs / check); stage folders are NN_kebab-name; " +
		"factory (_shared/) is separate from product (output/); every step ends at a check. " +
		"Load only what the step needs. See ICM/README.md and the icm-architect skill."
}

// Guidance returns the human-readable rule the enforcement enforces — the
// agent-facing text printed by `marktrail icm guidance`.
func Guidance() string {
	return "ICM framework (v4.20, CHG-085): ICM is both a skill and a framework for agents " +
		"creating context. Agents working on a project create context files within the ICM/ " +
		"folder based on the ICM framework (icm-architect): AGENTS.md is the entry file, each " +
		"working folder carries a CONTEXT.md contract (inputs / process / outputs / check), " +
		"stage folders are NN_kebab-name, factory (_shared/) is separate from product (output/), " +
		"and every step ends at a check. Marktrail enforces the framework under agent mode and " +
		"the naming convention for files under ICM/. See ICM/README.md."
}

// CheckResult is one ICM enforcement finding for a file under ICM/.
type CheckResult struct {
	// File is the path (relative to the project root) of the finding.
	File string
	// Valid reports whether the file follows the ICM naming convention.
	Valid bool
	// Reason explains why the file is invalid ("" when valid).
	Reason string
}

// CheckICMFiles walks the ICM/ folder and reports files that violate the
// naming convention. It returns the findings (invalid files only) and the
// number of files checked.
func CheckICMFiles(root string) ([]CheckResult, int) {
	icmDir := findICMDir(root)
	if icmDir == "" {
		return nil, 0
	}
	return checkDir(icmDir, root), countFiles(icmDir)
}

func findICMDir(root string) string {
	for _, name := range []string{"ICM", "icm"} {
		if dirExists(joinPath(root, name)) {
			return joinPath(root, name)
		}
	}
	return ""
}

func checkDir(dir, root string) []CheckResult {
	var findings []CheckResult
	entries, err := readDir(dir)
	if err != nil {
		return findings
	}
	for _, e := range entries {
		name := e.name
		rel := relativeFrom(root, joinPath(dir, name))
		if e.isDir {
			// Stage folders and underscore folders are checked by their name.
			if !ICMNamingValid(name) && !isWorkspaceFolder(name) {
				findings = append(findings, CheckResult{
					File:   rel,
					Valid:  false,
					Reason: "folder name does not follow the ICM naming convention (NN_kebab-name stage folder or _workspace folder)",
				})
			}
			findings = append(findings, checkDir(joinPath(dir, name), root)...)
			continue
		}
		if !ICMNamingValid(name) {
			findings = append(findings, CheckResult{
				File:   rel,
				Valid:  false,
				Reason: "file name does not follow the ICM naming convention (kebab-case slug, Title Case record, AGENTS.md, or CONTEXT.md)",
			})
		}
	}
	return findings
}

func isWorkspaceFolder(name string) bool {
	return strings.HasPrefix(name, "_")
}

func joinPath(a, b string) string {
	if a == "" {
		return b
	}
	return a + "/" + b
}

func relativeFrom(root, path string) string {
	if root == "" {
		return path
	}
	if strings.HasPrefix(path, root+"/") {
		return path[len(root)+1:]
	}
	return path
}