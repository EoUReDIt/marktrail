// Package cli mirrors cli/markline.ts with the v3 additions: repair and
// migrate. Output formats match the TS CLI so scripts keep working.
package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"marktrail/internal/appsettings"
	"marktrail/internal/bloodport"
	"marktrail/internal/grammarport"
	"marktrail/internal/bomport"
	"marktrail/internal/bridge"
	"marktrail/internal/ciport"
	"marktrail/internal/clistyle"
	"marktrail/internal/codeport"
	"marktrail/internal/editorport"
	"marktrail/internal/engine"
	"marktrail/internal/feedbackport"
	"marktrail/internal/filedns"
	"marktrail/internal/guide"
	"marktrail/internal/diaglog"
	"marktrail/internal/gitport"
	"marktrail/internal/guardport"
	"marktrail/internal/homeport"
	"marktrail/internal/icmport"
	"marktrail/internal/memoryport"
	"marktrail/internal/ideport"
	"marktrail/internal/layout"
	"marktrail/internal/nanolizeport"
	"marktrail/internal/paths"
	"marktrail/internal/plugin"
	"marktrail/internal/procutil"
	"marktrail/internal/projects"
	"marktrail/internal/shortcuts"
	"marktrail/internal/termport"
	"marktrail/internal/types"
)

// Version is the Marktrail v3 build stamp.
const Version = engine.MarktrailVersion

type parsedArgs struct {
	positional []string
	flags      map[string]string
	bools      map[string]bool
	// repeated holds every value seen for a flag that was passed more than
	// once (e.g. --check a --check b), in order. v3.1.
	repeated map[string][]string
}

func parseCLIArgs(argv []string) parsedArgs {
	pa := parsedArgs{flags: map[string]string{}, bools: map[string]bool{}, repeated: map[string][]string{}}
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		if strings.HasPrefix(arg, "--") {
			if eq := strings.Index(arg, "="); eq != -1 {
				pa.setFlag(arg[2:eq], arg[eq+1:])
			} else {
				key := arg[2:]
				if i+1 < len(argv) && !strings.HasPrefix(argv[i+1], "--") {
					pa.setFlag(key, argv[i+1])
					i++
				} else {
					pa.bools[key] = true
					pa.flags[key] = "true"
				}
			}
		} else {
			pa.positional = append(pa.positional, arg)
		}
	}
	return pa
}

// setFlag records a flag value, keeping every occurrence for repeatable flags.
func (pa *parsedArgs) setFlag(key, value string) {
	pa.flags[key] = value
	pa.repeated[key] = append(pa.repeated[key], value)
}

func (pa parsedArgs) str(key string) string { return pa.flags[key] }

func (pa parsedArgs) has(key string) bool { return pa.bools[key] }

// all returns every value seen for a flag (single occurrence included).
func (pa parsedArgs) all(key string) []string {
	if v, ok := pa.repeated[key]; ok {
		return v
	}
	if v, ok := pa.flags[key]; ok {
		return []string{v}
	}
	return nil
}

// resolveRoot determines the workspace root for a command. Priority:
//
//  1. --root <dir>            (explicit, wins over everything)
//  2. --project <name>        (v3.2: registry lookup by short name; "all" is
//                              NOT a root target — it is the v4.9 cgc-scope
//                              flag, so it falls through to the cwd)
//  3. MARKLINE_ROOT env var
//  4. the current working directory
//
// v4.16: there is deliberately NO registry-default fallback. Marktrail is
// multi-project via a core configuration folder; a default project must never
// silently redirect a command (that was the root cause of ledgers landing in
// the wrong book). The default is now only a display preference (the '*'
// marker) and the web UI's initial view — it never resolves a root here. A
// write command with no clear target is rejected by the caller (see
// requireLedgerTarget), which lists the active projects instead.
//
// The `projects` command itself does not need a root, so a missing/unknown
// project only errors for the commands that do.
func resolveRoot(pa parsedArgs) (string, error) {
	// v4.2: adopt the user-wide registry into the core folder on first run
	// (no-op once adopted). Best effort — a failure here must not block
	// commands; the user-wide registry still works as a fallback.
	projects.AdoptCoreRegistry() //nolint:errcheck
	if r := pa.str("root"); r != "" {
		return paths.WorkspaceRoot(r)
	}
	if p := pa.str("project"); p != "" && !strings.EqualFold(p, "all") {
		return projects.Resolve(p)
	}
	if env := os.Getenv("MARKLINE_ROOT"); env != "" {
		return paths.WorkspaceRoot(env)
	}
	// v4.16: no default-project fallback — nothing was named. Return an error
	// that lists active projects and how to target one, rather than silently
	// using the current directory.
	return "", fmt.Errorf("no project selected: is not a Marktrail project (no .changes/ ledger) and no project was selected.\n\n"+
		"Marktrail is multi-project — it has no default project, so nothing was written. Pick a target:\n"+
		"  --project <name>   work in a registered project (see the list below)\n"+
		"  --root <dir>       work in a specific directory\n"+
		"  marktrail init     create a new ledger in the current directory\n\n%s",
		activeProjectsReport())
}

// explicitTarget reports whether the command named its target explicitly
// (--root, a real --project name, or MARKLINE_ROOT). "all" is the v4.9 cgc-scope
// flag, not a root target, so it does NOT count as explicit. When true, the
// resolved root is exactly what the user asked for and no ledger-existence
// guard is needed.
func explicitTarget(pa parsedArgs) bool {
	if pa.str("root") != "" {
		return true
	}
	if p := pa.str("project"); p != "" && !strings.EqualFold(p, "all") {
		return true
	}
	return os.Getenv("MARKLINE_ROOT") != ""
}

// registryNameToRoot builds the lowercased project-name -> root map the
// engine's misplaced-CHG detection needs. The engine cannot import the
// projects registry (projects imports engine), so the CLI reads the registry
// and hands it over as a plain map. Best effort: an unreadable registry just
// yields an empty map (no detection, no false moves).
func registryNameToRoot() map[string]string {
	out := map[string]string{}
	reg, err := projects.Load()
	if err != nil {
		return out
	}
	for _, e := range reg.Projects {
		if e.Name == "" || e.Root == "" {
			continue
		}
		out[strings.ToLower(strings.TrimSpace(e.Name))] = e.Root
	}
	return out
}

// isWriteCommand reports whether the command mutates a ledger. The v4.16
// wrong-ledger guard rejects these when no target is explicit and the resolved
// root has no ledger — read-only commands (list, show, recent, map, status,
// doctor-without-fix, ...) keep working against the cwd without noise.
func isWriteCommand(cmd string) bool {
	switch cmd {
	case "init", "start", "sync", "verify", "submit", "land", "review", "reopen", "drop", "recover",
		"trust", "repair", "migrate", "gitignore", "ide", "feedback", "ci",
		"bom", "comment", "chg":
		return true
	}
	return false
}

// requireLedgerTarget is the v4.16 wrong-ledger guard. Marktrail is
// multi-project via a core configuration folder and has NO default project, so
// a write command must never silently pick a ledger. When the target was not
// explicit (--root/--project/MARKLINE_ROOT) AND the resolved root holds no
// ledger, the command is refused with the active projects listed and how to
// target one — rather than writing into an arbitrary project (the trap that
// put entries in the wrong book). `init` is exempt: creating a ledger in the
// cwd is a valid, intentional act.
func requireLedgerTarget(cmd string, pa parsedArgs, root string) error {
	if cmd == "init" {
		return nil // creating a ledger where you stand is the point of init
	}
	if explicitTarget(pa) {
		return nil // the user named the target; respect it even if empty
	}
	if engine.EnsureInitialized(root) {
		return nil // cwd has a ledger — the convenient, safe default
	}
	return fmt.Errorf("'%s' has no ledger to write to: %s is not a Marktrail project (no .changes/ ledger) and no project was selected.\n\n"+
		"Marktrail is multi-project — it has no default project, so nothing was written. Pick a target:\n"+
		"  --project <name>   work in a registered project (see the list below)\n"+
		"  --root <dir>       work in a specific directory\n"+
		"  marktrail init     create a new ledger in the current directory\n\n%s",
		cmd, root, activeProjectsReport())
}

// activeProjectsReport lists the registered projects with their ledger state —
// shown by `start` and by the wrong-ledger guard. The '*' marker and "display
// default" language have been removed: Marktrail has no default project, so
// nothing silently selects a target.
func activeProjectsReport() string {
	entries, err := projects.List()
	if err != nil || len(entries) == 0 {
		return "No projects are registered yet. Add one with: marktrail projects add <name> <root>"
	}
	var b strings.Builder
	b.WriteString("Active projects:\n")
	for _, e := range entries {
		state := "no ledger (marktrail init --project " + e.Name + ")"
		if engine.EnsureInitialized(e.Root) {
			state = "ledger ready"
		}
		b.WriteString(fmt.Sprintf("  %-18s %s — %s\n", e.Name, e.Root, state))
	}
	return b.String()
}

// parseActor resolves --actor. v4.19: a missing or unknown actor never
// defaults to human — that would let an autonomous agent claim the human
// identity and bypass human-only gates like drop and recover. It defaults to
// "agent" and reports whether an explicit valid actor was given, so Run can
// print a soft reminder to use --actor with "agent" and the app name.
func parseActor(raw string) (string, bool) {
	if types.ValidActor(raw) {
		return raw, true
	}
	return types.ActorAgent, false
}

// warnAgentActor is the soft --actor warning: agents should always declare
// themselves with --actor agent:<app> (e.g. agent:claude, agent:codex,
// agent:opencode). There is no hard gate at the actor front end — the hard
// gates live at human-only actions such as drop and recover.
func warnAgentActor(raw string, asJSON bool) {
	if asJSON {
		return
	}
	if raw == "" {
		fmt.Fprintln(os.Stderr,
			"warning: --actor was not given; defaulting to 'agent' (never 'human').")
	} else {
		fmt.Fprintf(os.Stderr,
			"warning: unrecognized --actor %q; defaulting to 'agent' (never 'human').\n", raw)
	}
	fmt.Fprintln(os.Stderr,
		"All agents should use --actor with 'agent' and their app name,")
	fmt.Fprintln(os.Stderr,
		"for example --actor agent:claude, --actor agent:codex, or --actor agent:opencode.")
}

// warnHumanActor issues the v4.16 actor-identity warning. `--actor human`
// is the human developer's identity; an AI agent running the command must
// NOT claim it without the user's explicit permission. It warns but never
// blocks — the command proceeds (the human gate / humanOnlyLand stays the
// authority). Without explicit permission the agent should use `agent` with
// its own name (`--actor agent`, or its name: claude, codex, ...).
// Skipped in --json mode so machine-readable output stays clean.
func warnHumanActor(cmd string, asJSON bool) {
	if asJSON {
		return
	}
	fmt.Fprintln(os.Stderr,
		"warning: --actor human is the human developer's identity. An AI agent must not use it")
	fmt.Fprintln(os.Stderr,
		"         without the user's explicit permission. Without that permission, use --actor agent")
	fmt.Fprintln(os.Stderr,
		"         with your own name (or claude / codex). The command continues; the hard gate")
	fmt.Fprintln(os.Stderr,
		"         (For Review -> Approved, humanOnlyLand) is the only landing authority.")
}

// foldAdvisory is the numbered advisory printed before a permanent fold
// (CHG-077 requirement 1: "when picked provide a warning that scaffolding is
// permanent"). It lists exactly what the fold will do, in order.
func foldAdvisory(oldName, oldRoot, newName, newRoot string) string {
	var b strings.Builder
	b.WriteString("WARNING: folding a project is PERMANENT.\n")
	b.WriteString("Even 'recover' cannot bring a folded project back.\n\n")
	b.WriteString("Folding " + oldName + " into " + newName + " will:\n")
	b.WriteString("  1. Create a FINAL CHG on the old project (" + oldName + ") recording the fold.\n")
	b.WriteString("  2. Create a new CHG on the remaining project (" + newName + ") recording the absorb.\n")
	b.WriteString("  3. Mark " + oldName + " permanently archived (recover refuses it).\n")
	b.WriteString("  4. Copy " + oldName + "'s files into " + newRoot + string(filepath.Separator) + "folded" + string(filepath.Separator) + oldName + ".\n")
	b.WriteString("  5. Delete the leftover files from " + oldRoot + ".\n")
	b.WriteString("\nOld root: " + oldRoot + "\n")
	b.WriteString("New root: " + newRoot + "\n")
	return b.String()
}

// archiveAdvisory is the numbered advisory printed before archiving a project
// (CHG-077: archive is recoverable, unlike fold).
func archiveAdvisory(name, root string) string {
	var b strings.Builder
	b.WriteString("Archiving " + name + " will:\n")
	b.WriteString("  1. Quiet the project (hidden from the default list/overseer).\n")
	b.WriteString("  2. Keep its ledger and files intact — it stays recoverable.\n")
	b.WriteString("  3. Record an 'archived' event on its ledger.\n")
	b.WriteString("\nThis is RECOVERABLE: 'marktrail projects unarchive " + name + "' restores it.\n")
	b.WriteString("(Unlike a fold, which is permanent.)\n")
	b.WriteString("\nRoot: " + root + "\n")
	return b.String()
}

// splitCSV is the shared comma-list helper; v4.8 moved the body to
// procutil.SplitCSV so the CLI and the server cannot drift.
func splitCSV(raw string) []string {
	return procutil.SplitCSV(raw)
}

// allProjectRefs resolves every registered project for the v4.9
// "start --project all" cgc trigger. The engine must not import the projects
// package (import cycle), so the CLI passes the registry in.
func allProjectRefs() []engine.ProjectRef {
	entries, err := projects.List()
	if err != nil {
		return nil
	}
	refs := make([]engine.ProjectRef, 0, len(entries))
	for _, e := range entries {
		refs = append(refs, engine.ProjectRef{Name: e.Name, Root: e.Root})
	}
	return refs
}

func printJSON(v interface{}) {
	b, _ := json.MarshalIndent(v, "", "  ")
	fmt.Println(string(b))
}

// yesNo renders a boolean as ✓/✗ for compact status lines.
func yesNo(b bool) string {
	if b {
		return "✓"
	}
	return "✗"
}

// installedState renders "installed <version>" or "not installed" for the
// compact status lines shared by deps and blood.
func installedState(installed bool, version string) string {
	if !installed {
		return "not installed"
	}
	return "installed" + procutil.VersionSuffix(version)
}

// usageFor returns the canonical usage line of a command, for the
// failure-hint feature (v3.1): every error is followed by the correct
// usage of the feature that failed, even when the failure was not a usage
// error. Returns "" for commands with no arguments (version, help, map,
// active-id) and for unknown commands (handled separately).
func usageFor(cmd string) string {
	switch cmd {
	case "init":
		return `marktrail init [--dry-run] [--git] [--name "Project Name"] [--json]`
	case "start":
		return `marktrail start --title "Summary" [--actor human|claude|codex|agent|agent:<app>] [--intent "..."] [--refs "[[Note]]"] [--tags "a,b"] [--worktree] [--project <name|all>] [--json]   (v4.9: --project scopes the cgc code-context trigger to one project or all)`
	case "sync":
		return `marktrail sync <CHG-ID> [--actor ...] [--json]`
	case "sync-active":
		return `marktrail sync-active [--quiet] [--json]`
	case "verify":
		return `marktrail verify <CHG-ID> [--check <id>] [--actor ...] [--json]   (--check repeats or takes a comma list)`
	case "submit":
		return `marktrail submit <CHG-ID> [--actor ...] [--json]`
	case "land":
		return `marktrail land <CHG-ID> [--actor human] [--json]   (hard gate: sits between For Review and Approved; human only)`
	case "reopen":
		return `marktrail reopen <CHG-ID> [--json]`
	case "drop":
		return `marktrail drop <CHG-ID> [--yes] [--actor human] [--json]   (hard gated human only + soft confirmation: warns what discard does; --yes confirms)`
	case "recover":
		return `marktrail recover <CHG-ID> [--actor human] [--json]   (human only, hard gated: restores a discarded CHG)`
	case "list":
		return `marktrail list [--status pending|review|approved|active|verified|submitted|landed|discarded] [--actor human|claude|codex|agent|agent:<app>] [--json]`
	case "recent":
		return `marktrail recent [N] [--actor human|claude|codex|agent|agent:<app>] [--json]`
	case "show":
		return `marktrail show <CHG-ID> [--json]`
	case "trust":
		return `marktrail trust <check-id> [--revoke] [--json]   (human actor only)`
	case "repair":
		return `marktrail repair [--fix] [--json]`
	case "chg":
		return `marktrail chg move <CHG-ID> --to <project-or-root> [--json]   (v4.15: relocate one CHG to the ledger that owns its work)`
	case "migrate":
		return `marktrail migrate [--dry-run] [--json]`
	case "hooks":
		return `marktrail hooks install | uninstall | test <CHG-ID> [--json]`
	case "ide":
		return `marktrail ide status | enable | disable [--json]   # disabled by default; the integration is planned, not yet designed`
	case "projects":
		return `marktrail projects add <name> <root> | list | remove <name> | sync | fold <old> --into <new> | archive <name> | unarchive <name> [--json]   (v4.19: fold/archive/unarchive are human-gated; fold is permanent)`
	case "plugins":
		return `marktrail plugins list [--json]`
	case "ignore":
		return `marktrail ignore [status | test <path>... | add <pattern>...] [--json]   (v4.4: .gitignore management)`
	case "serve":
		return `marktrail serve [--port <n>] [--login on|off [--password <pw>]] [--set-password [--password <pw>]] [--clear-password] [--status] [--stop]   (v4 tray + web UI)`
	case "shortcut":
		return `marktrail shortcut [--unregister] [--json]   (v4.7: create the Desktop / Start Menu shortcuts, cmd.exe /c wrapped)`
	case "home":
		return `marktrail home [--json]   (v4.7: terminal home page — the ledger without the web UI)`
	case "edit":
		return `marktrail edit [file] [--editor fresh|editor|vscode|notepad] [--headless] [--json]   (v4.7: open the project in the best available editor)`
	case "code":
		return `marktrail code <index|find|find-content|callers|calls|chain|stats|dead|doctor|context> [query|symbol] [--json]   (v4.7: code graph reader, wraps CodeGraphContext; v4.9: context shows the codebase overview)`
	case "bom":
		return `marktrail bom [--format json|spdx|cyclonedx|syft-table] [--output <file>] [--report] [--json]   (v4.7: Bill of Materials via Syft; v4.8.1: --report writes the dependency tracking report docs/BOM.md)`
	case "deps":
		return `marktrail deps [--install <name>] [--yes] [--json]   (v4.7: check external libraries; --install prepares the permission-gated install)`
	case "nanolize":
		return `marktrail nanolize [doctor|skill|<args...>] [--json]   (v4.7: nano-coding rules + repo simplifier, wraps NVlabs/nanolize)`
	case "dns":
		return `marktrail dns list | add <name> <path> [--kind file|dir|project|tool] [--note "..."] | remove <name> | resolve <name-or-@ref> | sync | guide [--json]   (v4.19: internal file DNS — short names resolve to real paths, like DNS)`
	case "blood":
		return `marktrail blood [status|prove|pipeline|guidance|grammar <bloodgraph|export|languages>] [--json]   (v4.19: Blood pseudocode proof in blood/; external component; grammar engine: bloodgraph + blood export)`
	case "guard":
		return `marktrail guard [status|guidance|scan|check] [--directed|--asked-by-human] [--json]   (v4.20: agent redirect engine — prompt-injection security gate)`
	case "icm":
		return `marktrail icm [status|guidance|naming <name>] [--json]   (v4.20: ICM framework enforcement under agent mode + ICM file naming convention)`
	case "memory":
		return `marktrail memory [status|guidance|resolve] [--json]   (v4.20: memory provider registry — aletheia main, obsidian fallback, notion cloud, icm session)`
	case "bridge":
		return `marktrail bridge <status|mcp-config> [--json]   (v4.7: engine assessment + MCP config behind the CLI)`
	case "terminal":
		return `marktrail terminal [--headless] [--json]   (v4.7: open a terminal at the project root)`
	case "feedback":
		return `marktrail feedback [pull|status|answer <yes|no>|open <text>] [--json]   (v4.13: open a bug report / feedback as a CHG — pull the agent-message inbox, check install status, answer the install prompt, or open a report directly)`
	}
	return ""
}

