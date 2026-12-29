// Package markdown mirrors server/ledger/markdown.ts. The rendered output
// must stay byte-compatible with the production TS implementation so that
// Marktrail v3 and the TS CLI read and write the same entry files.
package markdown

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"marktrail/internal/types"
)

const (
	sectionIntent       = "## Intent & Scope"
	sectionDiff         = "## Diff Summary"
	sectionVerification = "## Verification Proofs"
	sectionReview       = "## Review & Memory Notes"
)

var frontmatterRe = regexp.MustCompile(`(?s)^---\r?\n(.*?)\r?\n---\r?\n?([\s\S]*)$`)

// RenderChangeMarkdown mirrors renderChangeMarkdown in markdown.ts.
func RenderChangeMarkdown(fm types.Frontmatter, intent, reviewNotes string) string {
	yamlBlock := renderYAML(fm)

	diffSummary := renderDiffSummarySection(fm)
	verificationSection := renderVerificationSection(fm)
	if strings.TrimSpace(intent) == "" {
		intent = "_Describe what changed and why._"
	}
	if strings.TrimSpace(reviewNotes) == "" {
		reviewNotes = "_Add review observations or follow-ups._"
	}

	refsLine := ""
	if len(fm.MemoryRefs) > 0 {
		refsLine = "\n\nMemory references: " + strings.Join(fm.MemoryRefs, " · ")
	}

	parts := []string{
		"---",
		yamlBlock,
		"---",
		"",
		fmt.Sprintf("# %s: %s", fm.ID, fm.Title),
		"",
		sectionIntent,
		"",
		intent + refsLine,
		"",
		sectionDiff,
		"",
		diffSummary,
		"",
		sectionVerification,
		"",
		verificationSection,
		"",
		sectionReview,
		"",
		reviewNotes,
		"",
	}
	return strings.Join(parts, "\n")
}

// ParseChangeMarkdown mirrors parseChangeMarkdown in markdown.ts.
func ParseChangeMarkdown(raw, fileName string) (types.Entry, error) {
	var e types.Entry
	m := frontmatterRe.FindStringSubmatch(raw)
	if m == nil {
		return e, fmt.Errorf("missing YAML frontmatter delimiters in %s", fileName)
	}
	fm, err := parseYAML(m[1])
	if err != nil {
		return e, fmt.Errorf("%s: %w", fileName, err)
	}
	e.Frontmatter = fm
	e.RawMarkdown = raw
	e.FileName = fileName
	e.RelativePath = ".changes/entries/" + fileName

	body := m[2]
	e.Intent = cleanIntent(extractSection(body, sectionIntent, []string{sectionDiff, sectionVerification, sectionReview}))
	e.DiffSummary = extractSection(body, sectionDiff, []string{sectionVerification, sectionReview})
	e.VerificationNotes = extractSection(body, sectionVerification, []string{sectionReview})
	e.ReviewNotes = extractSection(body, sectionReview, nil)
	return e, nil
}

