// Package engine mirrors server/ledger/engine.ts, extended for Marktrail v3
// with repair (broken linkage detection + fixes) and migration. The ledger
// layout, file formats and guardrails stay byte-compatible with the
// production TypeScript implementation.
package engine

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"marktrail/internal/bloodport"
	"marktrail/internal/bomport"
	"marktrail/internal/codeport"
	"marktrail/internal/guide"
	"marktrail/internal/gitport"
	"marktrail/internal/guardport"
	"marktrail/internal/hookport"
	"marktrail/internal/layout"
	"marktrail/internal/markdown"
	"marktrail/internal/paths"
	"marktrail/internal/plugin"
	"marktrail/internal/trustport"
	"marktrail/internal/types"
)

// Version stamps written into config.json by v3.
const (
	FormatVersion   = 1
	MarktrailVersion = "4.20.0"
)

func defaultConfig(projectName string) types.Config {
	return types.Config{
		Version:       FormatVersion,
		ProjectName:   projectName,
		HumanOnlyLand: true,
		AutoUpdateMap: true,
		UIGateMode:    types.UIGateDisable,
		Checks:        []types.TrustedCheckConfig{},
		Hooks: types.HookTargetConfig{
			ObsidianExportEnabled: true,
			ObsidianExportDir:     ".changes/exports/obsidian",
			AletheiaJsonlEnabled:  true,
			AletheiaJsonlPath:     ".changes/exports/aletheia-memory.jsonl",
			CustomHookEnabled:     false,
			CustomHookCommand:     "",
			CustomHookTrusted:     false,
			TriggerOnSubmit:       true,
			TriggerOnLand:         true,
		},
	}
}

func readConfig(root string) types.Config {
	cfgPath := paths.ConfigPath(root)
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return defaultConfig(filepath.Base(root))
	}
	var cfg types.Config
	if json.Unmarshal(data, &cfg) != nil {
		return defaultConfig(filepath.Base(root))
	}
	if cfg.Version == 0 {
		cfg.Version = FormatVersion
	}
	if cfg.Checks == nil {
		cfg.Checks = []types.TrustedCheckConfig{}
	}
	// v4.8: backfill the UI gate mode for ledgers written before the field
	// existed. Empty or unknown normalizes to "disable" so the v4.7 workflow
	// is preserved until the user opts into enforcement.
	cfg.UIGateMode = types.NormalizeUIGateMode(cfg.UIGateMode)
	return cfg
}

// ReadConfigForCI exposes the ledger config to the v4.10 CI pipeline (ciport)
// without exporting the private readConfig. It returns the same config the
// verify gate uses, so the pipeline runs exactly the trusted checks the ledger
// is configured with.
func ReadConfigForCI(root string) types.Config {
	return readConfig(root)
}

// EntryFilesForCI returns the file paths an entry touched, for the v4.10 CI
// pipeline's code-graph quality stage. It returns an empty slice (and no error)
// when the entry is missing, so the pipeline can still run the standalone
// checks. Used by ciport to point the cgc check at the change's files.
func EntryFilesForCI(root, changeID string) ([]string, error) {
	ef, err := findEntryFile(root, changeID)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, ft := range ef.Entry.Frontmatter.FilesTouched {
		files = append(files, ft.Path)
	}
	return files, nil
}

// WriteConfigForCI persists a config for the v4.10 CI pipeline tests and any
// external orchestrator that needs to set up trusted checks. It wraps the
// private writeConfig so ciport tests can configure a ledger without exporting
// the internal writer.
func WriteConfigForCI(root string, cfg types.Config) error {
	return writeConfig(root, cfg)
}

func writeConfig(root string, cfg types.Config) error {
	if err := os.MkdirAll(paths.ChangesDir(root), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(paths.ConfigPath(root), append(b, '\n'), 0o644)
}

func appendEvent(root string, eventType string, changeID *string, actor, summary string, meta map[string]interface{}) {
	evt := types.Event{
		ID:        paths.NewEventID(),
		Timestamp: time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
		Type:      eventType,
		ChangeID:  changeID,
		Actor:     actor,
		Summary:   summary,
		Meta:      meta,
	}
	eventsPath := paths.EventsPath(root)
	os.MkdirAll(filepath.Dir(eventsPath), 0o755)
	b, _ := json.Marshal(evt)
	f, err := os.OpenFile(eventsPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	fmt.Fprintf(f, "%s\n", b)
	f.Close()
}

// AppendLedgerEvent records an event in events.jsonl from outside the
// engine.
func AppendLedgerEvent(root, eventType string, changeID *string, actor, summary string, meta map[string]interface{}) {
	appendEvent(root, eventType, changeID, actor, summary, meta)
}

// dispatchPlugins fires the v3.2 plugin system at a lifecycle moment: the
// compiled-in plugins (Go interface) and any script plugins found in
// .changes/plugins/. Results are recorded as "plugin" events; a plugin
// failure never aborts the caller's operation (guardrails untouched).
func dispatchPlugins(root string, ev plugin.Event, changeID, actor string, extra map[string]interface{}) {
	ctx := plugin.Context{Event: ev, Root: root, ChangeID: changeID, Actor: actor, Extra: extra}
	for _, log := range plugin.Dispatch(ctx) {
		appendEvent(root, "plugin", nil, actor, log, nil)
	}
	for _, log := range plugin.RunScripts(root, ctx) {
		appendEvent(root, "plugin", nil, actor, log, nil)
	}
}

// ReadEvents mirrors readEvents (newest first).
func ReadEvents(root string, limit int) []types.Event {
	data, err := os.ReadFile(paths.EventsPath(root))
	if err != nil {
		return nil
	}
	var all []types.Event
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var evt types.Event
		if json.Unmarshal([]byte(line), &evt) == nil {
			all = append(all, evt)
		}
	}
	if limit > 0 && len(all) > limit {
		all = all[len(all)-limit:]
	}
	for i, j := 0, len(all)-1; i < j; i, j = i+1, j-1 {
		all[i], all[j] = all[j], all[i]
	}
	return all
}

// ReadEntries mirrors readEntries: parses every entry, sorted by updated_at desc.
func ReadEntries(root string) []types.Entry {
	dir := paths.EntriesDir(root)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".md") {
			names = append(names, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))

	var entries []types.Entry
	for _, name := range names {
		full, err := paths.ResolveInsideDir(dir, name)
		if err != nil {
			continue
		}
		raw, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		entry, err := markdown.ParseChangeMarkdown(string(raw), name)
		if err != nil {
			continue // malformed entries surfaced by doctor
		}
		entries = append(entries, entry)
	}
	markdown.SortEntriesByUpdatedDesc(entries)
	return entries
}

type entryFile struct {
	FileName string
	FullPath string
	Entry    types.Entry
}

func findEntryFile(root, changeID string) (entryFile, error) {
	var ef entryFile
	id, err := paths.SanitizeChangeId(changeID)
	if err != nil {
		return ef, err
	}
	dir := paths.EntriesDir(root)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return ef, fmt.Errorf("change %s not found (ledger not initialized)", id)
	}
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), id+"-") && strings.HasSuffix(e.Name(), ".md") {
			ef.FileName = e.Name()
			break
		}
	}
	if ef.FileName == "" {
		return ef, fmt.Errorf("change %s not found", id)
	}
	ef.FullPath, err = paths.ResolveInsideDir(dir, ef.FileName)
	if err != nil {
		return ef, err
	}
	raw, err := os.ReadFile(ef.FullPath)
	if err != nil {
		return ef, err
	}
	ef.Entry, err = markdown.ParseChangeMarkdown(string(raw), ef.FileName)
	return ef, err
}

