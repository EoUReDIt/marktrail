// Package types holds the ledger data model, mirroring the production
// TypeScript implementation (src/shared/ledgerTypes.ts). JSON tags match the
// v1 frontmatter/config/event formats exactly so existing .changes/ ledgers
// round-trip unchanged.
package types

import (
	"strings"
)

// Status values for a change entry.
const (
	StatusDraft     = "draft"
	StatusActive    = "active"
	StatusVerified  = "verified"
	StatusSubmitted = "submitted"
	StatusLanded    = "landed"
	StatusDiscarded = "discarded"
)

// Actor values.
const (
	ActorHuman  = "human"
	ActorClaude = "claude"
	ActorCodex  = "codex"
	ActorAgent  = "agent"
)

// FileTouch is one file recorded in files_touched.
type FileTouch struct {
	Path       string `json:"path"`
	Status     string `json:"status"` // added|modified|deleted|renamed
	Insertions int    `json:"insertions"`
	Deletions  int    `json:"deletions"`
	SHA256     string `json:"sha256,omitempty"`
}

// CheckResult is one verification run recorded on an entry.
type CheckResult struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Command     string `json:"command"`
	CommandHash string `json:"commandHash"`
	Status      string `json:"status"` // passed|failed|untrusted|skipped|timeout
	ExitCode    *int   `json:"exitCode"`
	DurationMs  int64  `json:"durationMs"`
	Output      string `json:"output"`
	RanAt       string `json:"ranAt"`
}

// Frontmatter is the YAML block of an entry file.
type Frontmatter struct {
	ID          string        `json:"id" yaml:"id"`
	Slug        string        `json:"slug" yaml:"slug"`
	Title       string        `json:"title" yaml:"title"`
	Status      string        `json:"status" yaml:"status"`
	Actor       string        `json:"actor" yaml:"actor"`
	Branch      string        `json:"branch" yaml:"branch"`
	Worktree    *string       `json:"worktree" yaml:"worktree"`
	BaseSHA     string        `json:"base_sha" yaml:"base_sha"`
	HeadSHA     string        `json:"head_sha" yaml:"head_sha"`
	CreatedAt   string        `json:"created_at" yaml:"created_at"`
	UpdatedAt   string        `json:"updated_at" yaml:"updated_at"`
	LandedAt    *string       `json:"landed_at" yaml:"landed_at"`
	FilesTouched []FileTouch  `json:"files_touched" yaml:"files_touched"`
	Checks      []CheckResult `json:"checks" yaml:"checks"`
	MemoryRefs  []string      `json:"memory_refs" yaml:"memory_refs"`
	Tags        []string      `json:"tags" yaml:"tags"`
}

// Entry is a parsed change entry file.
type Entry struct {
	Frontmatter Frontmatter `json:"frontmatter"`
	Intent      string      `json:"intent"`
	DiffSummary string      `json:"diffSummary"`
	VerificationNotes string `json:"verificationNotes"`
	ReviewNotes string      `json:"reviewNotes"`
	RawMarkdown string      `json:"rawMarkdown"`
	FileName    string      `json:"fileName"`
	RelativePath string     `json:"relativePath"`
}

// Event is one line of events.jsonl.
type Event struct {
	ID        string                 `json:"id"`
	Timestamp string                 `json:"timestamp"`
	Type      string                 `json:"type"`
	ChangeID  *string                `json:"changeId"`
	Actor     string                 `json:"actor"`
	Summary   string                 `json:"summary"`
	Meta      map[string]interface{} `json:"meta,omitempty"`
}

// TrustedCheckConfig is one entry of config.json "checks".
type TrustedCheckConfig struct {
	ID                string  `json:"id"`
	Name              string  `json:"name"`
	Command           string  `json:"command"`
	Trusted           bool    `json:"trusted"`
	TrustedHash       *string `json:"trustedHash"`
	TrustedAt         *string `json:"trustedAt"`
	RequiredForSubmit bool    `json:"requiredForSubmit"`
	// TimeoutMs overrides the default 30s execution timeout for this check
	// (v4.4). 0 or absent means the default.
	TimeoutMs int64 `json:"timeoutMs,omitempty"`
}

// HookTargetConfig is the "hooks" block of config.json.
type HookTargetConfig struct {
	ObsidianExportEnabled  bool    `json:"obsidianExportEnabled"`
	ObsidianExportDir      string  `json:"obsidianExportDir"`
	AletheiaJsonlEnabled   bool    `json:"aletheiaJsonlEnabled"`
	AletheiaJsonlPath      string  `json:"aletheiaJsonlPath"`
	CustomHookEnabled      bool    `json:"customHookEnabled"`
	CustomHookCommand      string  `json:"customHookCommand"`
	CustomHookTrusted      bool    `json:"customHookTrusted"`
	CustomHookTrustedHash  *string `json:"customHookTrustedHash"`
	TriggerOnSubmit        bool    `json:"triggerOnSubmit"`
	TriggerOnLand          bool    `json:"triggerOnLand"`
}

