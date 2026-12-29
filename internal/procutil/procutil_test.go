package procutil

import "testing"

// TestFirstLine verifies the version-line extractor.
func TestFirstLine(t *testing.T) {
	cases := []struct{ in, want string }{
		{"  0.6.15\r\nmore\r\n", "0.6.15"},
		{"single", "single"},
		{"", ""},
		{"  ", ""},
		{"line1\nline2", "line1"},
	}
	for _, c := range cases {
		if got := FirstLine(c.in); got != c.want {
			t.Errorf("FirstLine(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestVersionSuffix verifies the " v1.2.3" / "" rendering.
func TestVersionSuffix(t *testing.T) {
	if got := VersionSuffix("1.2.3"); got != " 1.2.3" {
		t.Errorf("VersionSuffix(1.2.3) = %q", got)
	}
	if got := VersionSuffix(""); got != "" {
		t.Errorf("VersionSuffix() = %q", got)
	}
}

// TestQuote verifies space/tab quoting.
func TestQuote(t *testing.T) {
	if got := Quote("abc"); got != "abc" {
		t.Errorf("Quote(abc) = %q", got)
	}
	if got := Quote("a b"); got != `"a b"` {
		t.Errorf("Quote(a b) = %q", got)
	}
	if got := Quote("a\tb"); got != `"a`+"\t"+`b"` {
		t.Errorf("Quote(a<TAB>b) = %q", got)
	}
}

// TestQuoteArgs verifies the joined command line.
func TestQuoteArgs(t *testing.T) {
	got := QuoteArgs(`C:\path with spaces\marktrail.exe`, "--root", `F:\proj`, "home")
	want := `"C:\path with spaces\marktrail.exe" --root F:\proj home`
	if got != want {
		t.Errorf("QuoteArgs = %q, want %q", got, want)
	}
}