func nextChangeID(root string) string {
	dir := paths.EntriesDir(root)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return "CHG-001"
	}
	maxNum := 0
	re := regexp.MustCompile(`^CHG-(\d+)`)
	for _, e := range ents {
		if m := re.FindStringSubmatch(e.Name()); m != nil {
			n := 0
			fmt.Sscanf(m[1], "%d", &n)
			if n > maxNum {
				maxNum = n
			}
		}
	}
	return fmt.Sprintf("CHG-%03d", maxNum+1)
}

// BuildCodebaseMap mirrors buildCodebaseMap.
func BuildCodebaseMap(entries []types.Entry) []types.CodebaseMapEntry {
	type acc struct {
		entry types.CodebaseMapEntry
		order int
	}
	byPath := map[string]*acc{}
	var order []string

	chronological := append([]types.Entry(nil), entries...)
	sort.SliceStable(chronological, func(i, j int) bool {
		return chronological[i].Frontmatter.UpdatedAt < chronological[j].Frontmatter.UpdatedAt
	})

	for _, entry := range chronological {
		for _, file := range entry.Frontmatter.FilesTouched {
			a, exists := byPath[file.Path]
			if !exists {
				a = &acc{order: len(order)}
				byPath[file.Path] = a
				order = append(order, file.Path)
			}
			a.entry = types.CodebaseMapEntry{
				Path:         file.Path,
				LastChangeID: entry.Frontmatter.ID,
				LastSHA:      entry.Frontmatter.HeadSHA,
				ChangeCount:  a.entry.ChangeCount + 1,
				LastUpdated:  entry.Frontmatter.UpdatedAt,
				LastStatus:   entry.Frontmatter.Status,
			}
		}
	}

	var out []types.CodebaseMapEntry
	for _, p := range order {
		out = append(out, byPath[p].entry)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].LastUpdated > out[j].LastUpdated
	})
	return out
}

func writeCodebaseMap(root string, entries []types.Entry) error {
	mapEntries := BuildCodebaseMap(entries)
	md := markdown.RenderCodebaseMapMarkdown(mapEntries, time.Now().UTC().Format("2006-01-02T15:04:05.000Z"))
	if err := os.MkdirAll(paths.ChangesDir(root), 0o755); err != nil {
		return err
	}
	return os.WriteFile(paths.MapPath(root), []byte(md), 0o644)
}

// EnsureInitialized reports whether .changes/ + config.json exist.
func EnsureInitialized(root string) bool {
	_, err1 := os.Stat(paths.ChangesDir(root))
	_, err2 := os.Stat(paths.ConfigPath(root))
	return err1 == nil && err2 == nil
}

// InitResult mirrors initLedger's return.
type InitResult struct {
	Initialized  bool     `json:"initialized"`
	CreatedFiles []string `json:"createdFiles"`
	DryRun       bool     `json:"dryRun"`
}

// ProjectRef is one registered project, used by the v4.9 "start --project
// all" cgc trigger. The engine defines the shape so it does not need to
// import the projects package (which imports the engine).
type ProjectRef struct {
	Name string
	Root string
}

// InitLedger mirrors initLedger. The v3 default config has empty checks
// (no applet-specific npm commands) and no seed entry when entries already
// exist; a fresh ledger still seeds CHG-001 for compatibility with v1.
func InitLedger(root, projectName, actor string, dryRun bool) (InitResult, error) {
	var res InitResult
	// v3.2: whether this call creates a brand-new ledger (vs re-initializing an
	// existing one). Only a fresh init fires the init plugin event.
	freshInit := !EnsureInitialized(root)
	if dryRun {
		return InitResult{
			Initialized: EnsureInitialized(root),
			CreatedFiles: []string{
				".changes/config.json", ".changes/events.jsonl",
				".changes/MAP.md", ".changes/AGENTS_SNIPPET.md", ".changes/entries/",
			},
			DryRun: true,
		}, nil
	}

	err := paths.WithLedgerLock(root, func() error {
		os.MkdirAll(paths.ChangesDir(root), 0o755)
		os.MkdirAll(paths.EntriesDir(root), 0o755)

		projName := projectName
		if projName == "" {
			projName = filepath.Base(root)
			if projName == "" || projName == "." {
				projName = "Workspace"
			}
		}
		if _, err := os.Stat(paths.ConfigPath(root)); os.IsNotExist(err) {
			if err := writeConfig(root, defaultConfig(projName)); err != nil {
				return err
			}
			res.CreatedFiles = append(res.CreatedFiles, ".changes/config.json")
		}

		if _, err := os.Stat(paths.EventsPath(root)); os.IsNotExist(err) {
			os.WriteFile(paths.EventsPath(root), nil, 0o644)
			res.CreatedFiles = append(res.CreatedFiles, ".changes/events.jsonl")
			appendEvent(root, "initialized", nil, actorOr(actor), fmt.Sprintf("Initialized Marktrail ledger in %s (v%s)", projName, MarktrailVersion), nil)
		}

		snippetPath := filepath.Join(paths.ChangesDir(root), "AGENTS_SNIPPET.md")
		os.WriteFile(snippetPath, []byte(guide.AgentSnippetMarkdown(projName)), 0o644)
		res.CreatedFiles = append(res.CreatedFiles, ".changes/AGENTS_SNIPPET.md")

		entries := ReadEntries(root)
		if len(entries) == 0 {
			workspaceFiles := gitport.ListWorkspaceFiles(root, 40)
			var filtered []string
			for _, f := range workspaceFiles {
				if strings.HasPrefix(f, "src/") || f == "package.json" || f == "index.html" {
					filtered = append(filtered, f)
				}
			}
			git := gitport.GetGitStatusInfo(root)
			now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
			id := "CHG-001"
			slug := "initialize-markline-ledger"
			var files []types.FileTouch
			for _, p := range filtered {
				if len(files) >= 8 {
					break
				}
				files = append(files, types.FileTouch{Path: p, Status: "modified", Insertions: 1})
			}
			fm := types.Frontmatter{
				ID: id, Slug: slug,
				Title:     "Initialize Markline Markdown change ledger",
				Status:    types.StatusActive,
				Actor:     actorOr(actor),
				Branch:    git.Branch,
				BaseSHA:   git.HeadSHA,
				HeadSHA:   git.HeadSHA,
				CreatedAt: now, UpdatedAt: now,
				FilesTouched: files,
				Checks:       []types.CheckResult{},
				MemoryRefs:   []string{"[[Architecture/Change-Ledger]]"},
				Tags:         []string{"bootstrap", "ledger"},
			}
			fileName := id + "-" + slug + ".md"
			md := markdown.RenderChangeMarkdown(fm,
				"Bootstrap the solo Markdown change ledger (.changes/) to track file changes, trusted check proofs, and Obsidian/Aletheia handoffs cleanly in Git.",
				"Trust verification commands in Trust & Doctor before running automated checks.")
			full, _ := paths.ResolveInsideDir(paths.EntriesDir(root), fileName)
			if err := os.WriteFile(full, []byte(md), 0o644); err != nil {
				return err
			}
			res.CreatedFiles = append(res.CreatedFiles, ".changes/entries/"+fileName)
			appendEvent(root, "created", &id, fm.Actor, "Created "+id+": "+fm.Title, nil)
		}

		if err := writeCodebaseMap(root, ReadEntries(root)); err != nil {
			return err
		}
		res.CreatedFiles = append(res.CreatedFiles, ".changes/MAP.md")
		res.Initialized = true

		// v3.2: fire the plugin system at the init lifecycle moment (only on
		// a fresh init, not on every re-init of an existing ledger).
		if freshInit {
			dispatchPlugins(root, plugin.EventInit, "", actorOr(actor), map[string]interface{}{"project": projName})
		}
		return nil
	})
	if err != nil {
		return res, err
	}
	// v4.8.1 trigger 1: a fresh ledger writes its dependency tracking report
	// (docs/BOM.md). Best effort — a failure here never blocks the init.
	if freshInit {
		name := projectName
		if name == "" {
			name = filepath.Base(root)
		}
		if _, err := WriteBOMReport(root, name, actorOr(actor)); err == nil {
			res.CreatedFiles = append(res.CreatedFiles, "docs/BOM.md")
		}
	}
	return res, nil
}

