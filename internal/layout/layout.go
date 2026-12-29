// Package layout is the Marktrail v4.6 recommended project layout check.
//
// Version-manager-friendly projects keep the top level for tooling (version
// managers like asdf/mise/nvm, CI configs, dotfiles) and put the actual
// project files under src/, inspiration material under seed/, and the
// agent-context workspace under ICM/ (the Interpretable Context Methodology:
// folder structure as agent architecture, after icm-architect). Marktrail
// checks that shape when a project is registered or linked and reports what
// is missing — optionally scaffolding the empty folders.
//
// The recommendation is advisory: nothing here ever deletes or moves files,
// and an existing project keeps working untouched when the folders are absent.
package layout

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// RecommendedFolders are the folders a well-shaped project keeps at its top
// level: src holds every project file, seed holds inspiration material, ICM
// holds the agent-context workspace (v4.6, after icm-architect), agent holds
// agent working notes, and blood holds Blood pseudocode (v4.19 — see
// https://github.com/anomalyco/blood). The case-insensitive "icm" alias is
// accepted for ICM so both spellings work.
var RecommendedFolders = []string{"src", "seed", "ICM", "agent", "blood"}

// MessageFolderName is the per-project agent-message mailbox folder (v4.14).
// Each project owns ONE message folder under its root: agents drop their
// messages into <project>/<MessageFolderName>/, and Marktrail records the
// location in config.json so the agent-message tool only manages the mailbox
// while an agent is looking at that project. Created on demand (init
// --scaffold, projects add --scaffold, or the first inbox read), never
// deleted, and never treated as authoritative — the mailbox is a signal
// source, not the ledger.
var MessageFolderName = "messages"

// HelperDirs are top-level directories that are fine to sit next to src/seed:
// version managers, package managers, CI and other project helpers. They are
// reported as "helpers" so the user can see the layout is intentional.
var HelperDirs = map[string]bool{
	// version managers / language toolchains
	".venv": true, "venv": true, "node_modules": true, ".tool-versions": true,
	".mise": true, ".nvmrc": true, ".python-version": true, ".ruby-version": true,
	".node-version": true, ".dart_tool": true, ".pub-cache": true,
	// package managers / build output
	"bin": true, "obj": true, "dist": true, "build": true, "out": true,
	"target": true, "vendor": true, ".gradle": true, ".m2": true,
	// editors / IDEs / agents
	".vscode": true, ".idea": true, ".serena": true, ".cursor": true,
	".config": true, ".opencode": true,
	// CI / CD
	".github": true, ".gitlab": true, ".circleci": true, ".woodpecker": true,
	// misc helpers
	"docs": true, "scripts": true, "tools": true, ".changes": true,
}

// FolderStatus is the recommended-layout report for one project root.
type FolderStatus struct {
	Root         string   `json:"root"`
	HasSrc       bool     `json:"hasSrc"`
	HasSeed      bool     `json:"hasSeed"`
	HasICM       bool     `json:"hasICM"`
	HasAgent     bool     `json:"hasAgent"`
	HasBlood     bool     `json:"hasBlood"`
	Missing      []string `json:"missing"`       // recommended folders not present
	Helpers      []string `json:"helpers"`       // version-manager / helper dirs found at top level
	OtherTopDirs []string `json:"otherTopDirs"`  // unexpected top-level dirs (informational)
	OK           bool     `json:"ok"`            // all recommended folders present
}

// Purpose describes what a recommended folder is for. Agents should use this to
// place files correctly when creating missing folders.
func Purpose(name string) string {
	switch name {
	case "src":
		return "src/ holds all the project files: source code, assets, content — everything the project is made of."
	case "seed":
		return "seed/ holds inspiration material: sketches, notes, references, mockups — anything that feeds ideas (not required to build/run)."
	case "ICM":
		return "ICM/ holds the agent-context workspace (Interpretable Context Methodology): AGENTS.md, CONTEXT.md, decisions and the prompt/context agents read first."
	case "agent":
		return "agent/ holds agent working notes, prompts and orchestration metadata for the project (what agents are doing and why)."
	case "blood":
		return "blood/ holds Blood pseudocode (https://github.com/anomalyco/blood): the executable specification agents write and prove with 'blood check' and 'blood test' as part of the run check, before the grammar engine (bloodgraph: codebase -> Blood; blood export: Blood -> target language) and the release build. It must contain a package manifest (package.blood or workspace.blood — run 'blood new' inside blood/ or write a minimal Package { name: \"...\" }); without one, check/test refuse with 'no_project' (exit 2). Run 'blood load .' once to bind the store. The grammar engine's bloodgraph output lands under bloodgraph/ at the project root (outside blood/, so the proof never sees the draft conversion)."
	default:
		return name + "/ is a project folder."
	}
}