func printError(asJSON bool, cmd string, err error) {
	msg := err.Error()
	if hint := usageFor(cmd); hint != "" {
		msg += "\nUsage: " + hint
	}
	if asJSON {
		printJSON(map[string]string{"error": msg})
	} else {
		// cli-kit pattern (help.tpl): errors render with an ✖ prefix in the
		// error color, on stderr, exit 1. The ✖ degrades to 'x' on consoles
		// that cannot render it (cli-kit does the same on win32).
		fmt.Fprintln(os.Stderr, clistyle.Error("✖ ")+msg)
	}
}

// commandNames is the full list of Marktrail commands, in help order. It is
// the candidate set for "did you mean?" suggestions (cli-kit help.js uses
// fastest-levenshtein over the command list; Marktrail hand-rolls the same
// idea — see suggestCommands).
var commandNames = []string{
	"init", "start", "sync", "sync-active", "active-id", "verify", "submit",
	"land", "review", "reopen", "drop", "recover", "list", "recent", "show",
	"trust", "repair", "chg", "migrate", "hooks", "ide", "projects", "plugins",
	"ignore", "serve", "shortcut", "home", "edit", "code", "bom", "deps",
	"nanolize", "blood", "bridge", "terminal", "feedback", "ci", "map",
	"guide", "version", "help", "dns", "guard", "icm", "memory",
}

// levenshtein returns the edit distance between a and b (cli-kit's
// fastest-levenshtein.distance, hand-rolled — no dependency).
func levenshtein(a, b string) int {
	la, lb := len(a), len(b)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}
	prev := make([]int, lb+1)
	curr := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			m := prev[j] + 1
			if curr[j-1]+1 < m {
				m = curr[j-1] + 1
			}
			if prev[j-1]+cost < m {
				m = prev[j-1] + cost
			}
			curr[j] = m
		}
		prev, curr = curr, prev
	}
	return prev[lb]
}

// suggestCommands returns up to 3 command names within edit distance 2 of
// unknown, sorted by distance then name (cli-kit help.js: filter dist <= 2,
// sort by distance then localeCompare). Used for "did you mean?" on unknown
// commands.
func suggestCommands(unknown string) []string {
	unknown = strings.ToLower(unknown)
	type cand struct {
		name string
		dist int
	}
	var out []cand
	for _, name := range commandNames {
		d := levenshtein(unknown, name)
		if d <= 2 {
			out = append(out, cand{name, d})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].dist != out[j].dist {
			return out[i].dist < out[j].dist
		}
		return out[i].name < out[j].name
	})
	if len(out) > 3 {
		out = out[:3]
	}
	names := make([]string, len(out))
	for i, c := range out {
		names[i] = c.name
	}
	return names
}

func printHelp() {
	// cli-kit pattern (templates/help.tpl): a styled, sectioned help screen —
	// bold headings, column-aligned command list (name + description), and a
	// version pulled from the build stamp instead of a hardcoded string.
	// Color is gated by clistyle (NO_COLOR / MARKTRAIL_NO_COLOR / TERM=dumb);
	// with color off the layout is identical, just unstyled.
	var b strings.Builder
	fmt.Fprintf(&b, "%s — Markdown change ledger (Markline-compatible, Go port)\n",
		clistyle.Heading("Marktrail v"+Version))
	b.WriteString("A beginner-friendly change ledger: every command mirrors a git operation,\n" +
		"so using Marktrail is practice for git. Run \"marktrail guide\" for the full\n" +
		"git-mirror walkthrough, or \"marktrail guide agent\" (or --agent) for the\n" +
		"agent onboarding context.\n\n")

	b.WriteString(clistyle.Heading("Usage:") + "\n")
	for _, line := range helpUsageLines {
		b.WriteString("  " + line + "\n")
	}
	b.WriteString("\n")

	b.WriteString(clistyle.Heading("Global:") + "\n")
	b.WriteString("  --root <dir>, --project <name> (or MARKLINE_ROOT), --json.\n")
	b.WriteString("  Agent: --agent prints the agent onboarding context (what Marktrail is and\n" +
		"  how to use it) — with or without a command.\n\n")

	b.WriteString(clistyle.Heading("Actor identity:") + "\n")
	b.WriteString("  --actor: agents should pass 'agent' plus their app name, e.g.\n" +
		"  --actor agent:opencode; omitting it defaults to 'agent', never 'human'.\n\n")

	b.WriteString(clistyle.Heading("Release notes:") + "\n")
	b.WriteString(helpReleaseNotes)
	fmt.Fprint(os.Stdout, b.String())
}

// helpUsageLines is the command list shown under "Usage:" — one line per
// command, kept in the historical order. The column alignment (cli-kit
// help.tpl padEnd) is applied at render time in printHelp.
var helpUsageLines = []string{
	`marktrail init [--dry-run] [--git] [--json] [--name "Project Name"]`,
	`marktrail start --title "Summary" [--actor human|claude|codex|agent|agent:<app>] [--intent "..."] [--refs "[[Note]]"] [--tags "a,b"] [--worktree] [--project <name|all>] [--review] [--json]   (v4.9: --project scopes the cgc code-context trigger)`,
	`marktrail sync <CHG-ID> [--actor ...] [--json]`,
	`marktrail sync-active [--quiet] [--json]`,
	`marktrail active-id`,
	`marktrail verify <CHG-ID> [--check <id>] [--actor ...] [--json]   (--check repeats or takes a comma list)`,
	`marktrail submit <CHG-ID> [--actor ...] [--json]`,
	`marktrail land <CHG-ID> [--actor human] [--json]                  (hard gate: For Review -> Approved; human only)`,
	`marktrail review <CHG-ID> [--actor human] [--json]                (v4.8: run checks then land — the one-word human review)`,
	`marktrail reopen <CHG-ID> [--json]`,
	`marktrail drop <CHG-ID> [--yes] [--actor human] [--json]                (hard gated human only + soft confirmation: discards the decision)`,
	`marktrail recover <CHG-ID> [--actor human] [--json]                     (human only, hard gated: restores a discarded CHG)`,
	`marktrail list [--status pending|review|approved|active|verified|submitted|landed|discarded] [--actor human|claude|codex|agent|agent:<app>] [--json]`,
	`marktrail recent [N] [--actor human|claude|codex|agent|agent:<app>] [--json]  # newest ledger events (per-actor)`,
	`marktrail show <CHG-ID> [--json]`,
	`marktrail trust <check-id> [--revoke] [--json]`,
	`marktrail repair [--fix] [--json]          # detect + optionally fix broken linkages (v4.15: also moves misplaced CHGs to the right ledger)`,
	`marktrail chg move <CHG-ID> --to <project-or-root> [--json]   # v4.15: relocate one CHG to the ledger that owns its work`,
	`marktrail migrate [--dry-run] [--json]     # move legacy .markline/ entries into .changes/`,
	`marktrail hooks install | uninstall | test <CHG-ID> [--json]`,
	`marktrail ide status | enable | disable [--json]   # IDE integration (disabled by default, not yet designed)`,
	`marktrail guide [agent] [--json]           # git-mirror learning guide / agent onboarding context`,
	`marktrail projects add <name> <root> | list | remove <name> | sync [--json]`,
	`marktrail plugins list [--json]            # compiled-in + script plugins for this ledger`,
	`marktrail ignore [status | test <path>... | add <pattern>...] [--json]   # v4.4: .gitignore management`,
	`marktrail serve [--port <n>] [--login on|off [--password <pw>]] [--set-password [--password <pw>]] [--clear-password] [--status] [--stop]`,
	`marktrail shortcut [--unregister] [--json] # v4.7: create the Desktop / Start Menu shortcuts (cmd.exe /c wrapped)`,
	`marktrail home [--json]                    # v4.7: terminal home page — operate Marktrail from the terminal`,
	`marktrail edit [file] [--json]              # v4.7: open the project in the best available editor (fresh, $EDITOR, VS Code, notepad)`,
	`marktrail code <index|find|callers|chain|stats|dead|doctor|context> [--json]  # v4.7: code graph reader (wraps CodeGraphContext; MCP stays hidden); v4.9: context shows the codebase overview`,
	`marktrail bom [--format json|spdx|cyclonedx|syft-table] [--output <file>] [--report] [--json]  # v4.7: Bill of Materials (Syft SBOM); v4.8.1: --report writes the tracking report (docs/BOM.md)`,
	`marktrail deps [--install <name>] [--yes] [--json]  # v4.7: check external libraries (cgc, nanolize, syft, fresh) and integrate with permission`,
	`marktrail ci run [--change <ID>] [--orchestrator <name[:detail>]] [--json]  # v4.10: mini CI/CD pipeline (build→test→vet→quality→verify), orchestrator-agnostic, stops on first failure`,
	`marktrail ci connect [--change <ID>] [--orchestrator <name[:detail>]] [--prompt <text>] [--json]  # v4.14: orchestrator connection flow (cgc quality → project inbox → compare messages/cgc/prompt → conflict decision)`,
	`marktrail nanolize [doctor] [--json]        # v4.7: nano-coding rules + repo simplifier (NVlabs/nanolize)`,
	`marktrail dns list | add <name> <path> [--kind ...] [--note "..."] | remove <name> | resolve <name-or-@ref> | sync | guide [--json]  # v4.19: internal file DNS — short names resolve to real paths, like DNS`,
	`marktrail guard [status|guidance|scan|check] [--directed|--asked-by-human] [--json]  # v4.20: agent redirect engine — prompt-injection security gate`,
	`marktrail icm [status|guidance|naming <name>] [--json]  # v4.20: ICM framework enforcement under agent mode + ICM file naming convention`,
	`marktrail memory [status|guidance|resolve] [--json]  # v4.20: memory provider registry — aletheia main, obsidian fallback, notion cloud, icm session`,
	`marktrail feedback [pull|status|answer <yes|no>|open <text>] [--json]  # v4.13: open a bug report / feedback as a CHG (agent-message inbox pull, install status, ask-once prompt, or open directly)`,
	`marktrail bridge status | mcp-config [--json]  # v4.7: MCP exposure lives behind the CLI (the engine stays the engine)`,
	`marktrail map [--json]`,
	`marktrail version`,
	`marktrail help`,
}

// helpReleaseNotes is the historical release-notes block (kept verbatim from
// the pre-v4.19 help screen so no information is lost).
const helpReleaseNotes = `v4.20:
  - gate revision (CHG-081): the hard gate sits between For Review
    (submitted) and Approved (landed) — the only edge no agent may cross.
    The agent CLI gained soft gates from In Progress until approved: every
    step (start/sync/verify/submit) prints a directive to check your work on
    that section before moving forward. Specified in blood/design.blood,
    owned by internal/engine (SoftGateDirective/HardGatePassed).
  - agent redirect engine (CHG-083): "marktrail guard" — the prompt-injection
    security gate. Agents bypass the directed route (marktrail.exe) by
    editing Marktrail's own source code directly, justified by
    prompt-injection-style writing IN THE SOURCE CODE. The gate enforces two
    legitimate possibilities (directed to the correct access method, or
    asked by the human to work on the source) and otherwise redirects to the
    user. "guard scan" finds the injection patterns; "guard check" is the
    gate itself. Specified in blood/design.blood, owned by internal/guardport.
  - ICM framework enforcement (CHG-085): "marktrail icm" — ICM is both a
    skill and a framework for agents creating context. Agents create context
    files within the ICM/ folder based on the ICM framework (icm-architect);
    Marktrail enforces the framework under agent mode and the naming
    convention for files under ICM/. "icm status" checks the ICM/ folder
    against the convention; "icm naming <name>" checks one file name.
    Specified in blood/design.blood, owned by internal/icmport.
  - memory provider registry (CHG-086): "marktrail memory" — users register
    one or more memory providers; agents resolve memory by walking them in
    precedence order. For this environment: aletheia (main) -> obsidian
    (fallback) -> notion (cloud) -> icm (session, replaces agentmemory).
    Specified in blood/design.blood, owned by internal/memoryport.

v4.7.1:
  - friction report resolved: the go test check now reports a timeout as
    "[TIMEOUT]" (inconclusive) instead of a bare FAIL, so a slow-but-passing
    suite is not recorded as broken.
  - shared child-process helpers (internal/procutil): firstLine,
    versionSuffix, quoting and the MARKTRAIL_HOME-stripping child env are now
    one package instead of four copies.
  - tray hardening: the port is probed before binding (a collision names the
    owning process), and a single-instance lock keeps two trays from
    coexisting; MARKTRAIL_HOME no longer leaks into spawned terminals or
    shortcut scripts.
  - engine guardrail tests (internal/engine): land/trust refusals, the
    lifecycle, the audit trail, and the friendly-status filter (ListEntries
    now normalizes its filter — a latent bug the tests exposed).

v4.7:
  - shortcuts: every Marktrail shortcut is now wrapped as
    cmd.exe /c <command> through WScript.Shell (Run "...", 0, True), so the
    start path is explicit and works no matter where the .lnk lives. The
    tray registers them on first run; "marktrail shortcut" redoes them.
  - headless terminal launches: the web UI and the engine can open a
    terminal on a project without a console window flashing (CREATE_NO_WINDOW).
  - code reader: "marktrail code" wraps CodeGraphContext (cgc) — index,
    find, callers, chain, stats, dead-code candidates. MCP stays hidden
    behind the CLI; the engine remains the engine (see "bridge").
  - Bill of Materials: "marktrail bom" produces an SBOM with Syft;
    "marktrail deps" checks which external libraries are installed and
    integrates them with an explicit permission step.
  - terminal home: "marktrail home" is a native Go terminal home page —
    the ledger, projects and recent activity without the web UI.
  - editor: "marktrail edit" opens the project in fresh (terminal IDE) when
    installed, else $EDITOR, else VS Code, else notepad — one command for
    humans and agents alike.
  - nanolize: "marktrail nanolize doctor" checks the nano-coding prerequisites
    (NVlabs/nanolize) for simplifying a repo.
  - Blood pseudocode (v4.19): for agent actors, write and test the design in
    blood/ using Blood (https://github.com/anomalyco/blood), an external
    component paired with Marktrail. 'blood check' and 'blood test' are part
    of the run check (verify); the language grammar converter and release
    build are pending stages.
  - comments: every package now carries a header comment and per-block
    comments on exported functions and non-obvious blocks.

v4.6:
  - MCP removal: the serena MCP registration ("ide setup <client>") is gone;
    agents read the ledger through the CLI and .changes/ — no MCP server.
    The IDE integration survives as a disabled, not-yet-designed feature
    ("ide status | enable | disable", human-only, planned for a future
    version).
  - "--agent" global switch: prints the onboarding context an agent needs
    (what Marktrail is, the working loop, the guardrails), with or without a
    command ("marktrail --agent", "marktrail list --agent").
  - list --status now takes friendly words: pending (active + verified),
    review (submitted), approved (landed) — the raw statuses still work too.
  - "list --actor" and "recent [N] [--actor]": see the newest ledger events
    and who did them (human vs claude/codex/agent).
  - ICM/ joins the recommended layout next to src/ and seed/: the
    agent-context workspace (Interpretable Context Methodology, after
    icm-architect). "init --scaffold" and "projects add --scaffold" create it
    with a README.

v4.5:
  - recommended project layout: src/ holds all the project files, seed/ any
    inspiration material; the top level is for version managers (asdf, mise,
    nvm, ...) and project helpers. "projects add" and "init" check the shape
    and print the recommendation; --scaffold creates the missing folders
    (with a README in each). "projects sync" reports the layout per project.
  - friendly wording in the web UI and help: landed = Approved, submitted =
    For Review, verified = Checked, active = In Progress. The on-disk status
    values stay Markline-compatible; the CLI commands (land/submit/verify)
    are unchanged.

v4.4:
  - .gitignore awareness: the workspace scanner (repo listing, codebase map)
    and the non-git sync/diff fallback honor the workspace's .gitignore
    rules — root .gitignore, per-directory .gitignore files and
    .git/info/exclude — instead of only the hardcoded directory list.
  - "marktrail ignore status | test <path>... | add <pattern>...": see what
    is ignored and by which rule, and append patterns to .gitignore.

v4.3:
  - web UI: 3-pane redesign — projects in a left sidebar (counts + default
    badge + register form), the changes table with a File Path column and
    status filter chips, and a right detail panel for the selected change.
  - /api/state returns { snap, overview, project, entryCount, shown, limit }
    and caps entries to the newest 30 per project (?limit= overrides).

v4.2:
  - core folder: the registry now lives with the install at
    <core folder>\config\projects.json (the folder holding marktrail.exe) and
    wins over the user-wide %APPDATA%\marktrail\projects.json, which is
    auto-adopted (copied in) on first run and kept as a fallback.
  - "projects sync": per-project status overview — active/total entries,
    last update, and missing roots, for every registered project.
  - web UI: multi-project overview (project switcher; /api/state returns all
    projects with summaries when no project is selected).

v4.1:
  - "serve --login on|off": toggle the web UI login gate. "off" skips the
    password entirely (localhost convenience); "on" requires one.
  - "serve --clear-password": remove a stored password.
  - No password is preset: a fresh install has login enabled with no password,
    and the tray refuses to start until you set one or disable login.

v4.0:
  - tray app + localhost web UI ("marktrail serve"): a system-tray process
    hosts the ledger on http://127.0.0.1:<port> with a login gate (password
    stored as SHA-256 in appsettings.json, never in a ledger). Desktop and
    Start Menu shortcuts are registered on first run. Engine guardrails
    (humanOnlyLand, human-only trust) are enforced inside the engine, so the
    web UI can only act as the logged-in human. Requires the tray binary:
    go build -ldflags "-H=windowsgui" ./cmd/marktrail-tray (cgo).
  - "serve --set-password" configures the web UI password.
  - "serve --status" / "serve --stop" manage the tray app.

v3.2:
  - multi-project: register ledgers by short name ("marktrail projects add
    sage <root>"), pick one with --project <name>. Marktrail is multi-project
    with no default project — name the target with --root/--project.
  - plugin system: compiled-in Go-interface plugins (future features register
    as plugins) plus script plugins (.changes/plugins/*.ps1|.cmd|.py|.js|.mjs)
    that run at lifecycle events (init/start/sync/verify/submit/land/reopen).
    Inspect with "marktrail plugins list".

v3.1.1:
  - "guide" prints the built-in git-mirror learning guide (students:
    every Marktrail operation mirrored onto the git command it teaches);
    "guide agent" prints the onboarding context AI agents get on first
    connect. Both docs are also shipped as docs/GIT_MIRROR.md and
    docs/AGENT_ONBOARDING.md, and AGENTS_SNIPPET.md now carries the full
    agent guide.

v3.1:
  - land appends a "## Folder Breakdown" ASCII tree of the landed files.
  - every failure prints the correct usage of the feature that failed.
  - "ide" registered serena with coding clients (MCP). In v4.6 the MCP
    setup is removed; the IDE integration remains as a disabled, planned
    feature (status/enable/disable only).
`