// WriteBOMReport generates the dependency tracking report (docs/BOM.md) for
// root. It is the single implementation behind the three v4.8.1 triggers:
// ledger init, a major-version reach, and an explicit user request
// ("marktrail bom --report").
//
// The report has two layers: the project's Go module dependencies (cataloged
// by Syft, when installed) and the external tool libraries Marktrail
// integrates with (cgc, nanolize, syft, fresh — probed on PATH). It also
// flags any trusted check whose command hash no longer matches the stored
// trust (supply-chain drift).
//
// Best effort: a missing Syft degrades the Go-module layer to an install
// hint instead of failing, so the report is always written. Returns the path
// written.
func WriteBOMReport(root, projectName, actor string) (string, error) {
	cfg := readConfig(root)
	if projectName == "" {
		projectName = cfg.ProjectName
	}

	in := bomport.BomReportInput{
		ProjectName: projectName,
		Version:     MarktrailVersion,
		GoVersion:   goVersion(),
	}

	// Layer 1: the Syft SBOM (machine JSON), when syft is installed.
	// v4.12: in test mode (MARKTRAIL_TEST_NO_CGC=1) the slow external probes
	// are skipped — the BOM report is best-effort and the test suite does not
	// need the Syft catalog or the PATH probe (cgc --version alone costs 4-5s
	// of uv/Python cold start, which dominated the suite runtime).
	if !bomport.TestMode() {
		in.Tools = bomport.Check()
		if sbom, err := bomport.Generate(root, bomport.FormatJSON, ""); err == nil && sbom.Output != "" {
			in.SBOMJSON = sbom.Output
		}
	}

	// Layer 3: trusted-check drift — compare each trusted check's command
	// hash against the stored trust.
	in.TrustedDrift = trustedDriftChecks(root, cfg)

	return bomport.WriteReport(root, in)
}

// goVersion returns the Go toolchain version the engine was built with
// (runtime.Version(), e.g. "go1.27.5"), or "" when unavailable.
func goVersion() string {
	return runtime.Version()
}