func cleanIntent(s string) string {
	if i := strings.Index(s, "\n\nMemory references:"); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

func extractSection(body, heading string, next []string) string {
	start := strings.Index(body, heading)
	if start < 0 {
		return ""
	}
	after := body[start+len(heading):]
	after = strings.TrimPrefix(after, "\n")
	after = strings.TrimPrefix(after, "\r")
	end := len(after)
	for _, n := range next {
		if idx := strings.Index(after, n); idx >= 0 && idx < end {
			end = idx
		}
	}
	return strings.TrimSpace(after[:end])
}

func renderDiffSummarySection(fm types.Frontmatter) string {
	if len(fm.FilesTouched) == 0 {
		return "_No tracked file changes recorded yet. Run `sync` to capture working tree or branch diffs._"
	}
	totalIns, totalDel := 0, 0
	for _, f := range fm.FilesTouched {
		totalIns += f.Insertions
		totalDel += f.Deletions
	}
	lines := []string{
		fmt.Sprintf("Files changed: **%d** (`+%d` / `-%d`)", len(fm.FilesTouched), totalIns, totalDel),
		"",
		"| File | Change | + | - |",
		"| :--- | :--- | ---: | ---: |",
	}
	for _, f := range fm.FilesTouched {
		lines = append(lines, fmt.Sprintf("| `%s` | %s | +%d | -%d |", f.Path, f.Status, f.Insertions, f.Deletions))
	}
	return strings.Join(lines, "\n")
}

func renderVerificationSection(fm types.Frontmatter) string {
	if len(fm.Checks) == 0 {
		return "_No verification checks have run yet. Trust commands in `.changes/config.json` and run `verify`._"
	}
	lines := []string{}
	for _, c := range fm.Checks {
		badge := "[SKIPPED]"
		switch c.Status {
		case "passed":
			badge = "[PASS]"
		case "failed":
			badge = "[FAIL]"
		case "untrusted":
			badge = "[UNTRUSTED]"
		case "timeout":
			// v4.7.1: a check that ran out of time is not a failure — it is
			// inconclusive. The badge says so; the engine still treats any
			// non-passed status as "not verified".
			badge = "[TIMEOUT]"
		}
		lines = append(lines, fmt.Sprintf("- **%s %s** (`%s`) — %dms at %s", badge, c.Name, c.Command, c.DurationMs, c.RanAt))
		if out := strings.TrimSpace(c.Output); out != "" {
			snippetLines := strings.Split(out, "\n")
			if len(snippetLines) > 10 {
				snippetLines = snippetLines[:10]
			}
			lines = append(lines, "  ```text")
			for _, sl := range snippetLines {
				lines = append(lines, "  "+sl)
			}
			lines = append(lines, "  ```")
		}
	}
	return strings.Join(lines, "\n")
}

// RenderCodebaseMapMarkdown mirrors renderCodebaseMapMarkdown.
func RenderCodebaseMapMarkdown(entries []types.CodebaseMapEntry, updatedAt string) string {
	lines := []string{
		"# Codebase Change Map",
		"",
		fmt.Sprintf("Generated deterministically from `.changes/entries/*.md` at `%s`.", updatedAt),
		"",
	}
	if len(entries) == 0 {
		lines = append(lines, "_No files recorded in any change entry yet._", "")
		return strings.Join(lines, "\n")
	}
	lines = append(lines,
		"| File Path | Last Change | Status | Changes | Commit / Ref | Last Updated |",
		"| :--- | :--- | :--- | ---: | :--- | :--- |",
	)
	for _, row := range entries {
		sha := row.LastSHA
		if len(sha) > 10 {
			sha = sha[:10]
		}
		lines = append(lines, fmt.Sprintf("| `%s` | %s | %s | %d | `%s` | %s |",
			row.Path, row.LastChangeID, row.LastStatus, row.ChangeCount, sha, row.LastUpdated))
	}
	lines = append(lines, "")
	return strings.Join(lines, "\n")
}

// RenderAgentsSnippetMarkdown mirrors renderAgentsSnippetMarkdown.
// Deprecated in v3.1.1: the snippet is now rendered by
// guide.AgentSnippetMarkdown (the full agent onboarding guide), which is
// what init writes and the snapshot carries. Kept for byte-compatibility
// reference only; nothing in Marktrail calls it.
func RenderAgentsSnippetMarkdown(projectName string) string {
	return fmt.Sprintf("# Agent Change-Tracking Rules (%s)\n"+
		"\n"+
		"Use **Markline** (`.changes/`) for every codebase modification. Do not hand-edit YAML frontmatter in `.changes/entries/*.md`.\n"+
		"\n"+
		"## Workflow Commands (Always pass `--json` for structured output)\n"+
		"\n"+
		"1. **Start a change unit before editing code:**\n"+
		"   ```bash\n"+
		"   npx tsx cli/markline.ts start --title \"Short imperative summary\" --actor claude --intent \"Why this change is needed\" --json\n"+
		"   ```\n"+
		"2. **Sync diff stats automatically after editing files:**\n"+
		"   ```bash\n"+
		"   npx tsx cli/markline.ts sync CHG-001 --actor claude --json\n"+
		"   ```\n"+
		"3. **Run human-trusted checks (lint, tests, build):**\n"+
		"   ```bash\n"+
		"   npx tsx cli/markline.ts verify CHG-001 --actor claude --json\n"+
		"   ```\n"+
		"   *(Note: Commands must be trusted by the human developer first via `markline trust <check-id>` or the local Markline UI.)*\n"+
		"4. **Submit change for human review / landing:**\n"+
		"   ```bash\n"+
		"   npx tsx cli/markline.ts submit CHG-001 --actor claude --json\n"+
		"   ```\n"+
		"\n"+
		"## Guardrails\n"+
		"- Agents **cannot** grant command trust or run `land` when `humanOnlyLand` is enabled.\n"+
		"- Keep long-term knowledge, decisions, and design rationale in Obsidian or Aletheia, and link them via `--refs \"[[Architecture/Auth]]\"`.\n",
		projectName)
}

// ---------------------------------------------------------------------------
// Minimal YAML: frontmatter only. Scalar keys, one-level lists of scalars,
// and lists of maps (files_touched / checks). Sufficient for entries written
// by the TS engine and for Marktrail's own output.

func yamlQuote(s string) string {
	// Quote when the value contains characters YAML would misread.
	needs := s == "" || strings.ContainsAny(s, ":#{}[]&*?|>'\"%@`\n\r\t") ||
		strings.HasPrefix(s, " ") || strings.HasSuffix(s, " ") ||
		strings.ToLower(s) == "null" || strings.ToLower(s) == "true" || strings.ToLower(s) == "false"
	if !needs {
		return s
	}
	return `"` + yamlEscaper.Replace(s) + `"`
}

// yamlEscaper keeps a quoted value on one line: the parser here is line based.
var yamlEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`, "\r", `\r`, "\t", `\t`)

// yamlUnescaper reverses yamlEscaper in one pass, so `\\n` stays a backslash
// followed by n. Unknown escapes are left as they are.
var yamlUnescaper = strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\n`, "\n", `\r`, "\r", `\t`, "\t")

