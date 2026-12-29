package types

import "testing"

// TestValidActorQualifiedAgents verifies that v4.19 qualified agent identities
// (agent:<app>) round-trip as valid actors while never accepting an empty or
// malformed app name.
func TestValidActorQualifiedAgents(t *testing.T) {
	valid := []string{
		ActorHuman, ActorClaude, ActorCodex, ActorAgent,
		"agent:opencode", "agent:claude", "agent:codex", "agent:my-app_1.0",
	}
	for _, s := range valid {
		if !ValidActor(s) {
			t.Errorf("ValidActor(%q) = false, want true", s)
		}
	}
	invalid := []string{
		"", "Human", "unknown", "agent:", "agent: ", "agent:-bad", "agent:a:b",
		"human:opencode", "agent:app/name",
	}
	for _, s := range invalid {
		if ValidActor(s) {
			t.Errorf("ValidActor(%q) = true, want false", s)
		}
	}
}

// TestIsAgent verifies the single owner of the "is this an agent?" decision
// (v4.19, CHG-069 D3): everything except an explicit human is an agent, and a
// missing or unrecognized actor is an agent (Marktrail never defaults to human).
// Case-insensitive on purpose: a case-variant of "human" ("Human", "HUMAN") is
// never treated as an agent, matching the old bloodport.IsAgentActor behavior —
// an agent must not slip through as human via a case trick.
func TestIsAgent(t *testing.T) {
	agents := []string{
		ActorAgent, ActorClaude, ActorCodex,
		"agent:opencode", "agent:claude", "agent:my-app_1.0",
		"", "unknown",
	}
	for _, s := range agents {
		if !IsAgent(s) {
			t.Errorf("IsAgent(%q) = false, want true", s)
		}
	}
	humans := []string{ActorHuman, "HUMAN", " Human ", "Human"}
	for _, s := range humans {
		if IsAgent(s) {
			t.Errorf("IsAgent(%q) = true, want false", s)
		}
	}
}
