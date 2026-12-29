// grammarport/context.go — the grammar engine's context layer.
//
// The engine queries context available on the user's machine: if an MCP Hub
// is running (MCPProxy at 127.0.0.1:8089), it looks for context providers
// such as context7, firecrawl, anysearch and others to determine the grammar
// of the target languages. If no hub / no providers are available, the engine
// falls back to best guess: the built-in grammar profiles plus whatever the
// agent directs it to do.
//
// Design rules:
//   - The hub is PROBED, never assumed: a TCP dial + the hub's REST API
//     (/api/v1/servers) decides availability. Marktrail never starts a hub
//     and never writes its config (the bridge stance — see internal/bridge).
//   - Tool calls go through the proven path: `mcpproxy.exe call tool-read
//     --tool-name=Server:tool --json_args={...}` (the same invocation the
//     mcp-hub-fallback skill uses). The engine never embeds MCP itself.
//   - Every query is best-effort and bounded: a hub that is up but a tool
//     that errors degrades to the built-in profile, never a hard failure.
//   - The agent's direction is always honored: --context off disables the
//     hub entirely; --context providers/<names> narrows the search.

package grammarport

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// HubEndpoint is the local MCPProxy hub address (same as bridge.HubEndpoint).
const HubEndpoint = "http://127.0.0.1:8089"

// HubAPIKeyEnv overrides the hub API key lookup (for tests / custom hubs).
const HubAPIKeyEnv = "MARKTRAIL_HUB_API_KEY"

// ProviderKind classifies a context provider's role for the grammar engine.
type ProviderKind string

const (
	// ProviderDocs is a documentation provider (context7): library docs,
	// syntax references, keyword maps.
	ProviderDocs ProviderKind = "docs"
	// ProviderSearch is a web search provider (firecrawl, anysearch): finds
	// grammar/syntax references when docs are missing.
	ProviderSearch ProviderKind = "search"
	// ProviderOther is any other provider the hub exposes.
	ProviderOther ProviderKind = "other"
)

// Provider is one context provider the engine can query.
type Provider struct {
	Server string       `json:"server"` // hub server name (e.g. "context7")
	Tool   string       `json:"tool"`   // the tool the engine calls (e.g. "query-docs")
	Kind   ProviderKind `json:"kind"`
}

// ContextStatus is the result of probing the hub for context providers.
type ContextStatus struct {
	HubUp       bool       `json:"hubUp"`
	HubEndpoint string     `json:"hubEndpoint"`
	Providers   []Provider `json:"providers"`
	// Fallback reports why the engine would use best guess (empty when the
	// hub is up with providers).
	Fallback string `json:"fallback,omitempty"`
}

// grammarProviderSpecs map a hub server name to the tool the engine calls and
// its kind. A server the hub does not have is simply skipped.
var grammarProviderSpecs = []struct {
	server string
	tool   string
	kind   ProviderKind
}{
	{"context7", "query-docs", ProviderDocs},
	{"context7", "resolve-library-id", ProviderDocs},
	{"Firecrawl MCP Search", "firecrawl_search", ProviderSearch},
	{"anysearch", "search", ProviderSearch},
}