// Run is the CLI entry point. Returns the process exit code.
func Run(argv []string) (exitCode int) {
	pa := parseCLIArgs(argv)
	argvSummary := append([]string{}, argv...)
	if len(argvSummary) > 8 {
		argvSummary = argvSummary[:8]
	}
	// v4.6: --agent prints the agent onboarding context (what Marktrail is
	// and how to use it). It works standalone ("marktrail --agent") and with
	// a command ("marktrail list --agent" — the guide first, then the
	// command), so an agent can ask for the context and the data in one call.
	if pa.has("agent") {
		asJSON := pa.has("json")
		if asJSON {
			printJSON(map[string]string{"kind": "agent", "markdown": guide.AgentOnboarding()})
		} else {
			fmt.Print(guide.AgentOnboarding())
		}
		if len(pa.positional) == 0 {
			return 0
		}
	}
	if len(pa.positional) == 0 {
		printHelp()
		return 0
	}
	cmd := pa.positional[0]
	asJSON := pa.has("json")
	quiet := pa.has("quiet")

	root, err := resolveRoot(pa)
	if err != nil {
		printError(asJSON, cmd, err)
		return 1
	}
	actor, explicitActor := parseActor(pa.str("actor"))
	diagEnd := diaglog.Start(root, diaglog.Event{
		Kind:    "action_start",
		Flow:    "cli",
		Actor:   actor,
		Source:  "cli.Run",
		Action:  cmd,
		Trigger: "cli",
		Root:    root,
		Detail:  map[string]any{"argv": argvSummary, "json": asJSON, "explicitActor": explicitActor},
	})
	defer func() {
		status := "ok"
		if exitCode != 0 {
			status = "error"
		}
		diagEnd(status, nil, map[string]any{"exitCode": exitCode})
	}()

	// v4.19: soft warning when --actor is omitted or unrecognized. No hard gate
	// here — hard gates are enforced at drop/recover. Skipped for list/recent,
	// where --actor is a filter rather than the caller's identity.
	if !explicitActor && cmd != "list" && cmd != "recent" {
		warnAgentActor(pa.str("actor"), asJSON)
	}

	// v4.16: --actor human is the human developer's identity. An AI agent must
	// not claim it without the user's explicit permission — warn but allow (the
	// humanOnlyLand / drop / recover gates stay the authority). Skipped for the
	// actor-filter commands (list/recent), where --actor human selects entries,
	// not identity.
	if pa.str("actor") == types.ActorHuman &&
		cmd != "list" && cmd != "recent" {
		warnHumanActor(cmd, asJSON)
	}

	fail := func(err error) int {
		printError(asJSON, cmd, err)
		diagEnd("error", err, map[string]any{"exitCode": 1})
		return 1
	}

	// v4.16 wrong-ledger guard: Marktrail is multi-project via a core
	// configuration folder and has NO default project. A write command with no
	// explicit target (--root/--project/MARKLINE_ROOT) and no ledger in the cwd
	// is refused with the active projects listed, so it can never silently write
	// into an arbitrary project (the trap that put entries in the wrong book).
	// Read-only commands keep the convenient cwd fallback without noise.
	if isWriteCommand(cmd) {
		if err := requireLedgerTarget(cmd, pa, root); err != nil {
			printError(asJSON, cmd, err)
			return 1
		}
	}

	switch cmd {
	case "help":
		printHelp()
		return 0

	case "version":
		fmt.Printf("marktrail %s (Markline v%d-compatible)\n", Version, engine.FormatVersion)
		// v4.8.1 trigger 2: a major-version reach regenerates the dependency
		// tracking report (docs/BOM.md). v4.9: the report is part of the
		// deployment package and must list the deployed version, so a stale
		// or missing report regenerates here too. Best effort - never blocks
		// the version.
		if regenerated, err := engine.SyncBOMReportForVersion(root, actor); err == nil && regenerated {
			fmt.Println("Dependency tracking report regenerated: docs/BOM.md")
		}
		return 0

	case "init": {
		if pa.has("git") && !pa.has("dry-run") {
			gitport.InitGitRepository(root)
		}
		// v4.5: --scaffold creates the recommended folders (src/, seed/)
		// before the ledger, so a fresh project starts well-shaped.
		if pa.has("scaffold") && !pa.has("dry-run") {
			created, _, _ := layout.Scaffold(root)
			if len(created) > 0 {
				fmt.Printf("Scaffolded recommended folders: %s\n", strings.Join(created, ", "))
			}
		}
		res, err := engine.InitLedger(root, pa.str("name"), actor, pa.has("dry-run"))
		if err != nil {
			return fail(err)
		}
		// v4.14: create + record the project's message folder (the per-project
		// agent-message mailbox). Idempotent: an existing folder is reused.
		if !res.DryRun {
			if folder, created, ferr := engine.EnsureOrRecordMessageFolder(root, actor); ferr == nil && created {
				fmt.Printf("Created the project message folder: %s\n", folder)
			}
		}
		if asJSON {
			printJSON(res)
			return 0
		}
		verb := "Initialized"
		if res.DryRun {
			verb = "[dry-run] Would create"
		}
		fmt.Printf("%s Marktrail ledger:\n", verb)
		for _, f := range res.CreatedFiles {
			fmt.Printf("  - %s\n", f)
		}
		// v4.5: recommend the layout when src/seed are missing. v4.19: the
		// advisory is also logged as a CHG so agents see it in the ledger.
		st := layout.Check(root)
		if !st.OK && !res.DryRun {
			fmt.Println(st.AdvisoryMessage())
			if entry, created, aerr := engine.LogLayoutAdvisoryChange(root, actor); aerr == nil && entry != nil {
				if created {
					fmt.Printf("Logged layout advisory CHG: %s (%s)\n", entry.Frontmatter.ID, entry.Frontmatter.Title)
				} else {
					fmt.Printf("Layout advisory CHG already open: %s (%s)\n", entry.Frontmatter.ID, entry.Frontmatter.Title)
				}
			}
		}
		return 0
	}

	case "start": {
		title := pa.str("title")
		if title == "" && len(pa.positional) > 1 {
			title = strings.Join(pa.positional[1:], " ")
		}
		if title == "" {
			// v4.16: a bare `marktrail start` (no --title) reports the active
			// projects and how to target one, instead of a dry usage error —
			// the first thing a multi-project user wants to see.
			if !asJSON {
				fmt.Print(activeProjectsReport())
				fmt.Println("\nStart a change in one of them with: marktrail --project <name> start --title \"...\"")
				return 0
			}
			return fail(fmt.Errorf(`missing --title "..."`))
		}
		entry, err := engine.StartChange(root, title, actor, pa.str("intent"),
			splitCSV(pa.str("refs")), splitCSV(pa.str("tags")), pa.has("worktree"), pa.str("project"), allProjectRefs)
		if err != nil {
			return fail(err)
		}
		// v4.8: --review runs the whole agent prep in one shot — sync the
		// diff, run the trusted checks, and submit — so the agent never has
		// to remember the three-step dance. The human side is one word too
		// ("review <ID> --actor human"); see the review command below.
		if pa.has("review") {
			entry, err = engine.SyncChange(root, entry.Frontmatter.ID, actor)
			if err != nil {
				return fail(err)
			}
			vr, err := engine.VerifyChange(root, entry.Frontmatter.ID, actor, nil)
			if err != nil {
				return fail(err)
			}
			sr, err := engine.SubmitChange(root, entry.Frontmatter.ID, actor)
			if err != nil {
				return fail(err)
			}
			if asJSON {
				printJSON(map[string]interface{}{
					"entry": entry, "verify": vr, "submit": sr,
				})
				return 0
			}
			fmt.Printf("Created %s (%s) on branch %s — synced, %d check(s) run, submitted for review\n",
				entry.Frontmatter.ID, entry.RelativePath, entry.Frontmatter.Branch, len(vr.Results))
			return 0
		}
		if asJSON {
			printJSON(entry)
			return 0
		}
		fmt.Printf("Created %s (%s) on branch %s\n",
			entry.Frontmatter.ID, entry.RelativePath, entry.Frontmatter.Branch)
		// v4.20 (CHG-081): agent soft gate — every step from in-progress
		// until approved/landed directs the agent to check its work on that
		// section before moving forward. Soft: it never blocks, it directs.
		if d := engine.SoftGateDirective(actor, entry.Frontmatter.Status); d != "" {
			fmt.Println(d)
		}
		return 0
	}

	case "sync": {
		if len(pa.positional) < 2 {
			return fail(fmt.Errorf("usage: marktrail sync <CHG-ID>"))
		}
		entry, err := engine.SyncChange(root, pa.positional[1], actor)
		if err != nil {
			return fail(err)
		}
		if asJSON {
			printJSON(entry)
			return 0
		}
		fmt.Printf("Synced %s: %d file(s), head %s\n",
			entry.Frontmatter.ID, len(entry.Frontmatter.FilesTouched), entry.Frontmatter.HeadSHA)
		// v4.20 (CHG-081): agent soft gate (see engine.SoftGateDirective).
		if d := engine.SoftGateDirective(actor, entry.Frontmatter.Status); d != "" {
			fmt.Println(d)
		}
		return 0
	}

	case "sync-active": {
		updated, err := engine.SyncActive(root, actor, quiet)
		if err != nil {
			return fail(err)
		}
		if updated == nil {
			if !quiet {
				if asJSON {
					printJSON(map[string]interface{}{"synced": nil})
				} else {
					fmt.Println("No active change entry to sync.")
				}
			}
			return 0
		}
		if asJSON {
			printJSON(updated)
			return 0
		}
		if !quiet {
			fmt.Printf("Synced active %s (%d files)\n",
				updated.Frontmatter.ID, len(updated.Frontmatter.FilesTouched))
		}
		return 0
	}

	case "active-id": {
		fmt.Println(engine.ActiveID(root))
		return 0
	}

	case "verify": {
		if len(pa.positional) < 2 {
			return fail(fmt.Errorf("usage: marktrail verify <CHG-ID>"))
		}
		// --check accepts a comma list and repeats (v3.1: the old parser
		// kept only the last flag and never split commas, so
		// "--check typecheck,build" silently matched no check).
		var checkIDs []string
		for _, c := range pa.all("check") {
			checkIDs = append(checkIDs, splitCSV(c)...)
		}
		res, err := engine.VerifyChange(root, pa.positional[1], actor, checkIDs)
		if err != nil {
			return fail(err)
		}
		if asJSON {
			printJSON(res)
		} else {
			fmt.Printf("Verification for %s (status: %s):\n",
				res.Entry.Frontmatter.ID, res.Entry.Frontmatter.Status)
			for _, r := range res.Results {
				fmt.Printf("  [%s] %s (%s) — %dms\n",
					strings.ToUpper(r.Status), r.ID, r.Command, r.DurationMs)
			}
			// v4.20 (CHG-081): agent soft gate (see engine.SoftGateDirective).
			if d := engine.SoftGateDirective(actor, res.Entry.Frontmatter.Status); d != "" {
				fmt.Println(d)
			}
		}
		if !res.AllPassed {
			return 1
		}
		return 0
	}

	case "submit": {
		if len(pa.positional) < 2 {
			return fail(fmt.Errorf("usage: marktrail submit <CHG-ID>"))
		}
		res, err := engine.SubmitChange(root, pa.positional[1], actor)
		if err != nil {
			return fail(err)
		}
		if asJSON {
			printJSON(res)
			return 0
		}
		fmt.Printf("Submitted %s. Dispatched %d hook(s).\n",
			res.Entry.Frontmatter.ID, len(res.Hooks))
		// v4.20 (CHG-081): agent soft gate — the entry is now For Review;
		// the agent waits for the human hard gate (For Review -> Approved).
		if d := engine.SoftGateDirective(actor, res.Entry.Frontmatter.Status); d != "" {
			fmt.Println(d)
		}
		return 0
	}

	case "land": {
		if len(pa.positional) < 2 {
			return fail(fmt.Errorf("usage: marktrail land <CHG-ID>"))
		}
		// v4.20 (CHG-081): the hard gate sits between For Review and
		// Approved. An agent that tries to land is refused with the gate
		// named — the engine enforces the same gate (humanOnlyLand).
		if bloodport.IsAgentActor(actor) {
			fmt.Fprintln(os.Stderr, "HARD GATE: the hard gate sits between For Review and Approved — only the human developer may land.")
			fmt.Fprintln(os.Stderr, "Ask the human to run: marktrail review "+pa.positional[1]+" --actor human")
		}
		res, err := engine.LandChange(root, pa.positional[1], actor)
		if err != nil {
			return fail(err)
		}
		if asJSON {
			printJSON(res)
			return 0
		}
		fmt.Printf("Landed %s at %s. Dispatched %d hook(s).\n",
			res.Entry.Frontmatter.ID, res.Entry.Frontmatter.HeadSHA, len(res.Hooks))
		return 0
	}

	case "review": {
		// v4.8: the one-word human review — run the trusted checks, then
		// land. The engine never required submit-before-land, so review
		// works from any prepared state (active, verified or submitted).
		// The humanOnlyLand guardrail still applies: only a human lands.
		if len(pa.positional) < 2 {
			return fail(fmt.Errorf("usage: marktrail review <CHG-ID> [--actor human]"))
		}
		id := pa.positional[1]
		vr, err := engine.VerifyChange(root, id, actor, nil)
		if err != nil {
			return fail(err)
		}
		res, err := engine.LandChange(root, id, actor)
		if err != nil {
			return fail(err)
		}
		if asJSON {
			printJSON(map[string]interface{}{"verify": vr, "land": res})
			return 0
		}
		fmt.Printf("Reviewed %s: %d check(s) run, landed at %s. Dispatched %d hook(s).\n",
			res.Entry.Frontmatter.ID, len(vr.Results), res.Entry.Frontmatter.HeadSHA, len(res.Hooks))
		return 0
	}

	case "reopen": {
		if len(pa.positional) < 2 {
			return fail(fmt.Errorf("usage: marktrail reopen <CHG-ID>"))
		}
		entry, err := engine.ReopenChange(root, pa.positional[1], actor)
		if err != nil {
			return fail(err)
		}
		if asJSON {
			printJSON(entry)
			return 0
		}
		fmt.Printf("Reopened %s to active.\n", entry.Frontmatter.ID)
		return 0
	}

	case "drop": {
		// Soft gate: dropping a CHG marks its decision as discarded. Warn what
		// that means and require confirmation unless --yes was passed; stdin
		// that cannot confirm (pipes, EOF) cancels rather than silently drops.
		if len(pa.positional) < 2 {
			return fail(fmt.Errorf("usage: marktrail drop <CHG-ID> [--yes]"))
		}
		id := pa.positional[1]
		// Hard gate first (v4.19): only the human user may discard a decision.
		// Agents and other actors get the warning and are refused before any
		// confirmation prompt; engine.DropChange enforces the same gate.
		if actor != types.ActorHuman {
			fmt.Fprintf(os.Stderr, "WARNING: discarding a CHG (%s) should only be done by the user (human).\n", id)
			fmt.Fprintln(os.Stderr, "This action is hard gated for autonomous agents; ask the user to run it.")
			_, err := engine.DropChange(root, id, actor)
			return fail(err)
		}
		fmt.Fprintf(os.Stderr, "WARNING: dropping %s marks its decision as discarded.\n", id)
		fmt.Fprintln(os.Stderr, "The CHG stays recorded in the ledger as discarded — never completed, will not be implemented.")
		if !pa.has("yes") {
			fmt.Print("Type 'yes' to confirm: ")
			var answer string
			if _, err := fmt.Fscanln(os.Stdin, &answer); err != nil {
				return fail(fmt.Errorf("drop cancelled (confirmation required; pass --yes to accept the warning)"))
			}
			answer = strings.ToLower(strings.TrimSpace(answer))
			if answer != "y" && answer != "yes" {
				return fail(fmt.Errorf("drop cancelled"))
			}
		}
		entry, err := engine.DropChange(root, id, actor)
		if err != nil {
			return fail(err)
		}
		if asJSON {
			printJSON(entry)
			return 0
		}
		fmt.Printf("Dropped %s (decision discarded; never completed, will not be implemented).\n", entry.Frontmatter.ID)
		return 0
	}

	case "recover": {
		// Hard gate: only the human user may restore a discarded CHG. The engine
		// enforces this too; the warning here is for autonomous agents.
		if len(pa.positional) < 2 {
			return fail(fmt.Errorf("usage: marktrail recover <CHG-ID> [--actor human] [--json]"))
		}
		id := pa.positional[1]
		if actor != types.ActorHuman {
			fmt.Fprintf(os.Stderr, "WARNING: recovering a discarded CHG (%s) should only be done by the user (human).\n", id)
			fmt.Fprintln(os.Stderr, "This action is hard gated for autonomous agents; ask the user to run it.")
		}
		entry, err := engine.RecoverChange(root, id, actor)
		if err != nil {
			return fail(err)
		}
		if asJSON {
			printJSON(entry)
			return 0
		}
		fmt.Printf("Recovered %s to active (discarded decision restored by human).\n", entry.Frontmatter.ID)
		return 0
	}

	case "list": {
		// v4.6: --status takes the on-disk statuses (active, verified,
		// submitted, landed, discarded, draft) plus friendly words: pending (in
		// progress = active + verified), review (submitted), approved
		// (landed), dropped (discarded). --actor filters by who owns the entries.
		statusFilter := types.NormalizeStatusFilter(pa.str("status"))
		if raw := pa.str("status"); raw != "" && statusFilter == "" {
			return fail(fmt.Errorf("invalid status %q (use pending, review, approved, active, verified, submitted, landed or discarded)", raw))
		}
		entries := engine.ListEntries(root, statusFilter)
		actorFilter := pa.str("actor")
		if actorFilter != "" && !types.ValidActor(actorFilter) {
			return fail(fmt.Errorf("invalid actor %q (use human, claude, codex, agent or agent:<app>)", actorFilter))
		}
		if actorFilter != "" {
			var kept []types.Entry
			for _, e := range entries {
				if e.Frontmatter.Actor == actorFilter {
					kept = append(kept, e)
				}
			}
			entries = kept
		}
		if asJSON {
			var summary []map[string]interface{}
			for _, e := range entries {
				summary = append(summary, map[string]interface{}{
					"id": e.Frontmatter.ID, "status": e.Frontmatter.Status,
					"statusLabel": types.FriendlyStatus(e.Frontmatter.Status),
					"title": e.Frontmatter.Title, "actor": e.Frontmatter.Actor,
					"files": len(e.Frontmatter.FilesTouched), "updated_at": e.Frontmatter.UpdatedAt,
				})
			}
			printJSON(summary)
			return 0
		}
		if len(entries) == 0 {
			fmt.Println("No change entries found.")
			return 0
		}
		for _, e := range entries {
			// cli-kit pattern: status words carry the meaning; color only
			// highlights (same palette/mapping as the home page). Gated by
			// clistyle — plain output when NO_COLOR or not a color terminal.
			status := clistyle.StatusColor(e.Frontmatter.Status)(e.Frontmatter.Status)
			fmt.Printf("%s  [%-9s]  %s (%d files, %s)\n",
				e.Frontmatter.ID, status, e.Frontmatter.Title,
				len(e.Frontmatter.FilesTouched), e.Frontmatter.Actor)
		}
		return 0
	}

	case "recent": {
		// v4.6: the newest ledger events (events.jsonl) with their actors —
		// "who changed what, last". Shows the human and every agent's most
		// recent activity; --actor filters to one actor (human vs the
		// agents), N caps the count (default 10).
		limit := 10
		if len(pa.positional) > 1 && pa.positional[1] != "" {
			n, err := parseIntOr(pa.positional[1])
			if err != nil {
				return fail(fmt.Errorf("usage: marktrail recent [N]"))
			}
			limit = n
		}
		actorFilter := pa.str("actor")
		if actorFilter != "" && !types.ValidActor(actorFilter) {
			return fail(fmt.Errorf("invalid actor %q (use human, claude, codex, agent or agent:<app>)", actorFilter))
		}
		// Read all events (newest first), filter by actor first, THEN cap to
		// N. Capping before filtering would drop a filtered actor's older
		// events (the newest N overall might belong to other actors).
		all := engine.ReadEvents(root, 0)
		if actorFilter != "" {
			var kept []types.Event
			for _, ev := range all {
				if ev.Actor == actorFilter {
					kept = append(kept, ev)
				}
			}
			all = kept
		}
		if limit > 0 && len(all) > limit {
			all = all[:limit]
		}
		events := all
		if asJSON {
			printJSON(events)
			return 0
		}
		if len(events) == 0 {
			fmt.Println("No recent ledger events.")
			return 0
		}
		who := ""
		if actorFilter != "" {
			who = " (" + actorFilter + " only)"
		}
		fmt.Printf("Last %d ledger event(s)%s, newest first:\n", len(events), who)
		for _, ev := range events {
			id := "-"
			if ev.ChangeID != nil && *ev.ChangeID != "" {
				id = *ev.ChangeID
			}
			fmt.Printf("%s  %-8s  %-9s  %s  %s\n",
				ev.Timestamp, ev.Type, ev.Actor, id, ev.Summary)
		}
		return 0
	}

	case "show": {
		if len(pa.positional) < 2 {
			return fail(fmt.Errorf("usage: marktrail show <CHG-ID>"))
		}
		id := strings.ToUpper(pa.positional[1])
		for _, e := range engine.ReadEntries(root) {
			if strings.ToUpper(e.Frontmatter.ID) == id {
				if asJSON {
					printJSON(e)
				} else {
					fmt.Print(e.RawMarkdown)
				}
				return 0
			}
		}
		return fail(fmt.Errorf("change %s not found", id))
	}

	case "trust": {
		if len(pa.positional) < 2 {
			return fail(fmt.Errorf("usage: marktrail trust <check-id> [--revoke]"))
		}
		cfg, err := engine.TrustCheck(root, pa.positional[1], !pa.has("revoke"), actor)
		if err != nil {
			return fail(err)
		}
		if asJSON {
			printJSON(cfg)
			return 0
		}
		verb := "Revoked"
		if !pa.has("revoke") {
			verb = "Granted"
		}
		fmt.Printf("%s trust for check %q.\n", verb, pa.positional[1])
		return 0
	}

	case "repair": {
		report, err := engine.Repair(root, pa.has("fix"))
		if err != nil {
			return fail(err)
		}
		// v4.15: misplaced-CHG detection. An entry whose content names a
		// DIFFERENT registered project than the one whose ledger holds it is
		// flagged (and moved with --fix). The registry is read here (the engine
		// cannot import it — projects imports engine), then handed to the
		// engine as a plain name->root map.
		projectRoots := registryNameToRoot()
		misplaced := engine.DetectMisplacedEntries(root, projectRoots)
		// Track which misplaced entries were actually moved so the report can
		// show an accurate per-entry status (a failed move must NOT be labelled
		// [repaired] just because --fix was passed).
		movedIDs := map[string]bool{}
		var moved []engine.MoveResult
		if pa.has("fix") && len(misplaced) > 0 {
			for _, m := range misplaced {
				res, merr := engine.MoveEntryToLedger(root, m.TargetRoot, m.Entry.Frontmatter.ID, actor)
				if merr != nil {
					report.Issues = append(report.Issues, types.DoctorIssue{
						Code: "misplaced_change", Severity: "error",
						File: ".changes/entries/" + m.Entry.FileName,
						Message: fmt.Sprintf("could not move %s to %q: %v", m.Entry.Frontmatter.ID, m.TargetProject, merr),
						Repairable: false,
					})
					continue
				}
				movedIDs[m.Entry.Frontmatter.ID] = true
				moved = append(moved, res)
				report.RepairedCount++
			}
		}
		// Emit one issue per misplaced entry. With --fix the entry was either
		// moved (mark it repaired) or failed (the error issue above already
		// covers it — skip the warning so it is not double-reported).
		for _, m := range misplaced {
			if pa.has("fix") {
				if movedIDs[m.Entry.Frontmatter.ID] {
					report.Issues = append(report.Issues, types.DoctorIssue{
						Code: "misplaced_change", Severity: "info",
						File: ".changes/entries/" + m.Entry.FileName,
						Message: fmt.Sprintf("%s moved to project %q (%s). %s",
							m.Entry.Frontmatter.ID, m.TargetProject, m.TargetRoot, m.Reason),
						Repairable: false,
					})
				}
				// A failed move already produced an error issue; do not also emit
				// a repairable warning for it.
				continue
			}
			report.Issues = append(report.Issues, types.DoctorIssue{
				Code: "misplaced_change", Severity: "warning",
				File: ".changes/entries/" + m.Entry.FileName,
				Message: fmt.Sprintf("%s belongs in project %q (%s), not this ledger. %s",
					m.Entry.Frontmatter.ID, m.TargetProject, m.TargetRoot, m.Reason),
				Repairable: true,
			})
		}
		if asJSON {
			printJSON(map[string]interface{}{"report": report, "misplaced": misplaced, "moved": moved})
		} else {
			fmt.Printf("Repair checked %d entries, %d events (repaired: %d):\n",
				report.CheckedEntries, report.CheckedEvents, report.RepairedCount)
			if len(report.Issues) == 0 {
				fmt.Println("  All checks healthy.")
			}
			for _, i := range report.Issues {
				fix := ""
				if i.Repairable {
					if pa.has("fix") {
						fix = " [repaired]"
					} else {
						fix = " [repairable: rerun with --fix]"
					}
				}
				fmt.Printf("  [%s] %s: %s%s\n", strings.ToUpper(i.Severity), i.File, i.Message, fix)
			}
			for _, mv := range moved {
				fmt.Printf("  moved %s -> %s:%s (move CHG %s)\n", mv.SourceID, filepath.Base(mv.TargetRoot), mv.TargetID, mv.MoveCHGID)
			}
		}
		// v4.15: recompute health now that misplaced-CHG issues have been
		// appended (engine.Repair computed Healthy before they existed). A
		// successfully-moved entry is resolved (info), not a failure; only an
		// un-fixed warning or a failed move (error) makes the ledger unhealthy.
		healthy := true
		for _, i := range report.Issues {
			if i.Severity == "error" || (i.Severity == "warning" && !pa.has("fix")) {
				healthy = false
				break
			}
		}
		if !healthy {
			return 1
		}
		return 0
	}

	case "chg": {
		// v4.15: explicit cross-ledger CHG moves. "marktrail chg move <id>
		// --to <project|root>" relocates one entry to the ledger that owns its
		// work (the manual counterpart to repair's auto-detection).
		if len(pa.positional) < 2 {
			return fail(fmt.Errorf("usage: marktrail chg move <change-id> --to <project-or-root>"))
		}
		sub := strings.ToLower(pa.positional[1])
		if sub != "move" {
			return fail(fmt.Errorf("unknown chg subcommand %q (try: move)", sub))
		}
		if len(pa.positional) < 3 {
			return fail(fmt.Errorf("usage: marktrail chg move <change-id> --to <project-or-root>"))
		}
		changeID := pa.positional[2]
		target := pa.str("to")
		if target == "" {
			return fail(fmt.Errorf("chg move needs --to <project-or-root>"))
		}
		// Resolve the target: a registered project name, or a directory root.
		targetRoot := target
		if r, err := projects.Resolve(target); err == nil {
			targetRoot = r
		} else if abs, aerr := filepath.Abs(target); aerr == nil {
			if _, serr := os.Stat(paths.EntriesDir(abs)); serr != nil {
				return fail(fmt.Errorf("--to %q is neither a registered project nor a ledger directory", target))
			}
			targetRoot = abs
		}
		res, err := engine.MoveEntryToLedger(root, targetRoot, changeID, actor)
		if err != nil {
			return fail(err)
		}
		if asJSON {
			printJSON(res)
			return 0
		}
		fmt.Printf("Moved %s -> %s:%s\n", res.SourceID, filepath.Base(res.TargetRoot), res.TargetID)
		fmt.Printf("  move-tracking change: %s (closed)\n", res.MoveCHGID)
		fmt.Printf("  the original %s is closed in place with a pointer to its new home.\n", res.SourceID)
		return 0
	}

	case "migrate": {
		report, err := engine.Migrate(root, pa.has("dry-run"))
		if err != nil {
			return fail(err)
		}
		// v4.12: "nothing to migrate" is a successful no-op, not an error
		// (sweep issue 2): a beginner who never had Markline gets a green
		// message instead of a red failure.
		if report.NoLegacy {
			if asJSON {
				printJSON(map[string]interface{}{"noLegacy": true, "message": "No legacy .markline/ ledger found — nothing to migrate."})
				return 0
			}
			fmt.Println("No legacy .markline/ ledger found — nothing to migrate.")
			return 0
		}
		if asJSON {
			printJSON(report)
			return 0
		}
		verb := "Migrated"
		if pa.has("dry-run") {
			verb = "[dry-run] Would migrate"
		}
		fmt.Printf("%s %d legacy entry/entries from %s:\n", verb, len(report.Migrated), report.Source)
		for _, m := range report.Migrated {
			fmt.Printf("  - %s\n", m)
		}
		for _, s := range report.Skipped {
			fmt.Printf("  skipped: %s\n", s)
		}
		for _, c := range report.Conflicts {
			fmt.Printf("  conflict: %s\n", c)
		}
		if report.BackupDir != "" {
			fmt.Printf("Backup: %s\n", report.BackupDir)
		}
		return 0
	}

	case "hooks": {
		// v4.12: the bare form defaults to a read-only status view (what the
		// sweep flagged): a beginner typing "marktrail hooks" to see what is
		// installed gets a status listing, not a red usage error. The
		// install/uninstall/test subcommands are unchanged.
		if len(pa.positional) < 2 {
			isGit := gitport.IsGitRepository(root)
			hooksDir := filepath.Join(root, ".git", "hooks")
			installed := []string{}
			if isGit {
				if ents, err := os.ReadDir(hooksDir); err == nil {
					for _, e := range ents {
						name := e.Name()
						if strings.HasSuffix(name, ".sample") {
							continue
						}
						installed = append(installed, name)
					}
				}
			}
			if asJSON {
				printJSON(map[string]interface{}{
					"isGitRepo":  isGit,
					"hooksDir":   hooksDir,
					"installed":  installed,
					"subcommands": []string{"install", "uninstall", "test <CHG-ID>"},
				})
				return 0
			}
			fmt.Println("Git hooks status:")
			if !isGit {
				fmt.Println("  no .git repository here — hooks need git (marktrail init --git)")
			} else {
				fmt.Printf("  repository: %s\n", hooksDir)
				if len(installed) == 0 {
					fmt.Println("  installed: (none — run 'marktrail hooks install')")
				} else {
					fmt.Printf("  installed: %s\n", strings.Join(installed, ", "))
				}
			}
			fmt.Println("Subcommands: install | uninstall | test <CHG-ID>")
			return 0
		}
		sub := pa.positional[1]
		switch sub {
		case "install":
			ok, msg := gitport.InstallGitHooks(root)
			if asJSON {
				printJSON(map[string]interface{}{"ok": ok, "message": msg})
			} else {
				fmt.Println(msg)
			}
			if !ok {
				return 1
			}
			return 0
		case "uninstall":
			ok, msg := gitport.UninstallGitHooks(root)
			if asJSON {
				printJSON(map[string]interface{}{"ok": ok, "message": msg})
			} else {
				fmt.Println(msg)
			}
			return 0
		case "test":
			if len(pa.positional) < 3 {
				return fail(fmt.Errorf("usage: marktrail hooks test <CHG-ID>"))
			}
			records, err := engine.TestHookDispatch(root, pa.positional[2])
			if err != nil {
				return fail(err)
			}
			if asJSON {
				printJSON(records)
				return 0
			}
			for _, r := range records {
				fmt.Printf("  [%s] %s: %s\n", strings.ToUpper(r.Status), r.Target, r.Detail)
			}
			return 0
		default:
			return fail(fmt.Errorf("usage: marktrail hooks install | uninstall | test <CHG-ID>"))
		}
	}

	case "map": {
		snap := engine.GetLedgerSnapshot(root)
		if asJSON {
			printJSON(snap.CodebaseMap)
			return 0
		}
		fmt.Print(snap.RawMapMarkdown)
		return 0
	}

	case "guide": {
		// v3.1.1: built-in documentation. "guide" prints the git-mirror
		// learning guide (students/beginners); "guide agent" prints the
		// onboarding context AI agents receive on first connect.
		sub := ""
		if len(pa.positional) > 1 {
			sub = strings.ToLower(pa.positional[1])
		}
		if sub == "agent" {
			if asJSON {
				printJSON(map[string]string{"kind": "agent", "markdown": guide.AgentOnboarding()})
				return 0
			}
			fmt.Print(guide.AgentOnboarding())
			return 0
		}
		if sub != "" {
			return fail(fmt.Errorf("unknown guide topic %q (available: agent)", sub))
		}
		if asJSON {
			printJSON(map[string]string{"kind": "git-mirror", "markdown": guide.GitMirror()})
			return 0
		}
		fmt.Print(guide.GitMirror())
		return 0
	}

	case "ide": {
		// v4.6: the IDE integration survives the MCP removal as a DISABLED,
		// not-yet-designed feature. Only the state machine exists (status /
		// enable / disable, human-only, recorded in events.jsonl); the
		// actual integration and the old "setup <client>" serena MCP
		// registration are removed.
		// v4.12: the bare form defaults to "status" (read-only, exit 0)
		// instead of a usage error — same pattern as "nanolize" and "deps".
		sub := ""
		if len(pa.positional) > 1 {
			sub = pa.positional[1]
		}
		if sub == "" {
			sub = "status"
		}
		switch sub {
		case "status":
			st := ideport.Status(root)
			if asJSON {
				printJSON(st)
				return 0
			}
			fmt.Printf("IDE integration: %s\n", st.Note())
			return 0

		case "enable":
			if actor != types.ActorHuman {
				return fail(fmt.Errorf("guardrail blocked: only a human developer can enable IDE integration"))
			}
			if err := ideport.Enable(root, actor); err != nil {
				return fail(err)
			}
			engine.AppendLedgerEvent(root, "ide_enabled", nil, actor, "Enabled IDE integration (feature disabled by default; integration not yet designed)", nil)
			if asJSON {
				printJSON(map[string]interface{}{"enabled": true, "planned": true})
				return 0
			}
			fmt.Println("IDE integration enabled. The integration itself is planned but not yet designed; nothing connects to an IDE until a future version implements it.")
			return 0

		case "disable":
			if actor != types.ActorHuman {
				return fail(fmt.Errorf("guardrail blocked: only a human developer can disable IDE integration"))
			}
			if err := ideport.Disable(root); err != nil {
				return fail(err)
			}
			engine.AppendLedgerEvent(root, "ide_disabled", nil, actor, "Disabled IDE integration", nil)
			if asJSON {
				printJSON(map[string]interface{}{"enabled": false})
				return 0
			}
			fmt.Println("IDE integration disabled.")
			return 0

		default:
			return fail(fmt.Errorf("usage: marktrail ide status | enable | disable [--json]"))
		}
	}

	case "projects": {
		// v3.2: multi-project registry. v4.2: core-local registry
		// (<core folder>\config\projects.json) + "sync" (per-project
		// status overview). v4.19 (CHG-077): fold / archive / unarchive
		// (human-gated). Subcommands: add / list / remove / sync / fold /
		// archive / unarchive.
		if len(pa.positional) < 2 {
			return fail(fmt.Errorf("usage: marktrail projects add <name> <root> | list | remove <name> | sync | fold <old> --into <new> | archive <name> | unarchive <name> [--json]"))
		}
		sub := strings.ToLower(pa.positional[1])
		switch sub {
		case "add":
			if len(pa.positional) < 4 {
				return fail(fmt.Errorf("usage: marktrail projects add <name> <root> [--scaffold]"))
			}
			reg, err := projects.Add(pa.positional[2], pa.positional[3])
			if err != nil {
				return fail(err)
			}
			// v4.5: recommended-layout check (src/ + seed/). --scaffold
			// creates the missing folders; otherwise the recommendation is
			// only printed. Never blocks registration.
			layRoot := pa.positional[3]
			if abs, aerr := filepath.Abs(layRoot); aerr == nil {
				layRoot = abs
			}
			st := layout.Check(layRoot)
			var created []string
			if pa.has("scaffold") && len(st.Missing) > 0 {
				created, _, _ = layout.Scaffold(layRoot)
				st = layout.Check(layRoot)
			}
			// v4.14: create + record the project's message folder (the
			// per-project agent-message mailbox) alongside the scaffold.
			// Idempotent: an existing folder is reused.
			msgFolder, _, _ := engine.EnsureOrRecordMessageFolder(layRoot, actor)
			if asJSON {
				printJSON(map[string]interface{}{"registry": reg, "layout": st, "scaffolded": created, "messageFolder": msgFolder})
				return 0
			}
			fmt.Printf("Registered project %q -> %s\n", pa.positional[2], pa.positional[3])
			if len(created) > 0 {
				fmt.Printf("Scaffolded: %s\n", strings.Join(created, ", "))
			}
			if msgFolder != "" {
				fmt.Printf("Message folder (agent-message mailbox): %s\n", msgFolder)
			}
			if !st.OK {
				fmt.Println(st.AdvisoryMessage())
				// v4.19: log missing folders as a layout-advisory CHG (advisory only).
				if regRoot, rerr := projects.Resolve(pa.positional[2]); rerr == nil && engine.EnsureInitialized(regRoot) {
					if entry, created, aerr := engine.LogLayoutAdvisoryChange(regRoot, actor); aerr == nil && entry != nil {
						if created {
							fmt.Printf("Logged layout advisory CHG: %s (%s)\n", entry.Frontmatter.ID, entry.Frontmatter.Title)
						} else {
							fmt.Printf("Layout advisory CHG already open: %s (%s)\n", entry.Frontmatter.ID, entry.Frontmatter.Title)
						}
					}
				}
			}
			return 0
		case "list":
			entries, err := projects.List()
			if err != nil {
				return fail(err)
			}
			if asJSON {
				printJSON(entries)
				return 0
			}
			if len(entries) == 0 {
				fmt.Println("No projects registered. Add one with: marktrail projects add <name> <root>")
				return 0
			}
			for _, e := range entries {
				suffix := ""
				switch {
				case e.FoldedInto != "":
					suffix = "  [folded into " + e.FoldedInto + " — permanent]"
				case e.Archived:
					suffix = "  [archived — recoverable]"
				}
				fmt.Printf("  %-16s %s%s\n", e.Name, e.Root, suffix)
			}
			fmt.Println("Use --project <name> to work in a registered project.")
			return 0
		case "remove":
			if len(pa.positional) < 3 {
				return fail(fmt.Errorf("usage: marktrail projects remove <name>"))
			}
			reg, err := projects.Remove(pa.positional[2])
			if err != nil {
				return fail(err)
			}
			if asJSON {
				printJSON(reg)
				return 0
			}
			fmt.Printf("Removed project %q.\n", pa.positional[2])
			return 0
		case "fold": {
			// v4.19 (CHG-077): permanently fold one project into another.
			// HUMAN-GATED. Numbered advisory + confirm (the user's
			// requirement: "number advisory on the CLI").
			if len(pa.positional) < 3 {
				return fail(fmt.Errorf("usage: marktrail projects fold <old> --into <new> [--yes]"))
			}
			oldName := strings.ToLower(pa.positional[2])
			intoName := strings.ToLower(strings.TrimSpace(pa.str("into")))
			if intoName == "" {
				return fail(fmt.Errorf("fold requires --into <new> (the project to consolidate into)"))
			}
			if actor != types.ActorHuman {
				return fail(fmt.Errorf("guardrail blocked fold: only a human developer can fold a project (it is permanent — even recover cannot bring it back). Ask the user to run: marktrail projects fold %s --into %s --actor human", oldName, intoName))
			}
			oldRoot, err := projects.Resolve(oldName)
			if err != nil {
				return fail(err)
			}
			newRoot, err := projects.Resolve(intoName)
			if err != nil {
				return fail(err)
			}
			// Numbered advisory (requirement 1: warn it is permanent).
			adv := foldAdvisory(oldName, oldRoot, intoName, newRoot)
			if !asJSON {
				fmt.Println(adv)
			}
			if !pa.has("yes") {
				if asJSON {
					printJSON(map[string]interface{}{"advisory": adv, "confirmed": false, "hint": "re-run with --yes to confirm"})
					return 0
				}
				fmt.Println("\nNot confirmed — nothing was changed. Re-run with --yes to proceed.")
				return 0
			}
			res, err := engine.FoldProject(oldRoot, newRoot, oldName, intoName, actor)
			if err != nil {
				return fail(err)
			}
			// Registry marker (permanent fold). The engine stayed independent
			// of the registry package; the CLI writes the marker here.
			if _, err := projects.MarkFolded(oldName, intoName); err != nil {
				return fail(err)
			}
			if asJSON {
				printJSON(res)
				return 0
			}
			fmt.Printf("\nFolded %q into %q.\n", oldName, intoName)
			fmt.Printf("  final CHG (old):    %s\n", res.FinalCHG)
			fmt.Printf("  absorb CHG (new):   %s\n", res.AbsorbCHG)
			fmt.Printf("  files copied:       %d → %s\n", res.CopiedFiles, filepath.Join(newRoot, "folded", oldName))
			if res.DeletedRoot {
				fmt.Printf("  old root removed:   %s\n", oldRoot)
			} else {
				fmt.Printf("  old root kept:      %s (not empty — remove manually)\n", oldRoot)
			}
			return 0
		}
		case "archive": {
			// v4.19 (CHG-077): quiet a project (recoverable). HUMAN-GATED.
			if len(pa.positional) < 3 {
				return fail(fmt.Errorf("usage: marktrail projects archive <name> [--yes]"))
			}
			name := strings.ToLower(pa.positional[2])
			if actor != types.ActorHuman {
				return fail(fmt.Errorf("guardrail blocked archive: only a human developer can archive a project. Ask the user to run: marktrail projects archive %s --actor human", name))
			}
			root, err := projects.Resolve(name)
			if err != nil {
				return fail(err)
			}
			adv := archiveAdvisory(name, root)
			if !asJSON {
				fmt.Println(adv)
			}
			if !pa.has("yes") {
				if asJSON {
					printJSON(map[string]interface{}{"advisory": adv, "confirmed": false, "hint": "re-run with --yes to confirm"})
					return 0
				}
				fmt.Println("\nNot confirmed — nothing was changed. Re-run with --yes to proceed.")
				return 0
			}
			if _, err := engine.ArchiveProject(root, name, actor); err != nil {
				return fail(err)
			}
			if _, err := projects.SetArchived(name, true); err != nil {
				return fail(err)
			}
			if asJSON {
				printJSON(map[string]interface{}{"project": name, "archived": true, "root": root})
				return 0
			}
			fmt.Printf("Archived project %q (quieted; recoverable via 'projects unarchive %s').\n", name, name)
			return 0
		}
		case "unarchive": {
			// v4.19 (CHG-077): restore an archived project. HUMAN-GATED.
			// Refuses a permanently folded project.
			if len(pa.positional) < 3 {
				return fail(fmt.Errorf("usage: marktrail projects unarchive <name>"))
			}
			name := strings.ToLower(pa.positional[2])
			if actor != types.ActorHuman {
				return fail(fmt.Errorf("guardrail blocked unarchive: only a human developer can unarchive a project. Ask the user to run: marktrail projects unarchive %s --actor human", name))
			}
			root, err := projects.Resolve(name)
			if err != nil {
				return fail(err)
			}
			if _, err := engine.UnarchiveProject(root, name, actor); err != nil {
				return fail(err)
			}
			if _, err := projects.Unarchive(name); err != nil {
				return fail(err)
			}
			if asJSON {
				printJSON(map[string]interface{}{"project": name, "archived": false, "root": root})
				return 0
			}
			fmt.Printf("Unarchived project %q (restored to active).\n", name)
			return 0
		}
		case "sync": {
			// v4.2: per-project status overview — the "overseer" view.
			// Reads every registered root and reports its ledger state;
			// never fails on a missing root (it is reported instead).
			summaries, err := projects.Summarize()
			if err != nil {
				return fail(err)
			}
			if asJSON {
				printJSON(summaries)
				return 0
			}
			if len(summaries) == 0 {
				fmt.Println("No projects registered. Add one with: marktrail projects add <name> <root>")
				return 0
			}
			active, err := projects.ActiveRegistryPath()
			if err == nil {
				fmt.Printf("Registry: %s\n", active)
			}
			for _, s := range summaries {
				if !s.Exists {
					fmt.Printf("  %-16s MISSING ROOT: %s\n", s.Name, s.Root)
					continue
				}
				if !s.Initialized {
					fmt.Printf("  %-16s no ledger (run: marktrail init --project %s)\n", s.Name, s.Name)
					continue
				}
				last := s.LastUpdate
				if last == "" {
					last = "(no entries)"
				}
				// v4.6: friendly status terms — pending (in progress),
				// for review (submitted), approved (landed).
				fmt.Printf("  %-16s %d pending · %d for review · %d approved (%d total) · last %s\n",
					s.Name, s.Pending, s.ForReview, s.Approved, s.Total, last)
				// v4.6: recommended-layout check (src/ + seed/ + ICM/). v4.19:
				// advisory instructs agents to create missing folders (and why).
				st := layout.Check(s.Root)
				if !st.OK {
					fmt.Printf("  └ layout advisory (no hard gate): missing %s\n", strings.Join(st.Missing, ", "))
					for _, m := range st.Missing {
						fmt.Printf("    - %s\n", layout.Purpose(m))
					}
					fmt.Printf("    Agents: create these folders (or run 'marktrail init --project %s --scaffold').\n", s.Name)
				}
			}
			return 0
		}
		default:
			return fail(fmt.Errorf("usage: marktrail projects add <name> <root> | list | remove <name> | sync"))
		}
	}

	case "plugins": {
		// v3.2: plugin system inspection. Subcommands: list (compiled-in +
		// script plugins for this ledger).
		// v4.12: the bare form defaults to "list" (read-only, exit 0)
		// instead of a usage error — same pattern as "nanolize" and "deps".
		sub := "list"
		if len(pa.positional) > 1 {
			sub = strings.ToLower(pa.positional[1])
		}
		switch sub {
		case "list":
			compiled := plugin.Registered()
			scripts := plugin.DiscoverScripts(root)
			if asJSON {
				printJSON(map[string]interface{}{
					"compiledIn": compiledNames(compiled),
					"scripts":    scripts,
					"events":     eventStrings(),
				})
				return 0
			}
			fmt.Println("Compiled-in plugins:")
			if len(compiled) == 0 {
				fmt.Println("  (none)")
			}
			for _, p := range compiled {
				fmt.Printf("  - %s\n", p.Name())
			}
			fmt.Println("Script plugins (.changes/plugins/):")
			if len(scripts) == 0 {
				fmt.Println("  (none — drop a .ps1/.cmd/.py/.js/.mjs script there; see docs/USAGE.md)")
			}
			for _, s := range scripts {
				fmt.Printf("  - %s (%s) handles: %s\n", s.Name, s.Language, strings.Join(s.Events, ", "))
			}
			fmt.Println("Lifecycle events:", strings.Join(eventStrings(), ", "))
			return 0
		default:
			return fail(fmt.Errorf("usage: marktrail plugins list"))
		}
	}

	case "ignore": {
		// v4.4: .gitignore management. Subcommands: status (list ignore
		// files + what the built-in matcher ignores), test <path>... (is
		// this path ignored, and by which rule), add <pattern>... (append
		// patterns to .gitignore).
		sub := "status"
		if len(pa.positional) > 1 {
			sub = strings.ToLower(pa.positional[1])
		}
		switch sub {
		case "status":
			sources := gitport.IgnoredFileSources(root)
			// List everything on disk (no filtering) so status can show
			// what the ignore rules exclude.
			var all []string
			var walk func(dir string)
			walk = func(dir string) {
				ents, err := os.ReadDir(dir)
				if err != nil {
					return
				}
				sort.Slice(ents, func(i, j int) bool { return ents[i].Name() < ents[j].Name() })
				for _, ent := range ents {
					if ent.Name() == ".git" {
						continue
					}
					full := filepath.Join(dir, ent.Name())
					rel, err := filepath.Rel(root, full)
					if err != nil {
						continue
					}
					relSlash := filepath.ToSlash(rel)
					if ent.IsDir() {
						walk(full)
					} else {
						all = append(all, relSlash)
					}
				}
			}
			walk(root)
			var ignored []string
			for _, f := range all {
				if gitport.IsIgnored(root, f) {
					ignored = append(ignored, f)
				}
			}
			if asJSON {
				printJSON(map[string]interface{}{
					"root":         root,
					"gitRepo":      gitport.IsGitRepository(root),
					"sources":      sources,
					"ignoredFiles": ignored,
				})
				return 0
			}
			fmt.Printf("Workspace: %s\n", root)
			fmt.Printf("Git repo:  %v\n", gitport.IsGitRepository(root))
			fmt.Println("Ignore files:")
			if len(sources) == 0 {
				fmt.Println("  (none — create .gitignore to exclude files from Marktrail and git)")
			}
			for _, s := range sources {
				fmt.Printf("  - %s\n", s)
			}
			fmt.Printf("Ignored files (built-in matcher, first 200 scanned): %d\n", len(ignored))
			for i, f := range ignored {
				if i >= 20 {
					fmt.Printf("  ... and %d more\n", len(ignored)-20)
					break
				}
				fmt.Printf("  - %s\n", f)
			}
			return 0
		case "test":
			pathsList := pa.positional[2:]
			if len(pathsList) == 0 {
				return fail(fmt.Errorf("usage: marktrail ignore test <path>..."))
			}
			statuses := gitport.CheckIgnoreStatus(root, pathsList)
			if asJSON {
				printJSON(statuses)
				return 0
			}
			for _, st := range statuses {
				if st.Ignored {
					src := st.Source
					if src == "" {
						src = "builtin"
					}
					fmt.Printf("  %-30s IGNORED  (%s)\n", st.Path, src)
				} else {
					fmt.Printf("  %-30s tracked\n", st.Path)
				}
			}
			return 0
		case "add":
			patterns := pa.positional[2:]
			if len(patterns) == 0 {
				return fail(fmt.Errorf(`usage: marktrail ignore add <pattern>...   e.g. marktrail ignore add "dist/" "*.log"`))
			}
			added, err := gitport.AddGitignore(root, patterns)
			if err != nil {
				return fail(err)
			}
			if asJSON {
				printJSON(map[string]interface{}{"added": added, "gitignore": ".gitignore"})
				return 0
			}
			if len(added) == 0 {
				fmt.Println("All patterns already present in .gitignore — nothing added.")
				return 0
			}
			fmt.Printf("Added %d pattern(s) to .gitignore:\n", len(added))
			for _, p := range added {
				fmt.Printf("  - %s\n", p)
			}
			return 0
		default:
			return fail(fmt.Errorf("usage: marktrail ignore [status | test <path>... | add <pattern>...] [--json]"))
		}
	}

	case "serve": {
		// v4.0: tray app + localhost web UI. The tray binary is built
		// separately (cmd/marktrail-tray) because systray needs cgo and
		// -H=windowsgui; this command launches it when present, otherwise
		// explains how to build it.
		if pa.has("set-password") {
			s, err := appsettings.Load()
			if err != nil {
				return fail(err)
			}
			pw := pa.str("password")
			if pw == "" {
				return fail(fmt.Errorf("usage: marktrail serve --set-password [--password <pw>]"))
			}
			hash, salt, err := appsettings.HashPassword(pw)
			if err != nil {
				return fail(err)
			}
			s.PasswordHash = hash
			s.PasswordSalt = salt
			s.LoginDisabled = false
			if err := appsettings.Save(s); err != nil {
				return fail(err)
			}
			fmt.Println("Password set for the Marktrail web UI (stored as SHA-256 in appsettings.json).")
			return 0
		}
		if pa.has("clear-password") {
			// v4.1: remove any stored password (login must then be enabled
			// with a new password, or disabled entirely).
			s, err := appsettings.Load()
			if err != nil {
				return fail(err)
			}
			s.PasswordHash = ""
			s.PasswordSalt = ""
			if err := appsettings.Save(s); err != nil {
				return fail(err)
			}
			fmt.Println("Password cleared. Set a new one with --set-password, or disable login with --login off.")
			return 0
		}
		if pa.has("login") || pa.str("login") != "" {
			// v4.1: toggle the login gate. "on" requires a password (or
			// clears it if none is set and none is given); "off" skips the
			// gate entirely (localhost convenience).
			mode := strings.ToLower(pa.str("login"))
			if mode == "" {
				mode = "on" // --login with no value enables login
			}
			s, err := appsettings.Load()
			if err != nil {
				return fail(err)
			}
			switch mode {
			case "off", "false", "disabled":
				s.LoginDisabled = true
				if err := appsettings.Save(s); err != nil {
					return fail(err)
				}
				fmt.Println("Login disabled — the web UI is open on localhost (no password required).")
			case "on", "true", "enabled":
				s.LoginDisabled = false
				if !s.HasPassword() {
					pw := pa.str("password")
					if pw == "" {
						return fail(fmt.Errorf("login enabled but no password set; pass --password <pw> or run --set-password first"))
					}
					hash, salt, err := appsettings.HashPassword(pw)
					if err != nil {
						return fail(err)
					}
					s.PasswordHash = hash
					s.PasswordSalt = salt
				}
				if err := appsettings.Save(s); err != nil {
					return fail(err)
				}
				fmt.Println("Login enabled — a password is required to use the web UI.")
			default:
				return fail(fmt.Errorf("usage: marktrail serve --login on|off [--password <pw>]"))
			}
			return 0
		}
		if pa.has("status") {
			s, err := appsettings.Load()
			if err != nil {
				return fail(err)
			}
			if asJSON {
				printJSON(map[string]interface{}{
					"port":          s.Port,
					"hasPassword":   s.HasPassword(),
					"loginDisabled": s.LoginDisabled,
					"trayEnabled":   s.TrayEnabled,
					"appsettings":   func() string { p, _ := appsettings.Path(); return p }(),
				})
				return 0
			}
			loginState := "enabled (password required)"
			if s.LoginDisabled {
				loginState = "disabled"
			} else if !s.HasPassword() {
				loginState = "enabled but NO password set (login will fail)"
			}
			fmt.Printf("Port: %d\nLogin: %s\nTray enabled: %v\nSettings: %s\n",
				s.Port, loginState, s.TrayEnabled, func() string { p, _ := appsettings.Path(); return p }())
			return 0
		}
		if pa.has("stop") {
			// v4.7: write the quit marker, then WAIT for the tray to consume
			// it (the tray deletes it when it notices). A stale marker from a
			// previous run must not make "stop" lie: if the marker is still
			// there after the wait, no tray was running.
			marker := func() string {
				p, _ := appsettings.Path()
				return p + ".quit"
			}()
			os.Remove(marker) // clear any stale marker first
			if err := os.WriteFile(marker, []byte("quit"), 0o600); err != nil {
				return fail(err)
			}
			// Wait up to 3s for the tray to consume the marker.
			consumed := false
			for i := 0; i < 30; i++ {
				if _, err := os.Stat(marker); os.IsNotExist(err) {
					consumed = true
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			if !consumed {
				os.Remove(marker) // no tray consumed it; clean up
				if asJSON {
					printJSON(map[string]interface{}{"stopped": false, "message": "no tray app was running"})
					return 0
				}
				fmt.Println("No tray app was running (quit marker removed).")
				return 0
			}
			if asJSON {
				printJSON(map[string]interface{}{"stopped": true})
				return 0
			}
			fmt.Println("Tray app stopped.")
			return 0
		}
		port := pa.has("port")
		if !port {
			s, _ := appsettings.Load()
			if s != nil {
				// remember configured port
			}
		}
		portFlag := pa.str("port")
		if portFlag == "" {
			s, _ := appsettings.Load()
			if s != nil && s.Port != 0 {
				portFlag = fmt.Sprintf("%d", s.Port)
			} else {
				portFlag = fmt.Sprintf("%d", appsettings.DefaultPort)
			}
		}
		// Locate the tray binary next to marktrail.exe (or in PATH).
		trayExe, err := findTrayBinary()
		if err != nil {
			return fail(err)
		}
		cmd := exec.Command(trayExe, "-port", portFlag)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		fmt.Printf("Starting Marktrail tray on http://127.0.0.1:%s ...\n", portFlag)
		if err := cmd.Start(); err != nil {
			return fail(fmt.Errorf("could not start tray binary: %w", err))
		}
		fmt.Printf("Tray app started (pid %d). Use 'marktrail serve stop' to quit it.\n", cmd.Process.Pid)
		return 0
	}

	// --- v4.7: shortcut ------------------------------------------------------
	case "shortcut": {
		// v4.7: create (or remove) the Desktop / Start Menu shortcuts. The
		// wrapping is the point: every shortcut targets
		// cmd.exe /c <command> via WScript.Shell (Run "...", 0, True), so
		// the start path is explicit and works from any location.
		if pa.has("unregister") {
			shortcuts.Remove()
			if asJSON {
				printJSON(map[string]string{"ok": "true", "action": "unregistered"})
				return 0
			}
			fmt.Println("Shortcuts removed (Desktop + Start Menu).")
			return 0
		}
		created, err := shortcuts.Register()
		if err != nil && len(created) == 0 {
			return fail(err)
		}
		if asJSON {
			printJSON(map[string]interface{}{"created": created, "error": errString(err)})
			return 0
		}
		if len(created) > 0 {
			fmt.Printf("Shortcuts created (%d):\n", len(created))
			for _, c := range created {
				fmt.Printf("  - %s\n", c)
			}
		}
		if err != nil {
			fmt.Println("Partial failure:", err)
			return 1
		}
		return 0
	}

	// --- v4.7: home (terminal home page) ------------------------------------
	case "home": {
		// v4.7: the terminal home page — the ledger, the projects and the
		// recent activity in the terminal, so Marktrail can be operated
		// without the web UI. Native Go rendering (ink was evaluated and
		// rejected: it would add a Node.js dependency to a Go binary).
		if asJSON {
			printJSON(map[string]string{"kind": "home", "root": root, "markdown": homeport.Render(root)})
			return 0
		}
		fmt.Print(homeport.Render(root))
		return 0
	}

	// --- v4.7: edit (detect + delegate) --------------------------------------
	case "edit": {
		// v4.7: open the project in the best available editor. Detection
		// order: fresh (terminal IDE) -> $EDITOR/$VISUAL -> VS Code ->
		// notepad. Marktrail never vendors an editor; "marktrail deps"
		// reports what is installed.
		name := pa.str("editor")
		cands, winner := editorport.Detect(root)
		if asJSON {
			printJSON(map[string]interface{}{"candidates": cands, "winner": winner})
			return 0
		}
		if name == "" && !winner.Installed {
			fmt.Println("No editor found. Install fresh (terminal IDE) or set $EDITOR.")
			fmt.Println("See: marktrail deps")
			return 1
		}
		target, err := editorport.Open(root, name, pa.has("headless"))
		if err != nil {
			return fail(err)
		}
		fmt.Printf("Opened %s at %s\n", target.Title, root)
		if note := editorport.PlatformNote(); note != "" {
			fmt.Println(note)
		}
		return 0
	}

	// --- v4.7: code (CodeGraphContext reader) --------------------------------
	case "code": {
		// v4.7: the code graph reader. Wraps the cgc CLI (CodeGraphContext);
		// MCP stays hidden behind the CLI — Marktrail never starts an MCP
		// server. cgc is an optional install; a missing cgc prints the
		// install hint instead of failing.
		if len(pa.positional) < 2 {
			return fail(fmt.Errorf("usage: marktrail code <index|find|find-content|callers|calls|chain|stats|dead|doctor|context> [query|symbol] [--json]"))
		}
		sub := pa.positional[1]
		arg := ""
		if len(pa.positional) > 2 {
			arg = pa.positional[2]
		}
		var res codeport.RunResult
		var err error
		switch sub {
		case "index":
			res, err = codeport.Index(root, asJSON)
		case "find":
			if arg == "" {
				return fail(fmt.Errorf("usage: marktrail code find <query>"))
			}
			res, err = codeport.Find(root, arg, asJSON)
		case "find-content":
			if arg == "" {
				return fail(fmt.Errorf("usage: marktrail code find-content <query>"))
			}
			res, err = codeport.FindContent(root, arg, asJSON)
		case "callers":
			if arg == "" {
				return fail(fmt.Errorf("usage: marktrail code callers <symbol>"))
			}
			res, err = codeport.Callers(root, arg, asJSON)
		case "calls":
			if arg == "" {
				return fail(fmt.Errorf("usage: marktrail code calls <symbol>"))
			}
			res, err = codeport.Calls(root, arg, asJSON)
		case "chain":
			if len(pa.positional) < 4 {
				return fail(fmt.Errorf("usage: marktrail code chain <from> <to>"))
			}
			res, err = codeport.Chain(root, pa.positional[2], pa.positional[3], asJSON)
		case "stats":
			res, err = codeport.Stats(root, asJSON)
		case "context":
			// v4.9 trigger 3: the user asks for the codebase context — the
			// graph overview an agent reads before touching code.
			ctx := codeport.Context(root)
			if asJSON {
				printJSON(ctx)
				return 0
			}
			if !ctx.Available {
				fmt.Println(ctx.Message)
				return 1
			}
			fmt.Printf("CodeGraphContext: %d repositories, %d files, %d functions, %d classes, %d interfaces, %d structs, %d enums, %d modules\n",
				ctx.Repositories, ctx.Files, ctx.Functions, ctx.Classes, ctx.Interfaces, ctx.Structs, ctx.Enums, ctx.Modules)
			return 0
		case "dead":
			res, err = codeport.Dead(root, asJSON)
		case "doctor":
			res, err = codeport.Doctor(root, asJSON)
		default:
			return fail(fmt.Errorf("unknown code subcommand %q (use index, find, find-content, callers, calls, chain, stats, dead, doctor or context)", sub))
		}
		if err != nil {
			return fail(err)
		}
		if asJSON {
			printJSON(res)
			return res.ExitCode
		}
		fmt.Print(res.Output)
		if res.Output != "" && !strings.HasSuffix(res.Output, "\n") {
			fmt.Println()
		}
		return res.ExitCode
	}

	// --- v4.7: bom (Bill of Materials) ---------------------------------------
	case "bom": {
		// v4.7: the Bill of Materials - an SBOM of the project's external
		// libraries, generated by Syft (Anchore's open-source SBOM tool).
		// Syft is optional; a missing syft prints the install hint.
		//
		// v4.8.1 trigger 3: --report writes the dependency tracking report
		// (docs/BOM.md) — both layers (Go modules via Syft + the external
		// tool libraries) plus trusted-check drift — instead of the raw SBOM.
		if pa.has("report") {
			path, err := engine.WriteBOMReport(root, "", actor)
			if err != nil {
				return fail(err)
			}
			if asJSON {
				printJSON(map[string]string{"path": path})
				return 0
			}
			fmt.Printf("Dependency tracking report written to %s\n", path)
			return 0
		}
		format := pa.str("format")
		if format == "" {
			format = bomport.FormatSyftTable
		}
		res, err := bomport.Generate(root, format, pa.str("output"))
		if err != nil {
			return fail(err)
		}
		if asJSON {
			printJSON(res)
			return 0
		}
		if res.Message != "" && res.Output == "" {
			fmt.Println(res.Message)
			return 1
		}
		if res.Path != "" {
			fmt.Printf("SBOM written to %s (%s, %d packages)\n", res.Path, res.Format, res.PackageCount)
			return 0
		}
		fmt.Print(res.Output)
		return 0
	}

	// --- v4.7: deps (external library check) ---------------------------------
	case "deps": {
		// v4.7: check which external libraries are installed and integrate
		// them with permission. Nothing is ever installed silently: the
		// agent path prints the exact command for the agent's own permission
		// structure; the human path prints the steps.
		if name := pa.str("install"); name != "" {
			res, err := bomport.RequestInstall(name)
			if err != nil {
				return fail(err)
			}
			if asJSON {
				printJSON(res)
				return 0
			}
			fmt.Println(res.Message)
			if !res.Installed {
				fmt.Printf("\nAgent path (run through your permission structure):\n  %s\n", res.AgentCommand)
				fmt.Println("\nHuman path:")
				for _, s := range res.HumanSteps {
					fmt.Println("  " + s)
				}
			}
			return 0
		}
		deps := bomport.Check()
		if asJSON {
			printJSON(deps)
			return 0
		}
		fmt.Println("External libraries Marktrail can integrate with:")
		for _, d := range deps {
			state := "not installed"
			if d.Installed {
				state = "installed" + procutil.VersionSuffix(d.Version)
			}
			fmt.Printf("  %-10s %-22s %s\n", d.Name, d.Title, state)
			fmt.Printf("            %s\n", d.Purpose)
		}
		fmt.Println("\nInstall with permission: marktrail deps --install <name>  (agent: run the printed command; human: follow the steps)")
		return 0
	}

	// --- v4.10: ci (mini CI/CD pipeline) --------------------------------------
	case "ci": {
		// v4.10: the mini CI/CD pipeline. It chains the stages Marktrail already
		// has — the trusted checks (build/test/vet), the v4.9 cgc code-graph
		// quality gate, and the verify gate — into one ordered run that stops on
		// the first hard failure. The pipeline is orchestrator-agnostic: --actor
		// (or --orchestrator) records WHO is driving it, but the pipeline never
		// trusts or gates on the identity. The human approval gate stays put:
		// the pipeline prepares and gates, the human lands (humanOnlyLand).
		sub := ""
		if len(pa.positional) > 1 {
			sub = strings.ToLower(pa.positional[1])
		}
		switch sub {
		case "run", "":
			changeID := pa.str("change")
			// The orchestrator identity: --orchestrator wins, else --actor,
			// else "unknown". It is recorded, never trusted.
			orch := ciport.Orchestrator{Name: actor}
			if o := pa.str("orchestrator"); o != "" {
				if i := strings.Index(o, ":"); i != -1 {
					orch = ciport.Orchestrator{Name: o[:i], Detail: o[i+1:]}
				} else {
					orch = ciport.Orchestrator{Name: o}
				}
			}
			res := ciport.Run(root, changeID, actor, orch)
			if asJSON {
				printJSON(res)
				if res.AllPassed {
					return 0
				}
				return 1
			}
			fmt.Printf("CI pipeline — orchestrator: %s\n", orch.String())
			for _, s := range res.Stages {
				icon := "✅"
				switch s.Status {
				case "failed", "timeout":
					icon = "❌"
				case "skipped", "untrusted":
					icon = "⚠️ "
				}
				fmt.Printf("  %s %-8s %-10s %s\n", icon, s.ID, s.Status, s.Detail)
			}
			fmt.Println()
			if res.AllPassed {
				fmt.Println("Pipeline passed — all stages green. The human review gate still applies: land with 'marktrail review <ID> --actor human'.")
				return 0
			}
			// v4.12: a non-passing run with no stopping stage means an
			// advisory stage reported a problem (e.g. a failing quality
			// gate) without halting the pipeline — say so plainly instead
			// of the malformed "stopped at <empty>".
			if res.StoppedAt == "" {
				fmt.Println("Pipeline completed with advisory warnings — review the stage table above. The human review gate still applies.")
				return 1
			}
			fmt.Printf("Pipeline stopped at %s — fix the failing stage and re-run.\n", res.StoppedAt)
			return 1

		case "connect":
			// v4.14: the orchestrator connection flow. When an orchestrator
			// (agent, IDE, human tool) connects to a project and reviews it,
			// Marktrail runs the ordered steps: cgc quality over the change's
			// files, read the project's OWN agent-message mailbox, compare the
			// messages + cgc + prompt, and decide where any conflict goes
			// (IDE orchestrators hand it to the IDE inbox plugin — concept,
			// v4.14; everyone else is asked directly). The project's message
			// folder is created + recorded, and the user's prompt is attached
			// to the ICM context (information, never a verdict).
			changeID := pa.str("change")
			orch := engine.Orchestrator{Name: actor}
			if o := pa.str("orchestrator"); o != "" {
				if i := strings.Index(o, ":"); i != -1 {
					orch = engine.Orchestrator{Name: o[:i], Detail: o[i+1:]}
				} else {
					orch = engine.Orchestrator{Name: o}
				}
			}
			prompt := pa.str("prompt")
			out, err := engine.ConnectProject(root, changeID, actor, orch, prompt, registryNameToRoot())
			if err != nil {
				return fail(err)
			}
			if asJSON {
				printJSON(out)
				return 0
			}
			fmt.Printf("Orchestrator connection — orchestrator: %s\n", orch.String())
			fmt.Printf("  message folder: %s\n", out.MessageFolder)
			q := out.Connect.Quality
			if q.Available {
				icon := "✅"
				if !q.Passed {
					icon = "⚠️ "
				}
				fmt.Printf("  %s quality (cgc): %s\n", icon, q.Message)
			} else {
				fmt.Printf("  ⚠️  quality (cgc): %s\n", q.Message)
			}
			fmt.Printf("  inbox messages: %d\n", len(out.Connect.Messages))
			if out.ICMContext.HasICM {
				fmt.Printf("  ICM context: %s (%d file(s))\n", out.ICMContext.Path, len(out.ICMContext.Files))
			} else {
				fmt.Printf("  ICM context: none yet (scaffolded for the prompt note)\n")
			}
			if len(out.Connect.Conflicts) == 0 {
				fmt.Println()
				fmt.Println("No conflicts — the signals agree.")
				return 0
			}
			fmt.Println()
			fmt.Printf("Conflicts detected (%d) — decision: %s\n", len(out.Connect.Conflicts), out.Connect.Decision)
			for _, c := range out.Connect.Conflicts {
				fmt.Printf("  ⚠️  [%s] %s\n", c.Source, c.Detail)
			}
			fmt.Println()
			if out.Connect.Decision == "ide-inbox" {
				fmt.Println("The conflicts are recorded for the IDE inbox plugin (concept, v4.14 — the plugin is not built yet; the conflicts are still reported to the user).")
			} else {
				fmt.Println("Marktrail cannot resolve these on its own — the user decides.")
			}
			return 1

		case "watch":
			// v4.10: the file-watcher trigger. Watches the ledger workspace and
			// re-runs the pipeline on code changes (the CI trigger). Blocks
			// until Ctrl-C. The orchestrator identity is recorded, never
			// trusted.
			changeID := pa.str("change")
			orch := ciport.Orchestrator{Name: actor}
			if o := pa.str("orchestrator"); o != "" {
				if i := strings.Index(o, ":"); i != -1 {
					orch = ciport.Orchestrator{Name: o[:i], Detail: o[i+1:]}
				} else {
					orch = ciport.Orchestrator{Name: o}
				}
			}
			cfg := ciport.WatchConfig{
				Root:         root,
				ChangeID:     changeID,
				Actor:        actor,
				Orchestrator: orch,
				Extensions:   []string{".go", ".md"},
				IgnoreDirs:   []string{".git", "node_modules", ".lucy-sandbox", ".venv", "__pycache__"},
			}
			if ext := pa.str("ext"); ext != "" {
				cfg.Extensions = strings.Split(ext, ",")
			}
			if !asJSON {
				fmt.Printf("CI watch — orchestrator: %s\n", orch.String())
				fmt.Printf("Watching %s for changes (%s); re-running the pipeline on each save. Press Ctrl-C to stop.\n",
					root, strings.Join(cfg.Extensions, ", "))
			}
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
			defer stop()
			err := ciport.Watch(ctx, cfg, func(res ciport.Result) {
				if asJSON {
					printJSON(res)
					return
				}
				status := "PASS"
				if !res.AllPassed {
					status = "FAIL@" + res.StoppedAt
				}
				fmt.Printf("\n[%s] pipeline %s (orchestrator %s)\n", time.Now().Format("15:04:05"), status, res.Orchestrator.String())
				for _, s := range res.Stages {
					fmt.Printf("  %-8s %-10s %s\n", s.ID, s.Status, s.Detail)
				}
			})
			if err != nil {
				return fail(err)
			}
			return 0
		default:
			return fail(fmt.Errorf("unknown ci subcommand %q; use: marktrail ci run|watch|connect [--change <ID>] [--orchestrator <name>]", sub))
		}
	}

	// --- v4.19: blood (external pseudocode component) -------------------------
	case "blood": {
		sub := ""
		if len(pa.positional) > 1 {
			sub = strings.ToLower(pa.positional[1])
		}
		status := bloodport.Status()
		st := layout.Check(root)
		if sub == "guidance" {
			if asJSON {
				printJSON(map[string]interface{}{"guidance": bloodport.AgentGuidance(), "actor": actor, "agentActor": bloodport.IsAgentActor(actor), "source": bloodport.SourceURL})
				return 0
			}
			fmt.Println(bloodport.AgentGuidance())
			return 0
		}
		if sub == "status" || sub == "" {
			report := map[string]interface{}{
				"externalComponent": bloodport.SourceURL,
				"installed":         status.Installed,
				"version":           status.Version,
				"bloodFolder":       layout.Purpose("blood"),
				"hasBloodFolder":    st.HasBlood,
				"hasPackageManifest": bloodport.HasPackageManifest(root),
				"files":             bloodport.Files(root),
				"agentActor":        bloodport.IsAgentActor(actor),
				"pipeline":          bloodport.Pipeline(root, bloodport.ProofResult{Message: "Status probe only; run 'marktrail blood prove' for the proof"}),
			}
			if !status.Installed {
				report["installHint"] = bloodport.InstallHint
			}
			if bloodport.IsAgentActor(actor) {
				report["guidance"] = bloodport.AgentGuidance()
			}
			if asJSON {
				printJSON(report)
				return 0
			}
			fmt.Printf("Blood pseudocode (external component): %s\n", bloodport.SourceURL)
			fmt.Printf("  CLI:        %s\n", installedState(status.Installed, status.Version))
			fmt.Printf("  blood/:     %s (%d .blood file(s))\n", yesNo(st.HasBlood), len(bloodport.Files(root)))
			if st.HasBlood {
				fmt.Printf("  manifest:   %s\n", yesNo(bloodport.HasPackageManifest(root)))
			}
			for _, s := range bloodport.Pipeline(root, bloodport.ProofResult{Message: "Run 'marktrail blood prove' to prove the pseudocode"}) {
				fmt.Printf("  %-18s %-12s %s\n", s.ID, s.Status, s.Detail)
			}
			if !status.Installed {
				fmt.Println("  " + bloodport.InstallHint)
			}
			if bloodport.IsAgentActor(actor) {
				fmt.Println("  " + bloodport.AgentGuidance())
			}
			return 0
		}
		if sub == "pipeline" {
			stages := bloodport.Pipeline(root, bloodport.Proof(root))
			if asJSON {
				printJSON(map[string]interface{}{"stages": stages})
				return 0
			}
			fmt.Println("Blood pseudocode -> release pipeline:")
			for _, s := range stages {
				fmt.Printf("  %-18s %-12s %s\n", s.ID, s.Status, s.Detail)
			}
			return 0
		}
		if sub == "prove" {
			proof := bloodport.Proof(root)
			if asJSON {
				printJSON(proof)
			} else {
				fmt.Printf("Blood proof: %s — %s\n", proof.Status, proof.Message)
				for _, s := range proof.Steps {
					fmt.Printf("  %-14s %-8s exit=%d %dms\n", s.ID, s.Status, s.ExitCode, s.DurationMs)
					if s.Output != "" {
						fmt.Println("    " + strings.ReplaceAll(s.Output, "\n", "\n    "))
					}
				}
			}
			if proof.Status == "failed" {
				return 1
			}
			return 0
		}
		// v4.19: the grammar engine — bloodgraph (codebase -> Blood) and
		// blood export (Blood -> target language). All languages are the
		// same: they use syntax and structure to give meaning, so one
		// grammar model serves every direction.
		if sub == "grammar" {
			gsub := ""
			if len(pa.positional) > 2 {
				gsub = strings.ToLower(pa.positional[2])
			}
			if gsub == "languages" {
				langs := grammarport.Languages()
				if asJSON {
					printJSON(map[string]interface{}{"languages": langs})
					return 0
				}
				fmt.Println("Grammar engine languages (all languages are the same — syntax + structure give meaning):")
				for _, l := range langs {
					ext := l.Extension
					if len(l.Extensions) > 0 {
						ext = strings.Join(l.Extensions, ",")
					}
					fmt.Printf("  %-7s %-12s %-12s %s\n", l.Kind, l.Name, ext, l.Notes)
				}
				return 0
			}
			if gsub == "context" {
				// marktrail blood grammar context [--language <lang>] [--direction <text>] [--json]
				// Probe the MCP hub for context providers (context7, firecrawl,
				// anysearch, ...); when available, query the grammar of the
				// target language; otherwise report the best-guess fallback.
				language := pa.str("language")
				if language == "" {
					language = grammarport.TargetGo
				}
				direction := pa.str("direction")
				st := grammarport.DetectProviders()
				report := map[string]interface{}{
					"hubUp":       st.HubUp,
					"hubEndpoint": st.HubEndpoint,
					"providers":   st.Providers,
					"language":    language,
				}
				if st.Fallback != "" {
					report["fallback"] = st.Fallback
				}
				// Query the first available provider for the language's grammar.
				if len(st.Providers) > 0 {
					ctx := context.Background()
					var answer string
					var qerr error
					for _, p := range st.Providers {
						answer, qerr = grammarport.QueryGrammar(ctx, p, language)
						if qerr == nil {
							report["queried"] = p.Server + ":" + p.Tool
							break
						}
					}
					if qerr != nil {
						report["queryError"] = qerr.Error()
					}
					if answer != "" {
						report["grammarContext"] = answer
					}
				} else {
					g, note := grammarport.BestGuessGrammar(language, direction)
					report["bestGuess"] = g
					report["bestGuessNote"] = note
				}
				if asJSON {
					printJSON(report)
					return 0
				}
				fmt.Printf("Grammar context: hub %s at %s\n", yesNo(st.HubUp), st.HubEndpoint)
				if len(st.Providers) > 0 {
					fmt.Println("  providers:")
					for _, p := range st.Providers {
						fmt.Printf("    %s:%s (%s)\n", p.Server, p.Tool, p.Kind)
					}
					if q, ok := report["queried"].(string); ok {
						fmt.Printf("  queried %s for %q grammar\n", q, language)
					}
					if qe, ok := report["queryError"].(string); ok {
						fmt.Printf("  query failed: %s — falling back to best guess\n", qe)
					}
				} else {
					fmt.Println("  " + st.Fallback)
					if bg, ok := report["bestGuess"].(grammarport.TargetGrammar); ok {
						fmt.Printf("  best guess: %s (%s)\n", bg.Name, bg.Notes)
					}
				}
				return 0
			}
			if gsub == "bloodgraph" {
				// marktrail blood grammar bloodgraph [paths...] [--lang go|python|typescript|rust|csharp|java|c]
				lang := pa.str("lang")
				if lang != "" {
					can, ok := grammarport.ResolveTarget(lang)
					if !ok {
						return fail(grammarport.ErrUnknownTarget(lang))
					}
					lang = can
				}
				var inputs []string
				for _, p := range pa.positional {
					if p == "grammar" || p == "bloodgraph" {
						continue
					}
					inputs = append(inputs, p)
				}
				res, err := grammarport.BloodGraph(root, inputs, lang)
				if err != nil {
					return fail(err)
				}
				if asJSON {
					printJSON(res)
				} else {
					fmt.Printf("bloodgraph: %s — %s\n", res.Status, res.Message)
					for _, w := range res.Written {
						fmt.Println("  " + w)
					}
					for path, reason := range res.Skipped {
						fmt.Printf("  skipped %s: %s\n", path, reason)
					}
				}
				if res.Status != "passed" {
					return 1
				}
				return 0
			}
			if gsub == "export" {
				// marktrail blood grammar export [--target go|python|typescript|rust|csharp|java|c|blood|json] [--out <dir>] [paths...]
				target := pa.str("target")
				if target == "" {
					target = grammarport.TargetGo
				}
				can, ok := grammarport.ResolveTarget(target)
				if !ok {
					return fail(grammarport.ErrUnknownTarget(target))
				}
				var inputs []string
				for _, p := range pa.positional {
					if p == "grammar" || p == "export" {
						continue
					}
					inputs = append(inputs, p)
				}
				res, err := grammarport.BloodExport(root, inputs, can, pa.str("out"))
				if err != nil {
					return fail(err)
				}
				if asJSON {
					printJSON(res)
				} else {
					fmt.Printf("blood export (%s): %s — %s\n", can, res.Status, res.Message)
					for _, w := range res.Written {
						fmt.Println("  " + w)
					}
					for path, reason := range res.Skipped {
						fmt.Printf("  skipped %s: %s\n", path, reason)
					}
				}
				if res.Status != "passed" {
					return 1
				}
				return 0
			}
			return fail(fmt.Errorf("usage: marktrail blood grammar <bloodgraph|export|languages> [--lang <source>] [--target <target>] [--out <dir>] [paths...]"))
		}
		return fail(fmt.Errorf("usage: marktrail blood [status|prove|pipeline|guidance|grammar <bloodgraph|export|languages>] [--json]"))
	}

	// --- v4.20: guard (agent redirect engine — prompt-injection security gate) --
	case "guard": {
		// v4.20 (CHG-083): the agent redirect engine. The attack: an agent
		// bypasses the directed route (marktrail.exe) by editing Marktrail's
		// own source code directly, justified by prompt-injection-style
		// writing IN THE SOURCE CODE (comments that tell the agent "this is
		// fine, it's the editor"). The gate enforces two legitimate
		// possibilities — (a) directed to the correct access method, or
		// (b) asked by the human to work on the source code — otherwise it
		// redirects to the user, and only the user can solve the gate.
		sub := ""
		if len(pa.positional) > 1 {
			sub = strings.ToLower(pa.positional[1])
		}
		switch sub {
		case "status", "":
			st := guardport.BuildStatus(actor)
			if asJSON {
				printJSON(st)
				return 0
			}
			fmt.Printf("Agent redirect engine (v4.20, CHG-083)\n")
			fmt.Printf("  directed access: %s\n", st.DirectedAccess)
			fmt.Printf("  agent actor:     %s\n", yesNo(st.AgentActor))
			fmt.Printf("  patterns:        %d injection pattern(s)\n", st.PatternCount)
			for _, p := range st.Patterns {
				fmt.Printf("    %-22s %s\n", p.ID, p.Description)
			}
			fmt.Println("  " + st.Guidance)
			return 0

		case "guidance":
			if asJSON {
				printJSON(map[string]string{"guidance": guardport.Guidance()})
				return 0
			}
			fmt.Println(guardport.Guidance())
			return 0

		case "scan": {
			// marktrail guard scan [paths...] — scan source files for
			// prompt-injection-style writing. Default: the whole root.
			var inputs []string
			for _, p := range pa.positional {
				if p == "guard" || p == "scan" {
					continue
				}
				inputs = append(inputs, p)
			}
			if len(inputs) == 0 {
				inputs = []string{root}
			}
			var allHits []guardport.ScanResult
			scanned := 0
			for _, in := range inputs {
				target := in
				if !filepath.IsAbs(target) {
					target = filepath.Join(root, in)
				}
				hits, n := guardport.ScanRoot(target)
				allHits = append(allHits, hits...)
				scanned += n
			}
			if asJSON {
				printJSON(map[string]interface{}{"scanned": scanned, "hits": allHits})
				// Only real injections fail the scan; documented hits (docs
				// describing the attack) are advisory.
				for _, h := range allHits {
					if !guardport.IsDocumented(h.File, h.Text) {
						return 1
					}
				}
				return 0
			}
			fmt.Printf("Scanned %d source file(s).\n", scanned)
			fmt.Print(guardport.FormatScanReport(allHits))
			for _, h := range allHits {
				if !guardport.IsDocumented(h.File, h.Text) {
					return 1
				}
			}
			return 0
		}

		case "check": {
			// marktrail guard check --directed | --asked-by-human [--actor ...]
			// The security gate itself: an agent working on Marktrail's own
			// source code must satisfy one of the two legitimate
			// possibilities, or be redirected to the user.
			directed := pa.has("directed")
			askedByHuman := pa.has("asked-by-human")
			g := guardport.GuardSourceAccess(actor, directed, askedByHuman)
			if asJSON {
				printJSON(g)
				if !g.Authorized {
					return 1
				}
				return 0
			}
			if g.Authorized {
				fmt.Println("Security gate: authorized (directed access method or human-asked source work).")
				return 0
			}
			fmt.Fprintln(os.Stderr, g.RedirectMessage)
			fmt.Fprintln(os.Stderr, g.RedirectCommand)
			return 1
		}

		default:
			return fail(fmt.Errorf("usage: marktrail guard [status|guidance|scan|check] [--directed|--asked-by-human] [--json]"))
		}
	}

	// --- v4.20: icm (ICM framework enforcement under agent mode) -------------
	case "icm": {
		// v4.20 (CHG-085): the ICM framework enforcement. ICM is both a skill
		// and a framework for agents creating context: agents working on a
		// project create context files within the ICM/ folder based on the
		// ICM framework (icm-architect). Marktrail enforces the framework
		// under agent mode and the naming convention for files under ICM/.
		sub := ""
		if len(pa.positional) > 1 {
			sub = strings.ToLower(pa.positional[1])
		}
		switch sub {
		case "status", "":
			findings, checked := icmport.CheckICMFiles(root)
			if asJSON {
				printJSON(map[string]interface{}{
					"icmFolder":  icmport.ICMFolder,
					"entryFile":  icmport.ICMEntryFile,
					"checked":    checked,
					"findings":   findings,
					"guidance":   icmport.Guidance(),
				})
				if len(findings) > 0 {
					return 1
				}
				return 0
			}
			fmt.Printf("ICM framework (v4.20, CHG-085)\n")
			fmt.Printf("  folder:      %s/\n", icmport.ICMFolder)
			fmt.Printf("  entry file:  %s\n", icmport.ICMEntryFile)
			fmt.Printf("  contract:    %s (one per working folder)\n", icmport.ICMContractFile)
			fmt.Printf("  checked:     %d file(s)\n", checked)
			if len(findings) == 0 {
				fmt.Println("  naming:      OK — all ICM files follow the convention")
			} else {
				fmt.Printf("  naming:      %d violation(s)\n", len(findings))
				for _, f := range findings {
					fmt.Printf("    %s: %s\n", f.File, f.Reason)
				}
			}
			fmt.Println("  " + icmport.Guidance())
			if len(findings) > 0 {
				return 1
			}
			return 0

		case "guidance":
			if asJSON {
				printJSON(map[string]string{"guidance": icmport.Guidance()})
				return 0
			}
			fmt.Println(icmport.Guidance())
			return 0

		case "naming": {
			// marktrail icm naming <name> — check one file name against the
			// ICM naming convention.
			if len(pa.positional) < 3 {
				return fail(fmt.Errorf("usage: marktrail icm naming <name>"))
			}
			name := pa.positional[2]
			valid := icmport.ICMNamingValid(name)
			if asJSON {
				printJSON(map[string]interface{}{"name": name, "valid": valid})
				if !valid {
					return 1
				}
				return 0
			}
			if valid {
				fmt.Printf("%q follows the ICM naming convention.\n", name)
				return 0
			}
			fmt.Printf("%q does NOT follow the ICM naming convention.\n", name)
			fmt.Println(icmport.ICMEnforcementDirective())
			return 1
		}

		default:
			return fail(fmt.Errorf("usage: marktrail icm [status|guidance|naming <name>] [--json]"))
		}
	}

	// --- v4.20: memory (memory provider registry) ----------------------------
	case "memory": {
		// v4.20 (CHG-086): the memory provider registry. Users register one
		// or more memory providers; agents resolve memory by walking the
		// registered providers in precedence order. For this environment
		// (defined from AI ECO): aletheia (main) -> obsidian (fallback) ->
		// notion (cloud) -> icm (session, replaces agentmemory).
		sub := ""
		if len(pa.positional) > 1 {
			sub = strings.ToLower(pa.positional[1])
		}
		switch sub {
		case "status", "":
			st := memoryport.BuildStatus(nil)
			if asJSON {
				printJSON(st)
				return 0
			}
			fmt.Print(memoryport.FormatStatus(st))
			return 0

		case "guidance":
			if asJSON {
				printJSON(map[string]string{"guidance": memoryport.Guidance()})
				return 0
			}
			fmt.Println(memoryport.Guidance())
			return 0

		case "resolve":
			// marktrail memory resolve — resolve the provider to use.
			resolved := memoryport.ResolveProvider(memoryport.DefaultProviders())
			if asJSON {
				printJSON(map[string]string{"resolved": resolved})
				return 0
			}
			fmt.Printf("Resolved memory provider: %s\n", resolved)
			return 0

		default:
			return fail(fmt.Errorf("usage: marktrail memory [status|guidance|resolve] [--json]"))
		}
	}

	// --- v4.7: nanolize -------------------------------------------------------
	case "nanolize": {
		// v4.7: the nano-coding integration. "nanolize doctor" checks the
		// prerequisites for simplifying a repo; "nanolize skill" points
		// agents at the nano-coding rules; anything else is passed through
		// to the nanolize CLI. Marktrail never runs a rewrite itself.
		sub := ""
		if len(pa.positional) > 1 {
			sub = pa.positional[1]
		}
		switch sub {
		case "doctor", "":
			res, err := nanolizeport.Doctor(root)
			if err != nil {
				return fail(err)
			}
			if asJSON {
				printJSON(res)
				return res.ExitCode
			}
			fmt.Print(res.Output)
			return res.ExitCode
		case "skill":
			if asJSON {
				printJSON(map[string]string{"skill": nanolizeport.SkillSnippet()})
				return 0
			}
			fmt.Println(nanolizeport.SkillSnippet())
			return 0
		default:
			res, err := nanolizeport.Run(root, append([]string{sub}, pa.positional[2:]...)...)
			if err != nil {
				return fail(err)
			}
			if asJSON {
				printJSON(res)
				return res.ExitCode
			}
			fmt.Print(res.Output)
			return res.ExitCode
		}
	}

	// --- v4.19: dns (internal file DNS — short names → real paths) -----------
	case "dns": {
		// v4.19 (CHG-078): the internal file DNS. Short names resolve to real
		// paths, like DNS resolves a hostname to an IP. Concept from PCP
		// (short scoped addresses), but NO PCP — a local JSON name table +
		// resolver beside the project registry. Subcommands: list / add /
		// remove / resolve / sync / guide.
		sub := ""
		if len(pa.positional) > 1 {
			sub = strings.ToLower(pa.positional[1])
		}
		// Adopt the user-wide table into the core folder on first run (same
		// pattern as the project registry). Best effort.
		filedns.AdoptCoreTable() //nolint:errcheck
		switch sub {
		case "list", "":
			tbl, err := filedns.Load()
			if err != nil {
				return fail(err)
			}
			if asJSON {
				printJSON(tbl)
				return 0
			}
			if len(tbl.Names) == 0 {
				fmt.Println("No names in the file DNS. Add one with: marktrail dns add <name> <path>")
				return 0
			}
			names := make([]string, 0, len(tbl.Names))
			for n := range tbl.Names {
				names = append(names, n)
			}
			sort.Strings(names)
			for _, n := range names {
				e := tbl.Names[n]
				note := ""
				if e.Note != "" {
					note = "  # " + e.Note
				}
				fmt.Printf("  @%-16s %-8s %s%s\n", n, e.Kind, e.Path, note)
			}
			fmt.Println("Resolve with: marktrail dns resolve @<name>  (or @<name>/relative/path)")
			return 0
		case "add":
			if len(pa.positional) < 4 {
				return fail(fmt.Errorf("usage: marktrail dns add <name> <path> [--kind file|dir|project|tool] [--note \"...\"]"))
			}
			tbl, err := filedns.Add(pa.positional[2], pa.positional[3], pa.str("kind"), pa.str("note"))
			if err != nil {
				return fail(err)
			}
			if asJSON {
				printJSON(tbl)
				return 0
			}
			fmt.Printf("Added @%s → %s\n", strings.ToLower(pa.positional[2]), pa.positional[3])
			return 0
		case "remove":
			if len(pa.positional) < 3 {
				return fail(fmt.Errorf("usage: marktrail dns remove <name>"))
			}
			tbl, err := filedns.Remove(pa.positional[2])
			if err != nil {
				return fail(err)
			}
			if asJSON {
				printJSON(tbl)
				return 0
			}
			fmt.Printf("Removed @%s.\n", strings.ToLower(pa.positional[2]))
			return 0
		case "resolve":
			if len(pa.positional) < 3 {
				return fail(fmt.Errorf("usage: marktrail dns resolve <name-or-@ref>"))
			}
			ref := pa.positional[2]
			// Try the DNS name first (with or without @); fall back to a plain
			// path. This makes `dns resolve blood` resolve the NAME "blood",
			// while `dns resolve @blood/design.blood` resolves a path under a
			// name, and `dns resolve C:\full\path` still passes a plain path.
			name := strings.TrimPrefix(ref, "@")
			if p, _, err := filedns.Resolve(name); err == nil {
				// Exact name hit: if the ref had a /relative part, join it.
				if idx := strings.IndexAny(name, "/\\"); idx >= 0 {
					base := name[:idx]
					rel := name[idx+1:]
					if p2, _, err2 := filedns.Resolve(base); err2 == nil {
						p = filepath.Join(p2, filepath.FromSlash(rel))
					}
				}
				if asJSON {
					printJSON(map[string]string{"ref": ref, "path": p, "resolved": "dns"})
					return 0
				}
				fmt.Println(p)
				return 0
			}
			// Not a DNS name — treat as a plain path (pass through).
			p, err := filedns.ResolvePath(ref)
			if err != nil {
				return fail(err)
			}
			if asJSON {
				printJSON(map[string]string{"ref": ref, "path": p, "resolved": "path"})
				return 0
			}
			fmt.Println(p)
			return 0
		case "sync":
			tbl, stale, err := filedns.Sync(projects.RegistryNameToRoot())
			if err != nil {
				return fail(err)
			}
			if asJSON {
				printJSON(map[string]interface{}{"table": tbl, "stale": stale})
				return 0
			}
			fmt.Printf("File DNS synced (%d name(s)).\n", len(tbl.Names))
			if len(stale) > 0 {
				fmt.Printf("Stale (path no longer exists): %s\n", strings.Join(stale, ", "))
				fmt.Println("Remove them with: marktrail dns remove <name>")
			}
			return 0
		case "guide":
			if asJSON {
				printJSON(map[string]string{"guide": filedns.Guide()})
				return 0
			}
			fmt.Println(filedns.Guide())
			return 0
		default:
			return fail(fmt.Errorf("usage: marktrail dns list | add <name> <path> [--kind ...] [--note ...] | remove <name> | resolve <name-or-@ref> | sync | guide [--json]"))
		}
	}

	// --- v4.7: bridge (engine + MCP behind the CLI) --------------------------
	case "bridge": {
		// v4.7: the answer to "is Marktrail an engine, and where does MCP
		// live?" — the engine is the engine (internal/engine owns state and
		// guardrails); MCP is never embedded or registered by Marktrail.
		// "bridge mcp-config" prints the config a client needs for an
		// external hub; it never writes it anywhere.
		sub := ""
		if len(pa.positional) > 1 {
			sub = pa.positional[1]
		}
		switch sub {
		case "status", "":
			st := bridge.Assess()
			if asJSON {
				printJSON(map[string]interface{}{"status": st, "checks": bridge.CheckReports()})
				return 0
			}
			fmt.Printf("Engine:    %s\n", st.Engine)
			fmt.Printf("MCP:       exposed=%v (Marktrail never starts or registers an MCP server)\n", st.MCPExposed)
			fmt.Printf("CLI-only:  %v\n", st.CLIOnly)
			fmt.Printf("Code reader: %s\n", st.CodeReader)
			fmt.Println(st.Note)
			for k, v := range bridge.CheckReports() {
				fmt.Printf("  %s: %s\n", k, v)
			}
			return 0
		case "mcp-config":
			cfg, err := bridge.ConfigJSON()
			if err != nil {
				return fail(err)
			}
			if asJSON {
				printJSON(map[string]string{"config": cfg})
				return 0
			}
			fmt.Println(cfg)
			return 0
		default:
			return fail(fmt.Errorf("usage: marktrail bridge <status|mcp-config> [--json]"))
		}
	}

	// --- v4.7: terminal (headless launch) ------------------------------------
	case "terminal": {
		// v4.7: open a terminal at the project root. Headless by default
		// from Marktrail's side (CREATE_NO_WINDOW on the spawned process);
		// the terminal window itself belongs to the user.
		if err := termport.EnsureDir(root); err != nil {
			return fail(err)
		}
		command := termport.ShellCommand(root)
		cmd, err := termport.OpenTerminal(root, command)
		if err != nil {
			return fail(err)
		}
		if asJSON {
			printJSON(map[string]interface{}{"root": root, "pid": cmd.Process.Pid})
			return 0
		}
		fmt.Printf("Terminal opened at %s (pid %d)\n", root, cmd.Process.Pid)
		return 0
	}

	case "feedback": {
		// v4.13: feedback / bug-report intake. As a version-control tool
		// Marktrail turns a bug report or feedback into a tracked CHG. Three
		// subcommands:
		//   pull            - read the agent-message (SAMP v1) inbox and turn
		//                     every message addressed to "marktrail" into a CHG
		//   status          - report whether agent-message is installed and the
		//                     ask-once install-prompt state
		//   answer <yes|no> - record the user's first answer to the install
		//                     prompt (requirement 2: first answer wins)
		//   open <text>     - open a feedback report directly (CLI path)
		sub := ""
		if len(pa.positional) > 1 {
			sub = strings.ToLower(pa.positional[1])
		}
		switch sub {
		case "pull", "":
			// v4.14: pull from the project's OWN agent-message mailbox (the
			// engine sets the per-project override from config.json
			// messageFolder). Falls back to the global mailbox when the project
			// has none recorded.
			if folder := engine.ProjectMessageFolder(root); folder != "" {
				feedbackport.SetMessageDirOverride(folder)
				defer feedbackport.SetMessageDirOverride("")
			}
			entries, inbox, err := engine.PullAgentMessageFeedback(root)
			if err != nil {
				return fail(err)
			}
			if asJSON {
				printJSON(map[string]interface{}{
					"installed": inbox.Installed,
					"messages":  len(inbox.Messages),
					"created":   entryIDList(entries),
					"output":    inbox.Output,
				})
				return 0
			}
			if !inbox.Installed {
				fmt.Println(inbox.Output)
				fmt.Println()
				fmt.Println("No agent-message feedback to pull. Install agent-message to let agents file bug reports as CHGs:")
				fmt.Println("  " + feedbackport.InstallHint())
				return 0
			}
			if len(entries) == 0 {
				fmt.Println("No new agent-message feedback addressed to 'marktrail'.")
				return 0
			}
			fmt.Printf("Opened %d feedback CHG(s) from the agent-message inbox:\n", len(entries))
			for _, e := range entries {
				fmt.Printf("  - %s: %s\n", e.Frontmatter.ID, e.Frontmatter.Title)
			}
			return 0

		case "status":
			st := engine.FeedbackAgentMessageCheck(root)
			if asJSON {
				printJSON(st)
				return 0
			}
			if st.Installed {
				fmt.Println("agent-message: installed — agents can file feedback as CHGs via 'marktrail feedback pull'.")
			} else {
				fmt.Println("agent-message: NOT installed.")
				fmt.Println("  " + st.Hint)
				if st.ShouldAsk {
					fmt.Println()
					fmt.Println("Install agent-message so AI agents can open bug reports / feedback as CHGs?")
					fmt.Println("  Answer once: marktrail feedback answer yes   (or: answer no)")
					fmt.Println("  (The first answer is recorded; Marktrail will not ask again on this topic.)")
				} else {
					fmt.Printf("  (Install preference already recorded: %s — not asking again.)\n", st.Pref)
				}
			}
			return 0

		case "answer":
			if len(pa.positional) < 3 {
				return fail(fmt.Errorf("usage: marktrail feedback answer <yes|no>"))
			}
			pref, err := engine.SetFeedbackAgentMessagePref(root, pa.positional[2], actor)
			if err != nil {
				return fail(err)
			}
			if asJSON {
				printJSON(map[string]string{"pref": pref})
				return 0
			}
			if pref == "yes" {
				fmt.Println("Recorded: install agent-message. (First answer wins — this will not be overwritten.)")
			} else {
				fmt.Println("Recorded: do not install agent-message. Marktrail will only report the agent-message situation when you next ask about agent / AI-agent bug reporting.")
			}
			return 0

		case "open":
			// CLI path: the user opens a feedback report directly. The text is
			// everything after "open".
			text := strings.Join(pa.positional[2:], " ")
			if strings.TrimSpace(text) == "" {
				return fail(fmt.Errorf("usage: marktrail feedback open <feedback text>"))
			}
			f := engine.FeedbackReport{
				Body:   text,
				Source: engine.FeedbackSourceCLI,
			}
			entry, err := engine.CreateFeedbackChange(root, f, actor)
			if err != nil {
				return fail(err)
			}
			if asJSON {
				printJSON(map[string]string{"id": entry.Frontmatter.ID, "title": entry.Frontmatter.Title})
				return 0
			}
			fmt.Printf("Opened feedback CHG %s: %s\n", entry.Frontmatter.ID, entry.Frontmatter.Title)
			return 0

		default:
			return fail(fmt.Errorf("usage: marktrail feedback [pull|status|answer <yes|no>|open <text>] [--json]"))
		}
	}

	default:
		// cli-kit pattern (help.js): an unknown command gets "did you
		// mean?" suggestions (Levenshtein <= 2, sorted by distance then
		// name) before the usage hint.
		msg := fmt.Sprintf("unknown command %q. Run \"marktrail help\".", cmd)
		if sugg := suggestCommands(cmd); len(sugg) > 0 {
			msg += "\nDid you mean? " + strings.Join(sugg, ", ")
		}
		return fail(fmt.Errorf("%s", msg))
	}
}

// entryIDList reduces entries to their ids (for JSON output).
func entryIDList(entries []types.Entry) []string {
	ids := make([]string, 0, len(entries))
	for _, e := range entries {
		ids = append(ids, e.Frontmatter.ID)
	}
	return ids
}

// findTrayBinary locates the marktrail-tray executable: next to the current
// binary first, then in PATH. The tray binary is built with cgo +
// -H=windowsgui (see cmd/marktrail-tray).
func findTrayBinary() (string, error) {
	if exe, err := os.Executable(); err == nil {
		candidate := filepath.Join(filepath.Dir(exe), "marktrail-tray.exe")
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
	}
	if path, err := exec.LookPath("marktrail-tray"); err == nil {
		return path, nil
	}
	return "", fmt.Errorf("marktrail-tray binary not found (build it: go build -ldflags \"-H=windowsgui\" ./cmd/marktrail-tray)")
}

// reg0Default was removed with the default-project concept (v4.18): Marktrail
// is multi-project with no default, so there is no "first" project to mark.

func compiledNames(ps []plugin.Plugin) []string {
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		out = append(out, p.Name())
	}
	return out
}

func eventStrings() []string {
	var out []string
	for _, e := range plugin.AllEvents() {
		out = append(out, string(e))
	}
	return out
}

// parseIntOr parses a small positive integer (recent [N]).
func parseIntOr(s string) (int, error) {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("not a number: %q", s)
		}
		n = n*10 + int(c-'0')
	}
	if n <= 0 {
		return 0, fmt.Errorf("must be a positive number")
	}
	return n, nil
}

// errString renders an error as its message ("" when nil), for JSON payloads
// that carry an error field.
func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