// joinRawOutput repairs entries written before check output was escaped, where
// a multi-line output value spills onto the lines below it. The lines up to the
// check's ranAt field are folded back into one quoted value.
func joinRawOutput(lines []string) []string {
	const key, end = "    output: ", "    ranAt:"
	out := make([]string, 0, len(lines))
	for i := 0; i < len(lines); i++ {
		if !strings.HasPrefix(lines[i], key) {
			out = append(out, lines[i])
			continue
		}
		j := i + 1
		for j < len(lines) && !strings.HasPrefix(lines[j], end) {
			j++
		}
		if j == i+1 || j == len(lines) {
			out = append(out, lines[i])
			continue
		}
		parts := append([]string{strings.TrimPrefix(lines[i], key)}, lines[i+1:j]...)
		for k := range parts {
			parts[k] = strings.TrimSuffix(parts[k], "\r")
		}
		val := strings.Join(parts, "\n")
		if len(val) >= 2 && strings.HasPrefix(val, `"`) && strings.HasSuffix(val, `"`) {
			val = strings.ReplaceAll(val, "\n", `\n`) // quotes and backslashes are already escaped
		} else {
			val = `"` + yamlEscaper.Replace(val) + `"`
		}
		out = append(out, key+val)
		i = j - 1
	}
	return out
}