// AdvisoryMessage returns the agent-facing advisory for a missing layout. It is
// advisory only (no hard gate) but tells agents to create the missing folders
// and explains the purpose of each.
func (s FolderStatus) AdvisoryMessage() string {
	if s.OK {
		return "Layout OK: src/ holds the project files, seed/ inspiration, ICM/ the agent-context workspace, agent/ agent notes, blood/ Blood pseudocode."
	}
	var missing []string
	for _, m := range s.Missing {
		missing = append(missing, m+"/")
	}
	lines := []string{
		fmt.Sprintf("ADVISORY (no hard gate): recommended project folders are missing: %s.", strings.Join(missing, ", ")),
		"Agents should create the missing folders (or run 'marktrail init --scaffold' / 'marktrail projects add <name> <root> --scaffold').",
		"Folder purposes:",
	}
	for _, m := range s.Missing {
		lines = append(lines, "- "+Purpose(m))
	}
	lines = append(lines, "The top level is for version managers and project helpers; project files belong in src/.")
	lines = append(lines, "When acting as an agent, write and test Blood pseudocode in blood/ ('blood check', 'blood test') so the design is proven true during the run check.")
	return strings.Join(lines, "\n")
}

// Suggestion returns the friendly recommendation line(s) for a status.
func (s FolderStatus) Suggestion() string {
	return s.AdvisoryMessage()
}

// hasRecommendedDir reports whether dir is present at root. ICM also accepts
// the lowercase "icm" spelling (v4.19).
func hasRecommendedDir(root, name string) bool {
	if _, err := os.Stat(filepath.Join(root, name)); err == nil {
		return true
	}
	if strings.EqualFold(name, "ICM") {
		if _, err := os.Stat(filepath.Join(root, "icm")); err == nil {
			return true
		}
	}
	return false
}

// Check inspects a project root and reports the recommended-layout status.
// It never fails on an unreadable directory — an unreadable root simply
// reports everything missing.
func Check(root string) FolderStatus {
	st := FolderStatus{Root: root}
	has := map[string]bool{}
	for _, f := range RecommendedFolders {
		has[f] = hasRecommendedDir(root, f)
	}
	st.HasSrc = has["src"]
	st.HasSeed = has["seed"]
	st.HasICM = has["ICM"]
	st.HasAgent = has["agent"]
	st.HasBlood = has["blood"]
	st.OK = true
	for _, f := range RecommendedFolders {
		if !has[f] {
			st.Missing = append(st.Missing, f)
			st.OK = false
		}
	}
	ents, err := os.ReadDir(root)
	if err != nil {
		return st
	}
	var helpers, other []string
	for _, ent := range ents {
		if !ent.IsDir() {
			continue
		}
		name := ent.Name()
		isRecommended := false
		for _, f := range RecommendedFolders {
			if strings.EqualFold(name, f) {
				isRecommended = true
				break
			}
		}
		if isRecommended {
			continue
		}
		if HelperDirs[name] {
			helpers = append(helpers, name)
		} else {
			other = append(other, name)
		}
	}
	sort.Strings(helpers)
	sort.Strings(other)
	st.Helpers = helpers
	st.OtherTopDirs = other
	return st
}

// EnsureMessageFolder creates the per-project message folder (<root>/messages)
// when it does not exist (v4.14). It returns the folder path, whether it was
// just created, and any error. Marktrail records the location in the ledger
// config so the agent-message tool only manages the mailbox while an agent is
// looking at that project. Existing folders are left untouched.
func EnsureMessageFolder(root string) (string, bool, error) {
	dir := filepath.Join(root, MessageFolderName)
	if _, err := os.Stat(dir); err == nil {
		return dir, false, nil // already exists
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return dir, false, err
	}
	return dir, true, nil
}

// MessageFolderPath reports the per-project message folder path for a root
// (does NOT create it). Used when the location is only being read, never
// written.
func MessageFolderPath(root string) string {
	return filepath.Join(root, MessageFolderName)
}