// Config is config.json.
type Config struct {
	Version              int                 `json:"version"`
	ProjectName          string              `json:"projectName"`
	RequireChecksForSubmit bool              `json:"requireChecksForSubmit"`
	HumanOnlyLand        bool                `json:"humanOnlyLand"`
	AutoUpdateMap        bool                `json:"autoUpdateMap"`
	UIGateMode           string              `json:"uiGateMode"`
	BOMReportedMajor     int                 `json:"bomReportedMajor"`
	Checks               []TrustedCheckConfig `json:"checks"`
	Hooks                HookTargetConfig    `json:"hooks"`
	// FeedbackAgentMessagePref records the user's FIRST answer to "install
	// agent-message for agent feedback?" (v4.13). "" = not asked yet;
	// "yes" = install it; "no" = don't, and only report the agent-message
	// situation when the user next asks about agent / AI-agent bug reporting
	// (never re-prompt on the same topic until they raise it again).
	FeedbackAgentMessagePref string `json:"feedbackAgentMessagePref,omitempty"`
	// BloodProofRequired makes the Blood pseudocode proof (blood check + blood
	// test in blood/) a hard requirement of the run check for all actors
	// (v4.19). Default false: a missing tool or empty blood/ folder is reported
	// as an advisory skip; a failing proof always fails the run check.
	BloodProofRequired bool `json:"bloodProofRequired,omitempty"`
	// MessageFolder records WHERE the project's agent-message mailbox lives
	// (v4.14). Each project owns one message folder under its root;
	// Marktrail records the location so the agent-message tool only manages
	// the mailbox while an agent is looking at that project. "" = not recorded
	// yet (the default is the project root itself; see layout.MessageFolderName).
	MessageFolder string `json:"messageFolder,omitempty"`
}

// v4.8: UI gate modes. "enforce" keeps the v4.7 behavior where the web UI
// only shows the Approve (land) button once an entry is submitted; "disable"
// (the default) shows Approve on any agent-prepared entry (active, verified
// or submitted), because the engine never required submit-before-land anyway.
const (
	UIGateEnforce = "enforce"
	UIGateDisable = "disable"
)

// NormalizeUIGateMode maps a raw config value to a valid gate mode, defaulting
// to "disable" for empty or unknown values so existing ledgers keep the
// v4.7 workflow untouched until they opt into enforcement.
func NormalizeUIGateMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case UIGateEnforce:
		return UIGateEnforce
	default:
		return UIGateDisable
	}
}

// CodebaseMapEntry is one row of MAP.md.
type CodebaseMapEntry struct {
	Path         string `json:"path"`
	LastChangeID string `json:"lastChangeId"`
	LastSHA      string `json:"lastSha"`
	ChangeCount  int    `json:"changeCount"`
	LastUpdated  string `json:"lastUpdated"`
	LastStatus   string `json:"lastStatus"`
}

// WorktreeInfo is one git worktree line.
type WorktreeInfo struct {
	Path   string `json:"path"`
	Branch string `json:"branch"`
	Head   string `json:"head"`
}

// GitStatusInfo is the git snapshot used by the engine.
type GitStatusInfo struct {
	IsGitRepo       bool           `json:"isGitRepo"`
	Branch          string         `json:"branch"`
	HeadSHA         string         `json:"headSha"`
	DirtyFilesCount int            `json:"dirtyFilesCount"`
	Worktrees       []WorktreeInfo `json:"worktrees"`
	HooksInstalled  struct {
		PostCommit       bool `json:"postCommit"`
		PrepareCommitMsg bool `json:"prepareCommitMsg"`
	} `json:"hooksInstalled"`
}

// DoctorIssue is one problem found by repair/doctor.
type DoctorIssue struct {
	Code      string `json:"code"`
	Severity  string `json:"severity"` // error|warning
	File      string `json:"file"`
	Message   string `json:"message"`
	Repairable bool  `json:"repairable"`
}

// DoctorReport is the doctor command output.
type DoctorReport struct {
	Healthy        bool          `json:"healthy"`
	CheckedEntries int           `json:"checkedEntries"`
	CheckedEvents  int           `json:"checkedEvents"`
	Issues         []DoctorIssue `json:"issues"`
	RepairedCount  int           `json:"repairedCount"`
}

// HookDispatchRecord is one line of hooks.jsonl.
type HookDispatchRecord struct {
	Timestamp string `json:"timestamp"`
	Event     string `json:"event"` // on_submit|on_land|manual_test
	ChangeID  string `json:"changeId"`
	Target    string `json:"target"` // obsidian_export|aletheia_jsonl|custom_cli
	Status    string `json:"status"` // ok|skipped|error
	Detail    string `json:"detail"`
}

