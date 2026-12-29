// Package bridge is the Marktrail v4.7 answer to "should Marktrail be an
// engine, and how does MCP fit in?"
//
// The short answer, encoded here:
//
//   - Marktrail already IS an engine. internal/engine is the single place
//     where ledger state changes (start/sync/verify/submit/land/reopen,
//     trust, repair, migrate) and where the guardrails live
//     (humanOnlyLand, hash-bound trusted checks, the ledger lock). Every
//     interface — CLI, web UI, tray, plugins, hooks — is a thin client of
//     that engine. Nothing about v4.7 changes that.
//
//   - MCP stays hidden behind the CLI. Marktrail removed its own MCP
//     registration in v4.6 (the serena "ide setup" path is gone); v4.7
//     keeps that decision and makes the boundary explicit: Marktrail never
//     starts an MCP server and never registers one with a client. When an
//     agent needs a code graph, it calls "marktrail code ..." (codeport),
//     which wraps the cgc CLI. The engine is the engine; MCP is a protocol
//     other tools may speak, not something Marktrail embeds.
//
//   - What Marktrail CAN do is hand out the configuration a client needs to
//     reach an MCP server that already exists elsewhere (for example the
//     user's MCPProxy hub). "bridge mcp-config" prints that JSON; it never
//     writes into a client's config and never launches a server. That is the
//     whole "bridge": configuration text, produced on demand, behind the
//     CLI.
package bridge

import (
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"strings"
	"time"
)

// MCPConfig is the mcpServers JSON block Marktrail would recommend for a
// client that wants the user's local MCP hub (MCPProxy) — printed, never
// installed.
type MCPConfig struct {
	// Servers maps client config keys to server definitions.
	Servers map[string]mcpServerEntry `json:"mcpServers"`
	// Note explains what this is and why Marktrail does not apply it.
	Note string `json:"note"`
}

type mcpServerEntry struct {
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

// HubEndpoint is the local MCPProxy hub address Marktrail documents.
const HubEndpoint = "http://127.0.0.1:8089/mcp"

// Status is the bridge assessment: is Marktrail an engine, is MCP exposed,
// what would a client need.
type Status struct {
	// Engine reports the engine's role (always "engine" — the ledger state
	// machine with the guardrails).
	Engine string `json:"engine"`
	// MCPExposed reports whether Marktrail starts or registers any MCP
	// server (always false since v4.6).
	MCPExposed bool `json:"mcpExposed"`
	// CLIOnly reports that agents reach everything through the CLI.
	CLIOnly bool `json:"cliOnly"`
	// CodeReader names the code-graph reader and how it is reached.
	CodeReader string `json:"codeReader"`
	// HubReachable reports whether the local MCP hub endpoint answers (best
	// effort; false when nothing is listening).
	HubReachable bool `json:"hubReachable"`
	// Note is the one-paragraph explanation.
	Note string `json:"note"`
}

// Assess builds the Status report.
func Assess() Status {
	st := Status{
		Engine:     "engine",
		MCPExposed: false,
		CLIOnly:    true,
		CodeReader: "codegraphcontext via 'marktrail code' (CLI wrapper; MCP stays hidden)",
		Note: "Marktrail is an engine: internal/engine owns ledger state and the " +
			"guardrails, and every interface (CLI, web UI, tray, plugins) is a thin " +
			"client. MCP is not embedded and never registered by Marktrail; agents " +
			"use the CLI. 'bridge mcp-config' prints the config a client needs for an " +
			"external hub (e.g. MCPProxy) but never writes it anywhere.",
	}
	st.HubReachable = hubReachable()
	return st
}

// hubReachable probes the local MCP hub endpoint with a 1s timeout. A TCP
// dial is enough; Marktrail never speaks MCP here.
func hubReachable() bool {
	conn, err := net.DialTimeout("tcp", "127.0.0.1:8089", time.Second)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// ConfigJSON returns the recommended mcpServers block as JSON text.
func ConfigJSON() (string, error) {
	cfg := MCPConfig{
		Servers: map[string]mcpServerEntry{
			"mcpproxy": {
				Command: "npx",
				Args:    []string{"-y", "@smart-mcp-proxy/mcp-proxy-go", "--endpoint", HubEndpoint},
			},
		},
		Note: "Printed by 'marktrail bridge mcp-config'. Marktrail does not write " +
			"this into any client config and does not start any MCP server. Merge it " +
			"into your client's mcpServers block yourself, or use the CLI instead.",
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// CheckReports runs a read-only probe of the local toolchain state relevant
// to the bridge: whether the hub is up and whether cgc is installed. Used by
// "marktrail bridge status --json" details.
func CheckReports() map[string]string {
	out := map[string]string{}
	if hubReachable() {
		out["mcpproxy-hub"] = "reachable at " + HubEndpoint
	} else {
		out["mcpproxy-hub"] = "not reachable (nothing listening on 127.0.0.1:8089)"
	}
	if p, err := exec.LookPath("cgc"); err == nil {
		out["cgc"] = "installed at " + p
	} else {
		out["cgc"] = "not installed (marktrail code commands will print an install hint)"
	}
	return out
}

// EnsureNoMCPFiles is a guard helper: it reports whether any MCP server
// definition files exist inside a ledger's .changes/ folder (they should
// not — MCP lives outside Marktrail). Returns the offending paths.
func EnsureNoMCPFiles(changesDir string) []string {
	entries, err := os.ReadDir(changesDir)
	if err != nil {
		return nil
	}
	var found []string
	for _, e := range entries {
		name := strings.ToLower(e.Name())
		if strings.Contains(name, "mcp") {
			found = append(found, changesDir+string(os.PathSeparator)+e.Name())
		}
	}
	return found
}
