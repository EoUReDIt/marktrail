package markdown

import (
	"strings"
	"testing"

	"marktrail/internal/types"
)

func entryWithOutputs(outputs ...string) types.Frontmatter {
	code := 0
	fm := types.Frontmatter{ID: "CHG-001", Slug: "x", Title: "x", Status: types.StatusActive, Actor: types.ActorClaude}
	for _, o := range outputs {
		fm.Checks = append(fm.Checks, types.CheckResult{ID: "t", Name: "t", Command: "go test", Status: "passed", ExitCode: &code, Output: o, RanAt: "2026-12-23T00:00:00.000Z"})
	}
	return fm
}

func TestMultiLineCheckOutputRoundTrip(t *testing.T) {
	outputs := []string{
		"ok  \tpkg/a\t0.1s\r\nok  \tpkg/b: \"cached\"\n",
		"first\nsecond",
		`C:\new\table \n literal`,
	}
	e, err := ParseChangeMarkdown(RenderChangeMarkdown(entryWithOutputs(outputs...), "intent", ""), "x.md")
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Frontmatter.Checks) != len(outputs) {
		t.Fatalf("checks = %d", len(e.Frontmatter.Checks))
	}
	for i, c := range e.Frontmatter.Checks {
		if c.Output != outputs[i] || c.RanAt == "" {
			t.Errorf("check %d: output %q ranAt %q", i, c.Output, c.RanAt)
		}
	}
}

func TestParsesRawMultiLineOutput(t *testing.T) {
	raw := RenderChangeMarkdown(entryWithOutputs("PLACEHOLDER"), "intent", "")
	// What the old writer produced: quoted, with real newlines inside.
	raw = strings.Replace(raw, "output: PLACEHOLDER", "output: \"ok: a\nok: \\\"b\\\"\"", 1)
	e, err := ParseChangeMarkdown(raw, "x.md")
	if err != nil {
		t.Fatal(err)
	}
	c := e.Frontmatter.Checks[0]
	if c.Output != "ok: a\nok: \"b\"" || c.RanAt == "" {
		t.Errorf("output %q ranAt %q", c.Output, c.RanAt)
	}
}