// IgnoreStatus is the result of checking one path against the workspace's
// ignore rules (v4.4). Source is the matching rule as git reports it
// (e.g. ".gitignore:2:build/"), "builtin" for the built-in matcher, or ""
// when the path is not ignored.
type IgnoreStatus struct {
	Path    string `json:"path"`
	Ignored bool   `json:"ignored"`
	Source  string `json:"source"`
}

// LedgerSnapshot is the `map` command output.
type LedgerSnapshot struct {
	Initialized  bool               `json:"initialized"`
	WorkspaceRoot string            `json:"workspaceRoot"`
	ChangesDir   string             `json:"changesDir"`
	Config       Config             `json:"config"`
	Git          GitStatusInfo      `json:"git"`
	Entries      []Entry            `json:"entries"`
	Events       []Event            `json:"events"`
	CodebaseMap  []CodebaseMapEntry `json:"codebaseMap"`
	RepoFiles    []string           `json:"repoFiles"`
	RawMapMarkdown string           `json:"rawMapMarkdown"`
	HookLogs     []HookDispatchRecord `json:"hookLogs"`
	AgentsSnippet  string           `json:"agentsSnippet"`
}

// ValidActor reports whether s is one of the four actor types or a qualified
// agent identity "agent:<app>" (v4.19), e.g. "agent:opencode". The app name
// lets the ledger record which agent app acted while keeping all agent
// identities distinct from the human developer.
func ValidActor(s string) bool {
	switch s {
	case ActorHuman, ActorClaude, ActorCodex, ActorAgent:
		return true
	}
	if !strings.HasPrefix(s, "agent:") {
		return false
	}
	app := strings.TrimPrefix(s, "agent:")
	if app == "" || len(app) > 64 {
		return false
	}
	for i, r := range app {
		alnum := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if !alnum && r != '.' && r != '_' && r != '-' {
			return false
		}
		if i == 0 && !alnum {
			return false
		}
	}
	return true
}

// IsAgent reports whether s is an agent identity — anything except an explicit
// human. This is the single owner of the "is this an agent?" decision (v4.19,
// CHG-069 D3): the CLI's actor warnings, the blood integration, and any future
// actor-facing code all ask this one function instead of re-deriving it, so
// the guidance strings and the warnings can never disagree about who is an
// agent. A missing or unrecognized actor is an agent (Marktrail never defaults
// to human — that would let an autonomous agent claim the human identity).
func IsAgent(s string) bool {
	return !strings.EqualFold(strings.TrimSpace(s), ActorHuman)
}

// ValidStatus reports whether s is one of the six on-disk statuses.
func ValidStatus(s string) bool {
	switch s {
	case StatusDraft, StatusActive, StatusVerified, StatusSubmitted, StatusLanded, StatusDiscarded:
		return true
	}
	return false
}

// FriendlyStatus is the plain-words label for an on-disk status (v4.5). The
// web UI and the CLI help use these; the on-disk values stay
// Markline-compatible.
func FriendlyStatus(s string) string {
	switch s {
	case StatusDraft:
		return "Draft"
	case StatusActive:
		return "In Progress"
	case StatusVerified:
		return "Checked"
	case StatusSubmitted:
		return "For Review"
	case StatusLanded:
		return "Approved"
	case StatusDiscarded:
		return "Discarded"
	}
	return s
}

// statusAliases maps the friendly filter words (v4.6) to the on-disk
// statuses they select. "pending" means work that is in progress but not yet
// handed over (active + verified); "review" means submitted and waiting for
// the human; "approved" means landed; "dropped" means discarded.
var statusAliases = map[string][]string{
	"pending":     {StatusActive, StatusVerified},
	"review":      {StatusSubmitted},
	"for-review":  {StatusSubmitted},
	"for review":  {StatusSubmitted},
	"approved":    {StatusLanded},
	"landed":      {StatusLanded},
	"in-progress": {StatusActive, StatusVerified},
	"checked":     {StatusVerified},
	"dropped":     {StatusDiscarded},
}

// NormalizeStatusFilter turns a --status value into the on-disk status it
// names, a friendly alias (e.g. "pending" → "active,verified"), or "" when
// the value is unknown. Aliases are matched case-insensitively.
func NormalizeStatusFilter(raw string) string {
	if raw == "" {
		return ""
	}
	if ValidStatus(raw) {
		return raw
	}
	if list, ok := statusAliases[strings.ToLower(raw)]; ok {
		return strings.Join(list, ",")
	}
	return ""
}

// StatusFilterMatches reports whether an on-disk status passes a
// NormalizeStatusFilter result (comma list = OR). An empty filter matches
// everything.
func StatusFilterMatches(status, filter string) bool {
	if filter == "" {
		return true
	}
	for _, s := range strings.Split(filter, ",") {
		if strings.TrimSpace(s) == status {
			return true
		}
	}
	return false
}