// majorVersion parses the major component of a "x.y.z" version string.
// Returns 0 when the string has no parsable major.
func majorVersion(v string) int {
	v = strings.TrimPrefix(v, "v")
	dot := strings.Index(v, ".")
	if dot <= 0 {
		return 0
	}
	n := 0
	for _, r := range v[:dot] {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
}

// SyncBOMReportForVersion is v4.8.1 trigger 2: when the running binary's
// major version is newer than the one the ledger last recorded, regenerate
// the dependency tracking report (docs/BOM.md) and stamp the new major. It
// is a no-op when the major has not changed or the ledger is not initialized.
// Returns true when the report was regenerated.
//
// v4.9 extension: the report is a deployment-package artifact, so it must
// list the version Marktrail was deployed with. When the report exists but
// does not list the running version (or is missing entirely), it is
// regenerated here too.
func SyncBOMReportForVersion(root, actor string) (bool, error) {
	if !EnsureInitialized(root) {
		return false, nil
	}
	major := majorVersion(MarktrailVersion)
	if major == 0 {
		return false, nil
	}
	cfg := readConfig(root)
	if cfg.BOMReportedMajor == major {
		// Same major: still check the report lists the deployed version.
		if !reportListsVersion(root) {
			if _, err := WriteBOMReport(root, cfg.ProjectName, actorOr(actor)); err != nil {
				return false, err
			}
			appendEvent(root, "bom_report", nil, actorOr(actor),
				fmt.Sprintf("Regenerated docs/BOM.md - it did not list the deployed version (Marktrail %s)", MarktrailVersion), nil)
			return true, nil
		}
		return false, nil
	}
	if _, err := WriteBOMReport(root, cfg.ProjectName, actorOr(actor)); err != nil {
		return false, err
	}
	cfg.BOMReportedMajor = major
	if err := writeConfig(root, cfg); err != nil {
		return false, err
	}
	appendEvent(root, "bom_report", nil, actorOr(actor),
		fmt.Sprintf("Regenerated docs/BOM.md for major version %d (Marktrail %s)", major, MarktrailVersion), nil)
	return true, nil
}

// reportListsVersion reports whether docs/BOM.md exists and lists the
// currently deployed Marktrail version in its header. A missing report, an
// unreadable one, or one stamped with another version all return false.
func reportListsVersion(root string) bool {
	data, err := os.ReadFile(bomport.ReportPath(root))
	if err != nil {
		return false
	}
	return strings.Contains(string(data), "Marktrail "+MarktrailVersion)
}

// trustedDriftChecks returns the IDs of trusted checks whose command no
// longer matches the stored hash (the command was edited after trust was
// granted). Untrusted checks and checks without a stored hash are skipped.
func trustedDriftChecks(root string, cfg types.Config) []string {
	var drift []string
	for _, c := range cfg.Checks {
		if !c.Trusted || c.TrustedHash == nil {
			continue
		}
		if trustport.HashCommand(c.Command) != *c.TrustedHash {
			drift = append(drift, c.ID)
		}
	}
	return drift
}

func actorOr(a string) string {
	if types.ValidActor(a) {
		return a
	}
	// v4.19: empty or unknown actor must never silently claim the human
	// identity (that would bypass human-only gates like drop and recover).
	return types.ActorAgent
}

func strPtr(s string) *string { return &s }

// filePathsOf extracts the path list of a diff result (for the folder tree).
func filePathsOf(files []types.FileTouch) []string {
	out := make([]string, 0, len(files))
	for _, f := range files {
		out = append(out, f.Path)
	}
	return out
}

// StartChange mirrors startChange.
// StartChange opens a new active change entry. projectScope controls the
// v4.9 cgc trigger: "" reads the resolved root project only, a project name
// reads that project only (pointed — cgc sees just that project, not every
// folder in the graph database), and "all" covers every registered project.
// allProjects, when non-nil, resolves the registered project roots for the
// "all" scope (the CLI passes the registry; the engine must not import the
// projects package — it would create an import cycle).
func StartChange(root, title, actor, intent string, memoryRefs, tags []string, createWorktree bool, projectScope string, allProjects func() []ProjectRef) (types.Entry, error) {
	var out types.Entry
	if !EnsureInitialized(root) {
		if _, err := InitLedger(root, "", actor, false); err != nil {
			return out, err
		}
	}
	// v4.9 trigger 1: the cgc code-context read runs BEFORE the ledger lock is
	// taken. Indexing/stats can take ~15-20s on a cold graph; holding the lock
	// across it would block every other ledger operation and make `start` look
	// hung. The read is best effort and never fails the start.
	codeContext := codeContextNote(root, projectScope, allProjects)
	err := paths.WithLedgerLock(root, func() error {
		title = strings.TrimSpace(title)
		if title == "" {
			return fmt.Errorf("change title is required")
		}
		id := nextChangeID(root)
		slug := paths.Slugify(title)
		actor = actorOr(actor)
		git := gitport.GetGitStatusInfo(root)
		wt := gitport.AttachBranchOrWorktree(root, id, slug, createWorktree)
		diff := gitport.CollectWorkspaceDiff(root, git.HeadSHA, nil)
		now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")

		fm := types.Frontmatter{
			ID: id, Slug: slug, Title: title,
			Status:   types.StatusActive,
			Actor:    actor,
			Branch:   wt.Branch,
			Worktree: wt.Worktree,
			BaseSHA:  git.HeadSHA,
			HeadSHA:  diff.HeadSHA,
			CreatedAt: now, UpdatedAt: now,
			FilesTouched: diff.Files,
			Checks:       []types.CheckResult{},
			MemoryRefs:   cleanList(memoryRefs),
			Tags:         cleanList(tags),
		}
		if fm.FilesTouched == nil {
			fm.FilesTouched = []types.FileTouch{}
		}

		fileName := id + "-" + slug + ".md"
		intentText := strings.TrimSpace(intent)
		if intentText == "" {
			intentText = "Implement " + title
		}
		// v4.9 trigger 1: the cgc code-context note was computed before the
		// lock (see codeContextNote) so the slow index/stats read never holds
		// the ledger lock. Best effort - an unavailable cgc just skips it.
		reviewNotes := wt.Note
		if codeContext != "" {
			reviewNotes += "\n\n" + codeContext
		}
		md := markdown.RenderChangeMarkdown(fm, intentText, reviewNotes)

		full, err := paths.ResolveInsideDir(paths.EntriesDir(root), fileName)
		if err != nil {
			return err
		}
		if err := os.WriteFile(full, []byte(md), 0o644); err != nil {
			return err
		}

		if err := gitport.WriteBaseline(root, id); err != nil {
			return err
		}

		meta := map[string]interface{}{"worktree": wt.Worktree}
		appendEvent(root, "created", &id, actor, fmt.Sprintf("Started %s (%s) on %s", id, title, wt.Branch), meta)

		cfg := readConfig(root)
		if cfg.AutoUpdateMap {
			writeCodebaseMap(root, ReadEntries(root))
		}

		// v3.2: fire the plugin system at the start lifecycle moment.
		dispatchPlugins(root, plugin.EventStart, id, actor, map[string]interface{}{"title": title})

		parsed, err := markdown.ParseChangeMarkdown(md, fileName)
		out = parsed
		return err
	})
	return out, err
}

// LogLayoutAdvisoryChange logs missing recommended folders as a CHG (advisory
// only, no hard gate). Agents should create the missing folders; the CHG intent
// explains the purpose of each. Dedupe: if an open layout-advisory CHG already
// exists, no new CHG is created.
func LogLayoutAdvisoryChange(root, actor string) (*types.Entry, bool, error) {
	st := layout.Check(root)
	if st.OK || !EnsureInitialized(root) {
		return nil, false, nil
	}
	for _, e := range ReadEntries(root) {
		if e.Frontmatter.Status == types.StatusLanded || e.Frontmatter.Status == types.StatusDiscarded {
			continue
		}
		for _, tag := range e.Frontmatter.Tags {
			if tag == "layout-advisory" {
				cp := e
				return &cp, false, nil
			}
		}
	}
	missing := append([]string{}, st.Missing...)
	title := "Create recommended project folders (" + strings.Join(missing, ", ") + ")"
	intent := st.AdvisoryMessage()
	entry, err := StartChange(root, title, actor, intent, nil, []string{"layout-advisory", "layout"}, false, "", nil)
	if err != nil {
		return nil, false, err
	}
	return &entry, true, nil
}

// codeContextNote runs the v4.9 cgc code-context trigger and returns the
// review-note text ("" when cgc is unavailable or the read times out). It is
// called BEFORE the ledger lock so the slow index/stats read never blocks
// other ledger operations. projectScope: "" = resolved root, a name = that
// project, "all" = every registered project (via allProjects).
func codeContextNote(root, projectScope string, allProjects func() []ProjectRef) string {
	// Bound the whole trigger so a slow or hung cgc can never stall `start`
	// (the v4.9 "hung on exit" report). On timeout the note is skipped and the
	// start proceeds - the code graph is advisory, never a hard dependency.
	done := make(chan string, 1)
	go func() {
		var note string
		if strings.EqualFold(projectScope, "all") && allProjects != nil {
			var lines []string
			for _, p := range allProjects() {
				if ps := codeport.RefreshProject(root, p.Root, p.Name); ps.Available {
					lines = append(lines, fmt.Sprintf("%s: %d files, %d functions, %d classes, %d imported modules",
						p.Name, ps.Files, ps.Functions, ps.Classes, ps.ImportedModules))
				}
			}
			if len(lines) > 0 {
				note = "Code context at start (CodeGraphContext, all projects):\n" + strings.Join(lines, "\n")
			}
		} else if ps := codeport.RefreshProject(root, root, projectScope); ps.Available {
			note = fmt.Sprintf("Code context at start (CodeGraphContext, refreshed): %d files, %d functions, %d classes, %d imported modules.",
				ps.Files, ps.Functions, ps.Classes, ps.ImportedModules)
		}
		done <- note
	}()
	select {
	case note := <-done:
		return note
	case <-time.After(codeContextTimeout):
		return ""
	}
}

// codeContextTimeout bounds the v4.9 cgc trigger inside `start`. A cold cgc
// index can take ~15-20s; anything past this is treated as unavailable so the
// start never hangs on exit.
const codeContextTimeout = 45 * time.Second

func cleanList(in []string) []string {
	var out []string
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// SyncChange mirrors syncChange.
func SyncChange(root, id, actor string) (types.Entry, error) {
	var out types.Entry
	err := paths.WithLedgerLock(root, func() error {
		ef, err := findEntryFile(root, id)
		if err != nil {
			return err
		}
		if err := ensureNotDiscarded(ef.Entry.Frontmatter); err != nil {
			return err
		}
		scanRoot := root
		if ef.Entry.Frontmatter.Worktree != nil {
			wtRoot, werr := paths.ResolveInsideDir(root, *ef.Entry.Frontmatter.Worktree)
			if werr == nil {
				if _, serr := os.Stat(wtRoot); serr == nil {
					scanRoot = wtRoot
				}
			}
		}
		diff := gitport.CollectChangeDiff(scanRoot, ef.Entry.Frontmatter.ID, ef.Entry.Frontmatter.BaseSHA, ef.Entry.Frontmatter.FilesTouched)

		fm := ef.Entry.Frontmatter
		fm.Branch = diff.Branch
		fm.HeadSHA = diff.HeadSHA
		fm.FilesTouched = diff.Files
		fm.UpdatedAt = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")

		md := markdown.RenderChangeMarkdown(fm, ef.Entry.Intent, ef.Entry.ReviewNotes)
		if err := os.WriteFile(ef.FullPath, []byte(md), 0o644); err != nil {
			return err
		}
		appendEvent(root, "synced", &fm.ID, actorOr(actor),
			fmt.Sprintf("Synced %d file(s) for %s at %s", len(diff.Files), fm.ID, diff.HeadSHA), nil)

		cfg := readConfig(root)
		if cfg.AutoUpdateMap {
			writeCodebaseMap(root, ReadEntries(root))
		}

		// v3.2: fire the plugin system at the sync lifecycle moment.
		dispatchPlugins(root, plugin.EventSync, fm.ID, actorOr(actor), map[string]interface{}{"files": len(diff.Files)})

		out, err = markdown.ParseChangeMarkdown(md, ef.FileName)
		return err
	})
	return out, err
}

// GateModel is the v4.20 gate revision (CHG-081), mirroring blood/design.blood:
//
//   * HARD gate — sits between For Review (submitted) and Approved (landed):
//     only a human may cross it (humanOnlyLand), and only from submitted.
//     The old v4.7-era gate sat at Checked -> Submitted; the revision moves
//     it down one step so review and landing share the same boundary.
//   * SOFT gates — for agent actors from In Progress (active/verified) until
//     approved/landed: never block, always direct. Each step the agent takes
//     tells it to check its work on that section before moving forward.
//
// The engine is the single owner of these decisions (same pattern as
// types.IsAgent): the CLI and the Blood design both follow it.
const (
	// HardGateFrom is the status an entry must be in to cross the hard gate.
	HardGateFrom = types.StatusSubmitted
	// HardGateTo is the status the hard gate leads to.
	HardGateTo = types.StatusLanded
)

// SoftGateDirectives maps an on-disk status to the self-check directive an
// agent must follow at that step. "" = no directive (human, landed, dropped).
func SoftGateDirectives(status string) map[string]string {
	return map[string]string{
		types.StatusActive:    "check your work on the intent & scope of this change before moving forward",
		types.StatusVerified:  "check your work on the diff summary and verification proofs before moving forward",
		types.StatusSubmitted: "check your work on the review notes before moving forward; the entry is For Review — only the human may approve (land) it",
	}
}

// SoftGateActive reports whether the agent soft gate is active for an
// actor/status pair: true for agents from In Progress (active or verified)
// until approved/landed. Humans are never soft-gated.
func SoftGateActive(actor, status string) bool {
	if !types.IsAgent(actor) {
		return false
	}
	switch status {
	case types.StatusActive, types.StatusVerified, types.StatusSubmitted:
		return true
	}
	return false
}

// SoftGateDirective returns the self-check directive the CLI prints for an
// agent actor at this step ("", for humans and terminal statuses).
func SoftGateDirective(actor, status string) string {
	if !SoftGateActive(actor, status) {
		return ""
	}
	if d := SoftGateDirectives(status)[status]; d != "" {
		return "Soft gate: before moving forward, " + d + "."
	}
	return ""
}

// HardGatePassed reports whether an actor may cross the hard gate from the
// given status: human only, and only from For Review (submitted).
func HardGatePassed(actor, status string) bool {
	return actor == types.ActorHuman && status == HardGateFrom
}

// VerifyResult mirrors verifyChange's return.
// VerifyResult mirrors verifyChange's return.
type VerifyResult struct {
	Entry     types.Entry          `json:"entry"`
	Results   []types.CheckResult  `json:"results"`
	AllPassed bool                 `json:"allPassed"`
	// CodeCheck is the v4.9 post-change code-graph check (CodeGraphContext).
	// It is advisory: Available=false when cgc is missing, and a non-passing
	// check never blocks AllPassed (the trusted checks remain the authority).
	CodeCheck codeport.VerifyChangeResult `json:"codeCheck"`
	// BloodProof is the v4.19 Blood pseudocode proof (blood check + blood test
	// in blood/), recorded as the "blood-proof" check result below.
	BloodProof bloodport.ProofResult `json:"bloodProof"`
}

// VerifyChange mirrors verifyChange.
func VerifyChange(root, id, actor string, checkIDs []string) (VerifyResult, error) {
	var out VerifyResult
	// Phase 1 (locked): read the entry, run the trusted checks, collect the
	// touched-file list. The trusted checks are the authority and run here.
	var results []types.CheckResult
	var files []string
	var bloodRequired bool
	var ef entryFile
	err := paths.WithLedgerLock(root, func() error {
		var err error
		ef, err = findEntryFile(root, id)
		if err != nil {
			return err
		}
		if err := ensureNotDiscarded(ef.Entry.Frontmatter); err != nil {
			return err
		}
		cfg := readConfig(root)
		bloodRequired = cfg.BloodProofRequired
		selected := cfg.Checks
		if len(checkIDs) > 0 {
			want := map[string]bool{}
			for _, c := range checkIDs {
				want[c] = true
			}
			selected = nil
			for _, c := range cfg.Checks {
				if want[c.ID] {
					selected = append(selected, c)
				}
			}
		}
		for _, check := range selected {
			results = append(results, trustport.ExecuteTrustedCheck(root, check))
		}
		for _, ft := range ef.Entry.Frontmatter.FilesTouched {
			files = append(files, ft.Path)
		}
		return nil
	})
	if err != nil {
		return out, err
	}

	// Phase 2 (UNLOCKED): the v4.9 code-graph check and the v4.19 Blood
	// pseudocode proof. Both shell out and can be slow, so they run outside
	// the ledger lock and under timeouts.
	codeCheck := runCodeCheckWithTimeout(root, files)
	bp := bloodport.Proof(root)
	out.BloodProof = bp
	bloodStatus := bp.Status
	if bloodStatus == "skipped" && bloodRequired {
		bloodStatus = "failed"
	}
	bloodMessage := bp.Message
	if bloodStatus == "skipped" && bloodport.IsAgentActor(actor) {
		bloodMessage += " " + bloodport.AgentGuidance()
	}
	results = append(results, types.CheckResult{
		ID:      "blood-proof",
		Name:    "Blood pseudocode proof (blood check + blood test)",
		Command: "blood check + blood test",
		Status:  bloodStatus,
		Output:  bloodMessage,
		RanAt:   time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
	})

	// v4.20 (CHG-083): the agent redirect engine scan. Advisory: it reports
	// prompt-injection-style writing found in the source code, but never
	// blocks the run check (the trusted checks remain the authority). Real
	// injections are reported; documented hits (docs describing the attack)
	// are advisory only.
	guardHits, _ := guardport.ScanRoot(root)
	var realHits int
	for _, h := range guardHits {
		if !guardport.IsDocumented(h.File, h.Text) {
			realHits++
		}
	}
	guardStatus := "passed"
	guardMessage := guardport.FormatScanReport(guardHits)
	if realHits > 0 {
		guardStatus = "warning"
	}
	results = append(results, types.CheckResult{
		ID:      "guard-scan",
		Name:    "Agent redirect engine scan (prompt-injection writing)",
		Command: "marktrail guard scan",
		Status:  guardStatus,
		Output:  guardMessage,
		RanAt:   time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
	})

	// Phase 3 (locked): write the results back.
	//
	// allPassed semantics (v4.14 fix): TRUE only when at least one check ran
	// AND every check passed. No checks configured cannot pass (there is
	// nothing proving the change); one failed check fails the whole set.
	// The individual outcomes stay in VerifyResult.Results (id + status +
	// output per check), so a failing run can always report WHAT failed.
	err = paths.WithLedgerLock(root, func() error {
		allPassed := len(results) > 0
		var failedIDs []string
		for _, r := range results {
			// v4.19: an advisory-skipped Blood proof (tool or blood/ absent)
			// does not fail the run check; an actual failed proof does.
			if r.ID == "blood-proof" && r.Status == "skipped" {
				continue
			}
			if r.Status != "passed" {
				allPassed = false
				failedIDs = append(failedIDs, r.ID+"="+r.Status)
			}
		}

		nextStatus := ef.Entry.Frontmatter.Status
		if allPassed && nextStatus != types.StatusLanded {
			nextStatus = types.StatusVerified
		}

		fm := ef.Entry.Frontmatter
		fm.Status = nextStatus
		fm.Checks = results
		fm.UpdatedAt = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")

		md := markdown.RenderChangeMarkdown(fm, ef.Entry.Intent, ef.Entry.ReviewNotes)
		if err := os.WriteFile(ef.FullPath, []byte(md), 0o644); err != nil {
			return err
		}
		passed, untrusted := 0, 0
		for _, r := range results {
			if r.Status == "passed" {
				passed++
			}
			if r.Status == "untrusted" {
				untrusted++
			}
		}
		appendEvent(root, "verified", &fm.ID, actorOr(actor),
			fmt.Sprintf("Ran %d check(s) on %s: %d passed, %d untrusted%s", len(results), fm.ID, passed, untrusted, failedSuffix(allPassed, failedIDs)), nil)
		if codeCheck.Available {
			appendEvent(root, "code_checked", &fm.ID, actorOr(actor), codeCheck.Message, nil)
		}
		if bp.Status != "skipped" || bloodRequired {
			appendEvent(root, "blood_proof", &fm.ID, actorOr(actor), bloodMessage, nil)
		}

		// v3.2: fire the plugin system at the verify lifecycle moment.
		dispatchPlugins(root, plugin.EventVerify, fm.ID, actorOr(actor), map[string]interface{}{
			"checks": len(results), "passed": passed, "untrusted": untrusted, "allPassed": allPassed,
		})

		entry, perr := markdown.ParseChangeMarkdown(md, ef.FileName)
		out = VerifyResult{Entry: entry, Results: results, AllPassed: allPassed, CodeCheck: codeCheck, BloodProof: bp}
		return perr
	})
	return out, err
}

// failedSuffix renders the per-check failure list for the verified event
// message, so a failing run reports WHAT failed individually (e.g.
// " — failed: build=timeout, vet=failed"). Returns "" when all checks passed.
func failedSuffix(allPassed bool, failedIDs []string) string {
	if allPassed || len(failedIDs) == 0 {
		return ""
	}
	return " — failed: " + strings.Join(failedIDs, ", ")
}

// runCodeCheckWithTimeout runs the v4.9 code-graph check under a timeout so a
// slow or hung cgc can never stall the verify (the v4.9 "hung on exit"
// report). On timeout the check is reported as skipped.
func runCodeCheckWithTimeout(root string, files []string) codeport.VerifyChangeResult {
	done := make(chan codeport.VerifyChangeResult, 1)
	go func() {
		done <- codeport.VerifyChange(root, files)
	}()
	select {
	case res := <-done:
		return res
	case <-time.After(codeCheckTimeout):
		return codeport.VerifyChangeResult{
			Available: true,
			Passed:    false,
			Message:   "code-graph check timed out - skipped (the trusted checks remain the authority)",
		}
	}
}

// codeCheckTimeout bounds the v4.9 code-graph check inside verify.
const codeCheckTimeout = 60 * time.Second

// SubmitResult mirrors submitChange's return.
type SubmitResult struct {
	Entry types.Entry                `json:"entry"`
	Hooks []types.HookDispatchRecord `json:"hooks"`
}

// ensureNotDiscarded refuses lifecycle work on a discarded CHG: a dropped
// decision was never completed and will not be implemented.
func ensureNotDiscarded(fm types.Frontmatter) error {
	if fm.Status == types.StatusDiscarded {
		return fmt.Errorf("%s is discarded (decision dropped; never completed, will not be implemented)", fm.ID)
	}
	return nil
}

// chgIDRe matches a CHG lifecycle entry. Discard and recover apply only to
// CHG items (v4.19).
var chgIDRe = regexp.MustCompile(`^CHG-\d+$`)

func ensureCHGID(id string) error {
	if !chgIDRe.MatchString(strings.ToUpper(strings.TrimSpace(id))) {
		return fmt.Errorf("%s is not a CHG item (discard and recover apply only to CHG entries)", id)
	}
	return nil
}

// SubmitChange mirrors submitChange.
func SubmitChange(root, id, actor string) (SubmitResult, error) {
	var out SubmitResult
	err := paths.WithLedgerLock(root, func() error {
		ef, err := findEntryFile(root, id)
		if err != nil {
			return err
		}
		cfg := readConfig(root)

		if err := ensureNotDiscarded(ef.Entry.Frontmatter); err != nil {
			return err
		}
		if ef.Entry.Frontmatter.Status == types.StatusLanded {
			return fmt.Errorf("%s is already landed", ef.Entry.Frontmatter.ID)
		}

		if cfg.RequireChecksForSubmit {
			for _, req := range cfg.Checks {
				if !req.RequiredForSubmit {
					continue
				}
				found := false
				for _, c := range ef.Entry.Frontmatter.Checks {
					if c.ID == req.ID && c.Status == "passed" {
						found = true
						break
					}
				}
				if !found {
					return fmt.Errorf("required check %q must pass before submitting %s", req.Name, ef.Entry.Frontmatter.ID)
				}
			}
		}

		fm := ef.Entry.Frontmatter
		fm.Status = types.StatusSubmitted
		fm.UpdatedAt = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")

		md := markdown.RenderChangeMarkdown(fm, ef.Entry.Intent, ef.Entry.ReviewNotes)
		if err := os.WriteFile(ef.FullPath, []byte(md), 0o644); err != nil {
			return err
		}
		updated, err := markdown.ParseChangeMarkdown(md, ef.FileName)
		if err != nil {
			return err
		}

		appendEvent(root, "submitted", &fm.ID, actorOr(actor), "Submitted "+fm.ID+" for review/landing", nil)

		hooks := hookport.DispatchLifecycleHooks(root, cfg.Hooks, updated, "on_submit")
		for _, h := range hooks {
			appendEvent(root, "hook_dispatched", &fm.ID, actorOr(actor),
				fmt.Sprintf("%s (%s): %s", h.Target, h.Status, h.Detail), nil)
		}

		// v3.2: fire the plugin system at the submit lifecycle moment.
		dispatchPlugins(root, plugin.EventSubmit, fm.ID, actorOr(actor), map[string]interface{}{"hooks": len(hooks)})

		out = SubmitResult{Entry: updated, Hooks: hooks}
		return nil
	})
	return out, err
}

// LandResult mirrors landChange's return.
type LandResult struct {
	Entry types.Entry                `json:"entry"`
	Hooks []types.HookDispatchRecord `json:"hooks"`
}

// LandChange mirrors landChange, including the humanOnlyLand guardrail.
func LandChange(root, id, actor string) (LandResult, error) {
	var out LandResult
	err := paths.WithLedgerLock(root, func() error {
		cfg := readConfig(root)
		actor = actorOr(actor)
		// v4.20 (CHG-081): the hard gate sits between For Review (submitted)
		// and Approved (landed). Only a human may cross it. The status check
		// is intentionally loose (the engine never required submit-before-land
		// before v4.20 either): the boundary is the human approval, not the
		// prior status. What changed is WHERE the gate is named in the model —
		// it moved from Checked down to the For Review -> Approved edge.
		if cfg.HumanOnlyLand && actor != types.ActorHuman {
			return fmt.Errorf("guardrail blocked landing: humanOnlyLand is enabled — the hard gate sits between For Review and Approved. Only the human developer can land changes")
		}

		ef, err := findEntryFile(root, id)
		if err != nil {
			return err
		}
		if err := ensureNotDiscarded(ef.Entry.Frontmatter); err != nil {
			return err
		}
		now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
		diff := gitport.CollectChangeDiff(root, ef.Entry.Frontmatter.ID, ef.Entry.Frontmatter.BaseSHA, ef.Entry.Frontmatter.FilesTouched)
		gitport.CleanupWorktree(root, ef.Entry.Frontmatter.Worktree)

		fm := ef.Entry.Frontmatter
		fm.Status = types.StatusLanded
		fm.HeadSHA = diff.HeadSHA
		fm.FilesTouched = diff.Files
		fm.Worktree = nil
		fm.UpdatedAt = now
		fm.LandedAt = &now

		// v3.1: record the folder breakdown (ASCII tree) of the landed
		// change in the review notes, so a landed entry shows where the
		// change touched the tree. Any previously recorded breakdown is
		// stripped first so re-lands replace the tree instead of stacking
		// duplicate sections.
		reviewNotes := markdown.StripFolderBreakdown(ef.Entry.ReviewNotes)
		if tree := markdown.RenderFolderTree(filePathsOf(diff.Files)); tree != "" {
			reviewNotes = strings.TrimRight(reviewNotes, "\n") +
				"\n\n## Folder Breakdown\n\n```\n" + tree + "\n```\n"
		}

		md := markdown.RenderChangeMarkdown(fm, ef.Entry.Intent, reviewNotes)
		if err := os.WriteFile(ef.FullPath, []byte(md), 0o644); err != nil {
			return err
		}
		updated, err := markdown.ParseChangeMarkdown(md, ef.FileName)
		if err != nil {
			return err
		}

		appendEvent(root, "landed", &fm.ID, actor, "Landed "+fm.ID+" at "+fm.HeadSHA, nil)
		if cfg.AutoUpdateMap {
			writeCodebaseMap(root, ReadEntries(root))
		}

		hooks := hookport.DispatchLifecycleHooks(root, cfg.Hooks, updated, "on_land")
		for _, h := range hooks {
			appendEvent(root, "hook_dispatched", &fm.ID, actor,
				fmt.Sprintf("%s (%s): %s", h.Target, h.Status, h.Detail), nil)
		}

		// v3.2: fire the plugin system at the land lifecycle moment.
		dispatchPlugins(root, plugin.EventLand, fm.ID, actor, map[string]interface{}{"hooks": len(hooks)})

		out = LandResult{Entry: updated, Hooks: hooks}
		return nil
	})
	return out, err
}

// ReopenChange mirrors reopenChange.
func ReopenChange(root, id, actor string) (types.Entry, error) {
	var out types.Entry
	err := paths.WithLedgerLock(root, func() error {
		ef, err := findEntryFile(root, id)
		if err != nil {
			return err
		}
		if err := ensureNotDiscarded(ef.Entry.Frontmatter); err != nil {
			return err
		}
		fm := ef.Entry.Frontmatter
		fm.Status = types.StatusActive
		fm.LandedAt = nil
		fm.UpdatedAt = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")

		md := markdown.RenderChangeMarkdown(fm, ef.Entry.Intent, ef.Entry.ReviewNotes)
		if err := os.WriteFile(ef.FullPath, []byte(md), 0o644); err != nil {
			return err
		}
		appendEvent(root, "reopened", &fm.ID, actorOr(actor), "Reopened "+fm.ID+" to active", nil)

		// v3.2: fire the plugin system at the reopen lifecycle moment.
		dispatchPlugins(root, plugin.EventReopen, fm.ID, actorOr(actor), nil)

		out, err = markdown.ParseChangeMarkdown(md, ef.FileName)
		return err
	})
	return out, err
}

// DropChange marks a CHG's decision as discarded. The entry stays in the
// ledger under status "discarded" with landed_at cleared: a permanent record
// that the change was never completed and will not be implemented. Landed and
// already-discarded entries are refused. This is a hard-gated human-only
// action (v4.19): agents get a warning that only the user should discard a
// decision; the CLI adds its own soft confirmation gate on top.
func DropChange(root, id, actor string) (types.Entry, error) {
	if err := ensureCHGID(id); err != nil {
		return types.Entry{}, err
	}
	if actorOr(actor) != types.ActorHuman {
		return types.Entry{}, fmt.Errorf(
			"guardrail blocked discard: this action should only be done by the user (human). "+
				"Autonomous agents must not discard decisions; ask the user to run: marktrail drop %s --actor human", id)
	}
	var out types.Entry
	err := paths.WithLedgerLock(root, func() error {
		ef, err := findEntryFile(root, id)
		if err != nil {
			return err
		}
		fm := ef.Entry.Frontmatter
		if fm.Status == types.StatusDiscarded {
			return fmt.Errorf("%s is already discarded", fm.ID)
		}
		if fm.Status == types.StatusLanded {
			return fmt.Errorf("cannot drop %s: already landed", fm.ID)
		}
		now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
		fm.Status = types.StatusDiscarded
		fm.LandedAt = nil
		fm.UpdatedAt = now

		note := "## Drop note\n\nDecision discarded — never completed, will not be implemented."
		reviewNotes := ef.Entry.ReviewNotes
		if !strings.Contains(reviewNotes, note) {
			reviewNotes = strings.TrimRight(reviewNotes, "\n") + "\n\n" + note + "\n"
		}
		md := markdown.RenderChangeMarkdown(fm, ef.Entry.Intent, reviewNotes)
		if err := os.WriteFile(ef.FullPath, []byte(md), 0o644); err != nil {
			return err
		}
		appendEvent(root, "dropped", &fm.ID, actorOr(actor),
			"Dropped "+fm.ID+" (decision discarded; never completed, will not be implemented)", nil)

		out, err = markdown.ParseChangeMarkdown(md, ef.FileName)
		return err
	})
	return out, err
}

// RecoverChange restores a discarded CHG like "restore from the recycle bin":
// status returns to active, landed_at stays cleared, the drop note is removed,
// and a "recovered" event is recorded. This is a hard-gated human-only action —
// agents and every other actor are refused with a warning aimed primarily at
// autonomous agents, and only discarded CHG entries can be recovered.
func RecoverChange(root, id, actor string) (types.Entry, error) {
	if err := ensureCHGID(id); err != nil {
		return types.Entry{}, err
	}
	if actorOr(actor) != types.ActorHuman {
		return types.Entry{}, fmt.Errorf(
			"guardrail blocked recover: this action should only be done by the user (human). "+
				"Autonomous agents must not restore discarded decisions; ask the user to run: marktrail recover %s --actor human", id)
	}
	// v4.19 (CHG-077): a permanently folded project can never be recovered —
	// its files were copied into the survivor's folded/ folder and the
	// leftovers deleted. Only a plain archive stays recoverable.
	if into, folded := IsProjectFolded(root); folded {
		return types.Entry{}, fmt.Errorf(
			"cannot recover %s: this project was permanently folded into %q — "+
				"a fold is permanent and even recover cannot bring it back", id, into)
	}
	var out types.Entry
	err := paths.WithLedgerLock(root, func() error {
		ef, err := findEntryFile(root, id)
		if err != nil {
			return err
		}
		fm := ef.Entry.Frontmatter
		if fm.Status != types.StatusDiscarded {
			return fmt.Errorf("cannot recover %s: only discarded CHGs can be recovered (current status: %s)", fm.ID, fm.Status)
		}
		fm.Status = types.StatusActive
		fm.LandedAt = nil
		fm.UpdatedAt = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")

		reviewNotes := markdown.StripDropNote(ef.Entry.ReviewNotes)
		md := markdown.RenderChangeMarkdown(fm, ef.Entry.Intent, reviewNotes)
		if err := os.WriteFile(ef.FullPath, []byte(md), 0o644); err != nil {
			return err
		}
		appendEvent(root, "recovered", &fm.ID, types.ActorHuman,
			"Recovered "+fm.ID+" from discarded (restored by human)", nil)

		out, err = markdown.ParseChangeMarkdown(md, ef.FileName)
		return err
	})
	return out, err
}

// TrustCheck mirrors trustCheck (human-only).
func TrustCheck(root, checkID string, trusted bool, actor string) (types.Config, error) {
	if actorOr(actor) != types.ActorHuman {
		return types.Config{}, fmt.Errorf("guardrail blocked trust change: only a human developer can grant or revoke command trust")
	}
	var out types.Config
	err := paths.WithLedgerLock(root, func() error {
		cfg := readConfig(root)
		var target *types.TrustedCheckConfig
		for i := range cfg.Checks {
			if cfg.Checks[i].ID == checkID {
				target = &cfg.Checks[i]
				break
			}
		}
		if target == nil {
			return fmt.Errorf("check %q not found", checkID)
		}
		target.Trusted = trusted
		if trusted {
			h := trustport.HashCommand(target.Command)
			target.TrustedHash = &h
			now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
			target.TrustedAt = &now
		} else {
			target.TrustedHash = nil
			target.TrustedAt = nil
		}
		if err := writeConfig(root, cfg); err != nil {
			return err
		}
		verb := "Revoked"
		evtType := "untrusted"
		if trusted {
			verb = "Granted"
			evtType = "trusted"
		}
		appendEvent(root, evtType, nil, types.ActorHuman,
			fmt.Sprintf("%s trust for check %q (%s)", verb, target.ID, target.Command), nil)
		out = cfg
		return nil
	})
	return out, err
}

// TestHookDispatch mirrors testHookDispatch.
func TestHookDispatch(root, changeID string) ([]types.HookDispatchRecord, error) {
	var out []types.HookDispatchRecord
	err := paths.WithLedgerLock(root, func() error {
		cfg := readConfig(root)
		ef, err := findEntryFile(root, changeID)
		if err != nil {
			return err
		}
		records := hookport.DispatchLifecycleHooks(root, cfg.Hooks, ef.Entry, "manual_test")
		for _, r := range records {
			appendEvent(root, "hook_dispatched", &ef.Entry.Frontmatter.ID, types.ActorHuman,
				fmt.Sprintf("Manual hook test -> %s (%s)", r.Target, r.Status), nil)
		}
		out = records
		return nil
	})
	return out, err
}

// SyncActive mirrors the CLI's sync-active: sync the newest active entry.
func SyncActive(root, actor string, quiet bool) (*types.Entry, error) {
	entries := ReadEntries(root)
	for _, e := range entries {
		if e.Frontmatter.Status == types.StatusActive {
			updated, err := SyncChange(root, e.Frontmatter.ID, actor)
			if err != nil {
				return nil, err
			}
			return &updated, nil
		}
	}
	return nil, nil
}

// ActiveID mirrors the CLI's active-id.
func ActiveID(root string) string {
	for _, e := range ReadEntries(root) {
		if e.Frontmatter.Status == types.StatusActive {
			return e.Frontmatter.ID
		}
	}
	return ""
}

// ListEntries returns all entries, optionally filtered by status. The filter
// may be a single on-disk status or a comma list (v4.6: friendly aliases
// like "pending" expand to "active,verified"); matching is
// types.StatusFilterMatches. The filter is normalized here (v4.7.1: it used
// to be passed through raw, so a friendly word like "pending" never matched
// for callers that had not normalized first — the CLI normalized, but the
// engine must not depend on its caller).
func ListEntries(root, statusFilter string) []types.Entry {
	entries := ReadEntries(root)
	statusFilter = types.NormalizeStatusFilter(statusFilter)
	if statusFilter == "" {
		return entries
	}
	var out []types.Entry
	for _, e := range entries {
		if types.StatusFilterMatches(e.Frontmatter.Status, statusFilter) {
			out = append(out, e)
		}
	}
	return out
}

// GetLedgerSnapshot mirrors getLedgerSnapshot.
func GetLedgerSnapshot(root string) types.LedgerSnapshot {
	var snap types.LedgerSnapshot
	snap.WorkspaceRoot = root
	snap.ChangesDir = paths.ChangesDir(root)
	snap.Initialized = EnsureInitialized(root)
	snap.Config = readConfig(root)
	snap.Git = gitport.GetGitStatusInfo(root)
	if snap.Initialized {
		snap.Entries = ReadEntries(root)
		snap.Events = ReadEvents(root, 150)
		snap.HookLogs = hookport.ReadHookLogs(root, 50)
	}
	snap.CodebaseMap = BuildCodebaseMap(snap.Entries)
	snap.RepoFiles = gitport.ListWorkspaceFiles(root, 300)
	if data, err := os.ReadFile(paths.MapPath(root)); err == nil {
		snap.RawMapMarkdown = string(data)
	} else {
		snap.RawMapMarkdown = markdown.RenderCodebaseMapMarkdown(snap.CodebaseMap, time.Now().UTC().Format("2006-01-02T15:04:05.000Z"))
	}
	snap.AgentsSnippet = guide.AgentSnippetMarkdown(snap.Config.ProjectName)
	return snap
}

// randomHex for event IDs fallback.
func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}