// HubReachable probes the hub with a 1s TCP dial (same as bridge.hubReachable).
func HubReachable() bool {
	conn, err := net.DialTimeout("tcp", "127.0.0.1:8089", time.Second)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// DetectProviders probes the hub and returns the grammar-context providers it
// offers. When the hub is down or exposes none, the result carries the
// fallback reason and the engine uses best guess (built-in profiles).
func DetectProviders() ContextStatus {
	st := ContextStatus{HubEndpoint: HubEndpoint}
	if !HubReachable() {
		st.Fallback = "no MCP hub reachable at " + HubEndpoint + " — engine uses best guess (built-in grammar profiles + agent direction)"
		return st
	}
	st.HubUp = true
	// Ask the hub's REST API which servers are connected.
	servers, err := hubServers()
	if err != nil {
		st.Fallback = "hub reachable but server list unavailable (" + err.Error() + ") — engine uses best guess"
		return st
	}
	have := map[string]bool{}
	for _, s := range servers {
		have[s] = true
	}
	for _, spec := range grammarProviderSpecs {
		if have[spec.server] {
			st.Providers = append(st.Providers, Provider{Server: spec.server, Tool: spec.tool, Kind: spec.kind})
		}
	}
	if len(st.Providers) == 0 {
		st.Fallback = "hub is up but no grammar context providers (context7/firecrawl/anysearch) are connected — engine uses best guess"
	}
	return st
}

// hubServers asks the hub's REST API for the connected server names. The API
// key is read from the hub config (never printed); MARKTRAIL_HUB_API_KEY
// overrides it.
func hubServers() ([]string, error) {
	key := hubAPIKey()
	req, err := http.NewRequest("GET", HubEndpoint+"/api/v1/servers", nil)
	if err != nil {
		return nil, err
	}
	if key != "" {
		req.Header.Set("X-API-Key", key)
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("hub API returned %d", resp.StatusCode)
	}
	var out struct {
		Success bool `json:"success"`
		Data    struct {
			Servers []struct {
				Name      string `json:"name"`
				Connected bool   `json:"connected"`
				Status    string `json:"status"`
			} `json:"servers"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	var names []string
	for _, s := range out.Data.Servers {
		if s.Connected || s.Status == "ready" {
			names = append(names, s.Name)
		}
	}
	sort.Strings(names)
	return names, nil
}

// hubAPIKey reads the hub API key from the MCPProxy config file (best effort;
// empty when not found). The key is never logged or printed.
func hubAPIKey() string {
	if env := os.Getenv(HubAPIKeyEnv); env != "" {
		return env
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	cfgPath := filepath.Join(home, ".mcpproxy", "mcp_config.json")
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return ""
	}
	var cfg struct {
		APIKey string `json:"api_key"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return ""
	}
	return cfg.APIKey
}

// mcpproxyExe locates the mcpproxy CLI (the proven call path).
func mcpproxyExe() (string, error) {
	if p, err := exec.LookPath("mcpproxy"); err == nil {
		return p, nil
	}
	if p := filepath.Join(os.Getenv("ProgramFiles"), "MCPProxy", "mcpproxy.exe"); fileExists(p) {
		return p, nil
	}
	return "", fmt.Errorf("mcpproxy.exe not found on PATH or in Program Files")
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// QueryGrammar asks a provider for the grammar of a language (best effort,
// bounded). It returns the provider's text answer, or an error when the
// provider is unavailable or fails — the caller falls back to best guess.
func QueryGrammar(ctx context.Context, p Provider, language string) (string, error) {
	exe, err := mcpproxyExe()
	if err != nil {
		return "", err
	}
	var args map[string]any
	switch {
	case p.Server == "context7" && p.Tool == "query-docs":
		args = map[string]any{"libraryId": context7ID(language), "query": language + " syntax grammar declaration keywords", "tokens": 2000}
	case p.Server == "context7" && p.Tool == "resolve-library-id":
		args = map[string]any{"query": language + " language", "libraryName": language}
	case p.Tool == "firecrawl_search":
		args = map[string]any{"query": language + " programming language syntax grammar declaration reference", "limit": 3}
	case p.Tool == "search":
		args = map[string]any{"query": language + " programming language syntax grammar declaration reference"}
	default:
		return "", fmt.Errorf("provider %s:%s has no grammar query mapping", p.Server, p.Tool)
	}
	argJSON, err := json.Marshal(args)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "call", "tool-read",
		"--tool-name="+p.Server+":"+p.Tool,
		"--json_args="+string(argJSON),
		"--timeout", "30s", "-o", "json")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s:%s call failed: %w", p.Server, p.Tool, err)
	}
	return parseHubOutput(string(out)), nil
}

// context7ID maps a language to its Context7 library id (best-effort; the
// resolve-library-id tool is the fallback when this map misses).
func context7ID(language string) string {
	switch strings.ToLower(language) {
	case "go", "golang":
		return "/websites/go_lang"
	case "python":
		return "/websites/python"
	case "typescript":
		return "/microsoft/typescript"
	case "rust":
		return "/websites/rust_lang"
	case "csharp", "c#":
		return "/microsoft/dotnet"
	case "java":
		return "/websites/oracle_java"
	case "c":
		return "/websites/cppreference"
	case "blood":
		return "/anomalyco/blood"
	}
	return ""
}

// parseHubOutput extracts the text from the hub's JSON output (the
// {"content":[{"text":"..."}],"isError":false} shape).
func parseHubOutput(out string) string {
	var resp struct {
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		return out
	}
	if resp.IsError || len(resp.Content) == 0 {
		return out
	}
	var b strings.Builder
	for _, c := range resp.Content {
		b.WriteString(c.Text)
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String())
}

// BestGuessGrammar returns the built-in grammar profile for a language — the
// engine's fallback when no hub/provider is available. It also records what
// the agent directed (direction), so the fallback is never blind.
func BestGuessGrammar(language, direction string) (TargetGrammar, string) {
	g, ok := Grammars(language)
	if !ok {
		// Unknown target: synthesize a minimal profile from the direction.
		g = TargetGrammar{
			Name:        language,
			Extension:   "." + strings.ToLower(language),
			CommentLine: "//",
			Indent:      "    ",
			Notes:       "best guess from agent direction (no hub context available)",
		}
	}
	note := "best guess: built-in grammar profile"
	if direction != "" {
		note += " + agent direction: " + direction
	}
	return g, note
}