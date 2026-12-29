package engine

import (
	"strings"
	"testing"

	"marktrail/internal/types"
)

// newTestLedger initializes a fresh ledger in a temp dir and opens one
// active change, returning the root and the entry id. Used by the guardrail
// tests below.
func newTestLedger(t *testing.T) (root, id string) {
	t.Helper()
	root = t.TempDir()
	if _, err := InitLedger(root, "TestProject", "human", false); err != nil {
		t.Fatal(err)
	}
	entry, err := StartChange(root, "A change under test", "agent", "testing the guardrails", nil, nil, false, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	return root, entry.Frontmatter.ID
}

// TestLandChangeRefusesNonHuman verifies the humanOnlyLand guardrail: an
// agent actor cannot land a change, and the refusal names the guardrail.
func TestLandChangeRefusesNonHuman(t *testing.T) {
	root, id := newTestLedger(t)

	// Enable the guardrail explicitly (the default config has it on).
	cfg := readConfig(root)
	cfg.HumanOnlyLand = true
	if err := writeConfig(root, cfg); err != nil {
		t.Fatal(err)
	}

	if _, err := LandChange(root, id, "agent"); err == nil {
		t.Fatal("LandChange(agent) should be refused when humanOnlyLand is on")
	} else if !strings.Contains(err.Error(), "humanOnlyLand") {
		t.Errorf("refusal should name the guardrail, got: %v", err)
	}
}

// TestLandChangeAllowsHuman verifies the human actor CAN land (the guardrail
// only blocks non-humans).
func TestLandChangeAllowsHuman(t *testing.T) {
	root, id := newTestLedger(t)

	res, err := LandChange(root, id, "human")
	if err != nil {
		t.Fatalf("LandChange(human) should succeed: %v", err)
	}
	if res.Entry.Frontmatter.Status != types.StatusLanded {
		t.Errorf("status = %q, want landed", res.Entry.Frontmatter.Status)
	}
}

// TestSoftGateActiveForAgents verifies the v4.20 agent soft gate: active for
// agents from In Progress (active/verified) until approved/landed.
func TestSoftGateActiveForAgents(t *testing.T) {
	for _, status := range []string{types.StatusActive, types.StatusVerified, types.StatusSubmitted} {
		if !SoftGateActive("agent:opencode", status) {
			t.Errorf("SoftGateActive(agent, %s) = false, want true", status)
		}
	}
	for _, status := range []string{types.StatusLanded, types.StatusDiscarded} {
		if SoftGateActive("agent:opencode", status) {
			t.Errorf("SoftGateActive(agent, %s) = true, want false", status)
		}
	}
	// Humans are never soft-gated.
	for _, status := range []string{types.StatusActive, types.StatusVerified, types.StatusSubmitted} {
		if SoftGateActive("human", status) {
			t.Errorf("SoftGateActive(human, %s) = true, want false", status)
		}
	}
}

// TestSoftGateDirectiveNamesSection verifies each agent step carries a
// directive that names the section to check before moving forward.
func TestSoftGateDirectiveNamesSection(t *testing.T) {
	cases := map[string]string{
		types.StatusActive:    "intent",
		types.StatusVerified:  "diff",
		types.StatusSubmitted: "review notes",
	}
	for status, want := range cases {
		d := SoftGateDirective("agent:opencode", status)
		if !strings.Contains(d, want) {
			t.Errorf("directive for %s should mention %q, got: %q", status, want, d)
		}
		if !strings.Contains(d, "before moving forward") {
			t.Errorf("directive for %s should direct a self-check, got: %q", status, d)
		}
	}
	// Humans and terminal statuses get no directive.
	if d := SoftGateDirective("human", types.StatusActive); d != "" {
		t.Errorf("human should get no directive, got: %q", d)
	}
	if d := SoftGateDirective("agent:opencode", types.StatusLanded); d != "" {
		t.Errorf("landed should get no directive, got: %q", d)
	}
}

// TestHardGatePassedOnlyHumanFromSubmitted verifies the v4.20 hard gate:
// human only, and only from For Review (submitted).
func TestHardGatePassedOnlyHumanFromSubmitted(t *testing.T) {
	if !HardGatePassed("human", types.StatusSubmitted) {
		t.Error("hard gate should pass for human from submitted")
	}
	if HardGatePassed("agent:opencode", types.StatusSubmitted) {
		t.Error("hard gate should never pass for agents")
	}
	for _, status := range []string{types.StatusActive, types.StatusVerified, types.StatusLanded} {
		if HardGatePassed("human", status) {
			t.Errorf("hard gate should not pass from %s", status)
		}
	}
}

// TestLandChangeRefusalNamesHardGate verifies the v4.20 refusal message names
// the hard gate (For Review -> Approved), not just humanOnlyLand.
func TestLandChangeRefusalNamesHardGate(t *testing.T) {
	root, id := newTestLedger(t)

	if _, err := LandChange(root, id, "agent"); err == nil {
		t.Fatal("LandChange(agent) should be refused")
	} else if !strings.Contains(err.Error(), "humanOnlyLand") {
		t.Errorf("refusal should still name the guardrail, got: %v", err)
	} else if !strings.Contains(err.Error(), "For Review") || !strings.Contains(err.Error(), "Approved") {
		t.Errorf("refusal should name the hard gate (For Review -> Approved), got: %v", err)
	}
}

// TestUIGateModeDefaultsToDisable verifies the v4.8 gate-mode default: an
// empty or unknown uiGateMode normalizes to "disable", so existing ledgers
// keep the v4.7 workflow (Approve available on prepared entries) until they
// explicitly opt into enforcement.
func TestUIGateModeDefaultsToDisable(t *testing.T) {
	if got := types.NormalizeUIGateMode(""); got != types.UIGateDisable {
		t.Errorf("empty uiGateMode = %q, want disable", got)
	}
	if got := types.NormalizeUIGateMode("bogus"); got != types.UIGateDisable {
		t.Errorf("unknown uiGateMode = %q, want disable", got)
	}
	if got := types.NormalizeUIGateMode("enforce"); got != types.UIGateEnforce {
		t.Errorf("enforce uiGateMode = %q, want enforce", got)
	}
	if got := types.NormalizeUIGateMode("ENFORCE"); got != types.UIGateEnforce {
		t.Errorf("ENFORCE uiGateMode = %q, want enforce", got)
	}
}

// TestDefaultConfigUIGateModeDisabled verifies a fresh ledger defaults to the
// disable gate mode.
func TestDefaultConfigUIGateModeDisabled(t *testing.T) {
	cfg := defaultConfig("testproj")
	if cfg.UIGateMode != types.UIGateDisable {
		t.Errorf("default uiGateMode = %q, want disable", cfg.UIGateMode)
	}
}

// TestTrustCheckRefusesNonHuman verifies trust is human-only: an agent
// cannot grant or revoke command trust.
func TestTrustCheckRefusesNonHuman(t *testing.T) {
	root, _ := newTestLedger(t)

	// Add an untrusted check to the config so there is something to trust.
	cfg := readConfig(root)
	cfg.Checks = append(cfg.Checks, types.TrustedCheckConfig{
		ID: "unit", Name: "Unit tests", Command: "go test ./...",
	})
	if err := writeConfig(root, cfg); err != nil {
		t.Fatal(err)
	}

	if _, err := TrustCheck(root, "unit", true, "agent"); err == nil {
		t.Fatal("TrustCheck(agent) should be refused")
	} else if !strings.Contains(err.Error(), "human") {
		t.Errorf("refusal should name the human-only rule, got: %v", err)
	}

	// The human can trust it.
	if _, err := TrustCheck(root, "unit", true, "human"); err != nil {
		t.Fatalf("TrustCheck(human) should succeed: %v", err)
	}
	cfg = readConfig(root)
	for _, c := range cfg.Checks {
		if c.ID == "unit" && (!c.Trusted || c.TrustedHash == nil) {
			t.Error("check should be trusted after a human trust")
		}
	}
}

// TestSubmitChangeBlocksLanded verifies a landed entry cannot be re-submitted.
func TestSubmitChangeBlocksLanded(t *testing.T) {
	root, id := newTestLedger(t)

	if _, err := LandChange(root, id, "human"); err != nil {
		t.Fatal(err)
	}
	if _, err := SubmitChange(root, id, "agent"); err == nil {
		t.Fatal("SubmitChange on a landed entry should be refused")
	}
}

// TestSyncActiveFindsNewestActive verifies sync-active picks the newest
// active entry (the CLI's convenience path).
func TestSyncActiveFindsNewestActive(t *testing.T) {
	root, _ := newTestLedger(t)

	// Open a second entry; sync-active should target it (newest active).
	entry, err := StartChange(root, "Second change", "agent", "more work", nil, nil, false, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := SyncActive(root, "agent", false)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil {
		t.Fatal("SyncActive returned no entry")
	}
	if got.Frontmatter.ID != entry.Frontmatter.ID {
		t.Errorf("SyncActive targeted %s, want %s", got.Frontmatter.ID, entry.Frontmatter.ID)
	}
}

// TestReadEventsAppendOnly verifies the audit trail: events accumulate with
// actor + type, and ReadEvents returns them newest-first.
func TestReadEventsAppendOnly(t *testing.T) {
	root, id := newTestLedger(t)

	events := ReadEvents(root, 0)
	if len(events) == 0 {
		t.Fatal("a fresh ledger should already have events (init + start)")
	}
	// Every event carries an actor and a type.
	for _, e := range events {
		if e.Actor == "" {
			t.Errorf("event %s has no actor", e.ID)
		}
		if e.Type == "" {
			t.Errorf("event %s has no type", e.ID)
		}
	}
	// The newest event references the change we just started.
	last := events[0]
	if last.ChangeID == nil || *last.ChangeID != id {
		t.Errorf("newest event should reference %s, got %v", id, last.ChangeID)
	}
}

// TestListEntriesStatusFilter verifies the friendly-status mapping is applied
// at the engine level (pending = active + verified).
func TestListEntriesStatusFilter(t *testing.T) {
	root, id := newTestLedger(t)

	// Mark the entry verified so "pending" (active + verified) matches it.
	if _, err := SyncChange(root, id, "agent"); err != nil {
		t.Fatal(err)
	}
	// No checks configured -> VerifyChange cannot pass; set status directly
	// through the entry file is not allowed (engine owns it), so just verify
	// the filter accepts the friendly word and returns entries.
	entries := ListEntries(root, "pending")
	found := false
	for _, e := range entries {
		if e.Frontmatter.ID == id {
			found = true
		}
	}
	if !found {
		t.Errorf("ListEntries(pending) should include the active entry %s", id)
	}
}