func renderYAML(fm types.Frontmatter) string {
	var b strings.Builder
	b.WriteString("id: " + yamlQuote(fm.ID) + "\n")
	b.WriteString("slug: " + yamlQuote(fm.Slug) + "\n")
	b.WriteString("title: " + yamlQuote(fm.Title) + "\n")
	b.WriteString("status: " + yamlQuote(fm.Status) + "\n")
	b.WriteString("actor: " + yamlQuote(fm.Actor) + "\n")
	b.WriteString("branch: " + yamlQuote(fm.Branch) + "\n")
	if fm.Worktree == nil {
		b.WriteString("worktree: null\n")
	} else {
		b.WriteString("worktree: " + yamlQuote(*fm.Worktree) + "\n")
	}
	b.WriteString("base_sha: " + yamlQuote(fm.BaseSHA) + "\n")
	b.WriteString("head_sha: " + yamlQuote(fm.HeadSHA) + "\n")
	b.WriteString("created_at: " + yamlQuote(fm.CreatedAt) + "\n")
	b.WriteString("updated_at: " + yamlQuote(fm.UpdatedAt) + "\n")
	if fm.LandedAt == nil {
		b.WriteString("landed_at: null\n")
	} else {
		b.WriteString("landed_at: " + yamlQuote(*fm.LandedAt) + "\n")
	}

	if len(fm.FilesTouched) == 0 {
		b.WriteString("files_touched: []\n")
	} else {
		b.WriteString("files_touched:\n")
		for _, f := range fm.FilesTouched {
			b.WriteString("  - path: " + yamlQuote(f.Path) + "\n")
			b.WriteString("    status: " + yamlQuote(f.Status) + "\n")
			b.WriteString(fmt.Sprintf("    insertions: %d\n", f.Insertions))
			b.WriteString(fmt.Sprintf("    deletions: %d\n", f.Deletions))
			if f.SHA256 != "" {
				b.WriteString("    sha256: " + yamlQuote(f.SHA256) + "\n")
			}
		}
	}

	if len(fm.Checks) == 0 {
		b.WriteString("checks: []\n")
	} else {
		b.WriteString("checks:\n")
		for _, c := range fm.Checks {
			b.WriteString("  - id: " + yamlQuote(c.ID) + "\n")
			b.WriteString("    name: " + yamlQuote(c.Name) + "\n")
			b.WriteString("    command: " + yamlQuote(c.Command) + "\n")
			b.WriteString("    commandHash: " + yamlQuote(c.CommandHash) + "\n")
			b.WriteString("    status: " + yamlQuote(c.Status) + "\n")
			if c.ExitCode == nil {
				b.WriteString("    exitCode: null\n")
			} else {
				b.WriteString(fmt.Sprintf("    exitCode: %d\n", *c.ExitCode))
			}
			b.WriteString(fmt.Sprintf("    durationMs: %d\n", c.DurationMs))
			b.WriteString("    output: " + yamlQuote(c.Output) + "\n")
			b.WriteString("    ranAt: " + yamlQuote(c.RanAt) + "\n")
		}
	}

	if len(fm.MemoryRefs) == 0 {
		b.WriteString("memory_refs: []\n")
	} else {
		b.WriteString("memory_refs:\n")
		for _, r := range fm.MemoryRefs {
			b.WriteString("  - " + yamlQuote(r) + "\n")
		}
	}

	if len(fm.Tags) == 0 {
		b.WriteString("tags: []\n")
	} else {
		b.WriteString("tags:\n")
		for _, t := range fm.Tags {
			b.WriteString("  - " + yamlQuote(t) + "\n")
		}
	}

	return strings.TrimRight(b.String(), "\n")
}

type yamlLine struct {
	indent int
	key    string
	value  string // "" when the key opens a block
	isList bool
}

