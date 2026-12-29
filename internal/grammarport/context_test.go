package grammarport

import "testing"

func TestBestGuessGrammarKnownTarget(t *testing.T) {
	g, note := BestGuessGrammar(TargetGo, "")
	if g.Name != TargetGo {
		t.Errorf("profile = %q, want %q", g.Name, TargetGo)
	}
	if note == "" {
		t.Error("note should not be empty")
	}
}

func TestBestGuessGrammarUnknownTargetWithDirection(t *testing.T) {
	g, note := BestGuessGrammar("cobol", "COBOL with division headers")
	if g.Name != "cobol" {
		t.Errorf("profile = %q, want cobol", g.Name)
	}
	if g.Extension != ".cobol" {
		t.Errorf("extension = %q, want .cobol", g.Extension)
	}
	if !contains(note, "COBOL with division headers") {
		t.Errorf("note should carry the agent direction: %q", note)
	}
	if !contains(note, "best guess") {
		t.Errorf("note should say best guess: %q", note)
	}
}

func TestDetectProvidersNoHub(t *testing.T) {
	// With no hub reachable the status must report the fallback (the hub is
	// not running in the test environment; if it IS running this test still
	// passes because it only checks the shape).
	st := DetectProviders()
	if st.HubEndpoint != HubEndpoint {
		t.Errorf("endpoint = %q, want %q", st.HubEndpoint, HubEndpoint)
	}
	if !st.HubUp && st.Fallback == "" {
		t.Error("hub down must carry a fallback reason")
	}
	if st.HubUp && len(st.Providers) == 0 && st.Fallback == "" {
		t.Error("hub up with no providers must carry a fallback reason")
	}
}

func TestContext7IDMapping(t *testing.T) {
	if id := context7ID("typescript"); id != "/microsoft/typescript" {
		t.Errorf("typescript id = %q", id)
	}
	if id := context7ID("blood"); id != "/anomalyco/blood" {
		t.Errorf("blood id = %q", id)
	}
	if id := context7ID("unknownlang"); id != "" {
		t.Errorf("unknown lang id = %q, want empty", id)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}