// Scaffold creates the missing recommended folders (src/, seed/, ICM/, agent/,
// blood/) plus a short README.md inside each explaining its purpose. Existing
// folders are left untouched; a file blocking a folder is reported, not
// removed. Returns the folders that were created.
func Scaffold(root string) ([]string, []string, error) {
	var created, blocked []string
	for _, name := range RecommendedFolders {
		if hasRecommendedDir(root, name) {
			continue // already exists
		}
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			if _, serr := os.Stat(dir); serr == nil {
				continue // race: appeared while we looked
			}
			blocked = append(blocked, name)
			continue
		}
		readme := filepath.Join(dir, "README.md")
		if _, err := os.Stat(readme); os.IsNotExist(err) {
			_ = os.WriteFile(readme, []byte(scaffoldReadme(name)), 0o644)
		}
		created = append(created, name)
	}
	return created, blocked, nil
}

func scaffoldReadme(name string) string {
	switch name {
	case "src":
		return "# src/\n\nAll the project files live here: source code, assets,\n" +
			"content — everything the project is made of. Marktrail diffs and\n" +
			"tracks changes under this folder first.\n"
	case "seed":
		return "# seed/\n\nInspiration material for this project: sketches, notes,\n" +
			"references, mockups, anything that feeds ideas. Nothing here is\n" +
			"required to build or run the project.\n"
	case "ICM":
		return "# ICM/ — Interpretable Context Methodology\n\n" +
			"Agent-context workspace for this project: the folder structure is\n" +
			"the architecture the agents work from (after icm-architect, MIT —\n" +
			"RinDig/icm-architect).\n\n" +
			"- `AGENTS.md` — the entry file: where an agent starts, what the\n" +
			"  project is, which stage to read next.\n" +
			"- `CONTEXT.md` — the project's context contract: scope, invariants\n" +
			"  and the check that proves the workspace is healthy.\n" +
			"- Numbered stage folders (e.g. `01_analysis/`) each carry their own\n" +
			"  `CONTEXT.md`: what goes in, what comes out, how it is checked.\n\n" +
			"An agent loads only the context it needs for the current stage —\n" +
			"less irrelevant context, better output. Build the actual workspace\n" +
			"with the icm-architect skill when you are ready; this folder is the\n" +
			"placeholder Marktrail scaffolds so the layout is well-shaped from\n" +
			"the start.\n"
	case "agent":
		return "# agent/\n\nAgent working notes, prompts and orchestration metadata.\n" +
			"When acting as an agent, record the task plan, decisions and context\n" +
			"you need here — separate from project files (src/) and inspiration\n" +
			"(seed/).\n"
	case "blood":
		return "# blood/ — Blood pseudocode\n\n" +
			"Blood (https://github.com/anomalyco/blood) is paired with Marktrail as\n" +
			"an external language component and used here as executable pseudocode:\n" +
			"write the design in .blood files and prove it true with:\n\n" +
			"  blood check\n" +
			"  blood test\n\n" +
			"Both run as part of Marktrail's run check (`marktrail verify`). Once\n" +
			"proven, the design goes through the grammar engine (`marktrail blood\n" +
			"grammar`: bloodgraph converts a codebase written in another language\n" +
			"entirely into Blood; export transcribes Blood files or apps into the\n" +
			"targeted language) and then the release build. Marktrail never vendors\n" +
			"Blood.\n\n" +
			"## Making blood/ a Blood package (required)\n\n" +
			"Blood refuses `check`/`test`/`build` outside a package tree (exit 2,\n" +
			"`no_project`). Either run `blood new` inside this folder, or write a\n" +
			"minimal `package.blood`:\n\n" +
			"    Package {\n" +
			"        name: \"marktrail-design\"\n" +
			"    }\n\n" +
			"Pin the compiler with `toolchain: \"X.Y.Z\"` (no leading `v`) once you\n" +
			"choose a version. On Windows, `blood toolchain install`/`default` do\n" +
			"not work yet — install each version yourself from a release zip.\n\n" +
			"## Workflow\n\n" +
			"- `blood load .` once, to bind the store (a warm store makes the next\n" +
			"  check fast). `check`/`test` auto-sync disk edits otherwise.\n" +
			"- Inner loop: edit, then `blood test`.\n" +
			"- Finish gate: `blood check` (and `blood lint` for style).\n" +
			"- `blood new` also scaffolds `AGENTS.md`, `.gitattributes` and\n" +
			"  `.gitignore` here — they are Blood's own agent guidance and VCS\n" +
			"  metadata; keep them.\n"
	}
	return "# " + name + "/\n"
}