func parseYAML(block string) (types.Frontmatter, error) {
	var fm types.Frontmatter
	lines := joinRawOutput(strings.Split(block, "\n"))

	// Pass 1: scalar keys.
	for _, ln := range lines {
		trimmed := strings.TrimSpace(ln)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if !strings.Contains(ln, ":") {
			continue
		}
		idx := strings.Index(ln, ":")
		key := strings.TrimSpace(ln[:idx])
		val := strings.TrimSpace(ln[idx+1:])
		if strings.HasPrefix(ln, " ") || strings.HasPrefix(ln, "\t") {
			continue // list items handled below
		}
		if val == "" {
			continue
		}
		switch key {
		case "id":
			fm.ID = unquote(val)
		case "slug":
			fm.Slug = unquote(val)
		case "title":
			fm.Title = unquote(val)
		case "status":
			fm.Status = unquote(val)
		case "actor":
			fm.Actor = unquote(val)
		case "branch":
			fm.Branch = unquote(val)
		case "worktree":
			if val != "null" {
				v := unquote(val)
				fm.Worktree = &v
			}
		case "base_sha":
			fm.BaseSHA = unquote(val)
		case "head_sha":
			fm.HeadSHA = unquote(val)
		case "created_at":
			fm.CreatedAt = unquote(val)
		case "updated_at":
			fm.UpdatedAt = unquote(val)
		case "landed_at":
			if val != "null" {
				v := unquote(val)
				fm.LandedAt = &v
			}
		case "files_touched":
			if val == "[]" {
				fm.FilesTouched = []types.FileTouch{}
			}
		case "checks":
			if val == "[]" {
				fm.Checks = []types.CheckResult{}
			}
		case "memory_refs":
			if val == "[]" {
				fm.MemoryRefs = []string{}
			}
		case "tags":
			if val == "[]" {
				fm.Tags = []string{}
			}
		}
	}

	// Pass 2: list blocks.
	i := 0
	for i < len(lines) {
		ln := lines[i]
		trimmed := strings.TrimSpace(ln)
		switch {
		case strings.HasPrefix(trimmed, "files_touched:") && !strings.HasSuffix(trimmed, "[]"):
			items, next := collectListItems(lines, i+1)
			for _, it := range items {
				ft := parseFileTouch(it)
				fm.FilesTouched = append(fm.FilesTouched, ft)
			}
			i = next
			continue
		case strings.HasPrefix(trimmed, "checks:") && !strings.HasSuffix(trimmed, "[]"):
			items, next := collectListItems(lines, i+1)
			for _, it := range items {
				fm.Checks = append(fm.Checks, parseCheckResult(it))
			}
			i = next
			continue
		case strings.HasPrefix(trimmed, "memory_refs:") && !strings.HasSuffix(trimmed, "[]"):
			items, next := collectListItems(lines, i+1)
			for _, it := range items {
				fm.MemoryRefs = append(fm.MemoryRefs, unquote(it))
			}
			i = next
			continue
		case strings.HasPrefix(trimmed, "tags:") && !strings.HasSuffix(trimmed, "[]"):
			items, next := collectListItems(lines, i+1)
			for _, it := range items {
				fm.Tags = append(fm.Tags, unquote(it))
			}
			i = next
			continue
		}
		i++
	}

	// Defaults mirroring the zod schema.
	if fm.Branch == "" {
		fm.Branch = "main"
	}
	if fm.BaseSHA == "" {
		fm.BaseSHA = "workspace"
	}
	if fm.HeadSHA == "" {
		fm.HeadSHA = "working-tree"
	}
	if fm.FilesTouched == nil {
		fm.FilesTouched = []types.FileTouch{}
	}
	if fm.Checks == nil {
		fm.Checks = []types.CheckResult{}
	}
	if fm.MemoryRefs == nil {
		fm.MemoryRefs = []string{}
	}
	if fm.Tags == nil {
		fm.Tags = []string{}
	}

	if fm.ID == "" || fm.Title == "" || fm.Status == "" || fm.Actor == "" {
		return fm, fmt.Errorf("incomplete frontmatter (id/title/status/actor required)")
	}
	if !types.ValidStatus(fm.Status) {
		return fm, fmt.Errorf("invalid status %q", fm.Status)
	}
	if !types.ValidActor(fm.Actor) {
		return fm, fmt.Errorf("invalid actor %q", fm.Actor)
	}
	return fm, nil
}

// collectListItems gathers the block lines following a key line until the
// next key at indent 0. Returns one string per "- " item (joined with \n for
// multi-line map items) and the next line index.
func collectListItems(lines []string, start int) ([]string, int) {
	var items []string
	var cur []string
	i := start
	for ; i < len(lines); i++ {
		ln := lines[i]
		trimmed := strings.TrimSpace(ln)
		if trimmed == "" {
			continue
		}
		indent := len(ln) - len(strings.TrimLeft(ln, " \t"))
		if indent == 0 {
			break // next top-level key
		}
		if strings.HasPrefix(trimmed, "- ") || trimmed == "-" {
			if cur != nil {
				items = append(items, strings.Join(cur, "\n"))
				cur = nil
			}
			rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "-"))
			if rest != "" {
				cur = append(cur, rest)
			}
		} else {
			cur = append(cur, trimmed)
		}
	}
	if cur != nil {
		items = append(items, strings.Join(cur, "\n"))
	}
	return items, i
}

func itemField(item, key string) string {
	for _, ln := range strings.Split(item, "\n") {
		trimmed := strings.TrimSpace(ln)
		if strings.HasPrefix(trimmed, key+":") {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, key+":"))
		}
	}
	return ""
}

func itemInt(item, key string) int {
	v := itemField(item, key)
	n := 0
	for _, r := range v {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	return n
}

func parseFileTouch(item string) types.FileTouch {
	sha := itemField(item, "sha256")
	return types.FileTouch{
		Path:       unquote(itemField(item, "path")),
		Status:     unquote(itemField(item, "status")),
		Insertions: itemInt(item, "insertions"),
		Deletions:  itemInt(item, "deletions"),
		SHA256:     unquote(sha),
	}
}

func parseCheckResult(item string) types.CheckResult {
	c := types.CheckResult{
		ID:          unquote(itemField(item, "id")),
		Name:        unquote(itemField(item, "name")),
		Command:     unquote(itemField(item, "command")),
		CommandHash: unquote(itemField(item, "commandHash")),
		Status:      unquote(itemField(item, "status")),
		DurationMs:  int64(itemInt(item, "durationMs")),
		Output:      unquote(itemField(item, "output")),
		RanAt:       unquote(itemField(item, "ranAt")),
	}
	ec := itemField(item, "exitCode")
	if ec != "" && ec != "null" {
		v := itemInt(item, "exitCode")
		c.ExitCode = &v
	}
	return c
}

func unquote(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return yamlUnescaper.Replace(s[1 : len(s)-1])
	}
	return s
}

