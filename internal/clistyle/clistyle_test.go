package clistyle

import (
	"strings"
	"testing"
)

func TestPaintRespectsNoColor(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("MARKTRAIL_NO_COLOR", "")
	t.Setenv("TERM", "")
	if !Enabled() {
		t.Fatal("color should be enabled by default (NO_COLOR/TERM/MARKTRAIL_NO_COLOR all empty)")
	}
	if got := Heading("Title"); !strings.Contains(got, "Title") {
		t.Errorf("Heading should contain the text: %q", got)
	}

	t.Setenv("NO_COLOR", "1")
	if Enabled() {
		t.Error("NO_COLOR=1 should disable color")
	}
	if got := Heading("Title"); strings.Contains(got, "\x1b") {
		t.Errorf("NO_COLOR should strip escapes: %q", got)
	}

	t.Setenv("NO_COLOR", "")
	t.Setenv("MARKTRAIL_NO_COLOR", "1")
	if Enabled() {
		t.Error("MARKTRAIL_NO_COLOR=1 should disable color")
	}

	t.Setenv("MARKTRAIL_NO_COLOR", "")
	t.Setenv("TERM", "dumb")
	if Enabled() {
		t.Error("TERM=dumb should disable color")
	}
}

func TestStrip(t *testing.T) {
	cases := []struct{ in, want string }{
		{"\x1b[31mred\x1b[0m", "red"},
		{"\x1b[1m\x1b[36mboth\x1b[0m", "both"},
		{"plain", "plain"},
		{"", ""},
		{"a\x1b[0mb", "ab"},
	}
	for _, c := range cases {
		if got := Strip(c.in); got != c.want {
			t.Errorf("Strip(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestTrimEscapeAware(t *testing.T) {
	// Whitespace around an escape sequence must be trimmed, the sequence kept.
	in := "  \x1b[31mred\x1b[0m  "
	got := Trim(in)
	if got != "\x1b[31mred\x1b[0m" {
		t.Errorf("Trim(%q) = %q, want %q", in, got, "\x1b[31mred\x1b[0m")
	}
	if got := Trim("  plain  "); got != "plain" {
		t.Errorf("Trim plain = %q, want %q", got, "plain")
	}
	if got := Trim("\x1b[0m"); got != "\x1b[0m" {
		t.Errorf("Trim escape-only = %q", got)
	}
}

func TestPadEndCountsPrintableOnly(t *testing.T) {
	// A styled label must pad to the same visible width as a plain one.
	plain := PadEnd("abc", 8)
	styled := PadEnd("\x1b[31mabc\x1b[0m", 8)
	if len(Strip(plain)) != 8 {
		t.Errorf("plain padded width = %d, want 8", len(Strip(plain)))
	}
	if len(Strip(styled)) != 8 {
		t.Errorf("styled padded width = %d, want 8", len(Strip(styled)))
	}
	if PadEnd("abcdefgh", 3) != "abcdefgh" {
		t.Error("PadEnd should not truncate")
	}
}

func TestStatusColorMapping(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("MARKTRAIL_NO_COLOR", "")
	t.Setenv("TERM", "")
	cases := map[string]string{
		"landed":    Green("x"),
		"submitted": Yellow("x"),
		"verified":  Blue("x"),
		"active":    Cyan("x"),
		"discarded": "x",
		"draft":     "x",
	}
	for status, want := range cases {
		if got := StatusColor(status)("x"); got != want {
			t.Errorf("StatusColor(%q) = %q, want %q", status, got, want)
		}
	}
}