// SortEntriesByUpdatedDesc is used by callers that need TS-style ordering.
func SortEntriesByUpdatedDesc(entries []types.Entry) {
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].Frontmatter.UpdatedAt > entries[j].Frontmatter.UpdatedAt
	})
}

// NowISO returns the current time in the format used across the ledger.
func NowISO() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
}

// StripFolderBreakdown removes every previously recorded "## Folder Breakdown"
// section from review notes, so a re-land (or any repeated land) replaces the
// tree instead of stacking a new section on top of the old one. The section is
// stripped from its heading through the end of the notes (or the next "## "
// heading, whichever comes first).
func StripFolderBreakdown(notes string) string {
	return stripSection(notes, "## Folder Breakdown")
}

// StripDropNote removes the v4.19 "## Drop note" section written by
// Discard/Drop so recovering a discarded CHG restores its original review
// notes without carrying the discard notice forward.
func StripDropNote(notes string) string {
	return strings.TrimRight(stripSection(notes, "## Drop note"), "\n")
}

func stripSection(notes, heading string) string {
	var b strings.Builder
	rest := notes
	for {
		idx := strings.Index(rest, heading)
		if idx < 0 {
			b.WriteString(rest)
			break
		}
		b.WriteString(rest[:idx])
		rest = rest[idx+len(heading):]
		// End of the section: the next top-level "## " heading, if any.
		next := -1
		if h := strings.Index(rest, "\n## "); h >= 0 {
			next = h + 1
		}
		if next < 0 {
			break
		}
		rest = rest[next:]
	}
	return b.String()
}

// ---------------------------------------------------------------------------
// v3.1: folder breakdown. RenderFolderTree builds an ASCII directory tree
// from a list of file paths (slash-separated, repo-relative). Directories
// come first (alphabetical), then files (alphabetical); directories carry a
// trailing slash. Used by `land` to record the folder breakdown of the
// landed change in the entry's Review & Memory Notes section.

type treeDir struct {
	name  string
	dirs  map[string]*treeDir
	files []string
	order []string // directory names, insertion order = alphabetical after sort
}

// RenderFolderTree returns the ASCII tree for the given paths, or "" when
// there are none. Paths may use either separator; output always uses "/".
func RenderFolderTree(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	root := &treeDir{dirs: map[string]*treeDir{}}
	for _, p := range paths {
		p = strings.ReplaceAll(p, "\\", "/")
		p = strings.TrimPrefix(p, "./")
		if p == "" {
			continue
		}
		cur := root
		parts := strings.Split(p, "/")
		for i, part := range parts {
			if part == "" || part == "." {
				continue
			}
			last := i == len(parts)-1
			if last {
				cur.files = append(cur.files, part)
				continue
			}
			next, ok := cur.dirs[part]
			if !ok {
				next = &treeDir{name: part, dirs: map[string]*treeDir{}}
				cur.dirs[part] = next
				cur.order = append(cur.order, part)
			}
			cur = next
		}
	}
	var b strings.Builder
	writeTree(&b, root, "")
	return strings.TrimRight(b.String(), "\n")
}

func writeTree(b *strings.Builder, dir *treeDir, prefix string) {
	names := append([]string(nil), dir.order...)
	sort.Strings(names)
	files := append([]string(nil), dir.files...)
	sort.Strings(files)
	for idx, n := range names {
		sub := dir.dirs[n]
		lastEntry := idx == len(names)-1 && len(files) == 0
		conn := "├── "
		childPrefix := prefix + "│   "
		if lastEntry {
			conn = "└── "
			childPrefix = prefix + "    "
		}
		fmt.Fprintf(b, "%s%s%s/\n", prefix, conn, n)
		writeTree(b, sub, childPrefix)
	}
	for i, f := range files {
		conn := "├── "
		if i == len(files)-1 {
			conn = "└── "
		}
		fmt.Fprintf(b, "%s%s%s\n", prefix, conn, f)
	}
}