// Package grammarport is the Marktrail v4.19 grammar engine: the language
// grammar converter that was a PENDING stage of the Blood pipeline
// (blood/design.blood proof -> grammar engine -> release build).
//
// Design rule: all languages are the same. Every language gives meaning
// through syntax and structure, so ONE grammar model serves every
// direction of conversion. The engine holds two features:
//
//   - BloodGraph: reads a codebase or files written in another language and
//     converts them entirely into Blood (.blood files under blood/graph/).
//     The source language is described by a grammar profile (keywords,
//     comment markers, function/struct/enum patterns) — no compiler for the
//     source language is ever vendored.
//   - BloodExport: transcribes Blood files or apps into the targeted
//     language. The target language is described by a grammar profile that
//     maps Blood forms (namespace, pub fn, struct, enum, impl, test, ...)
//     onto the target's syntax; Blood forms the profile cannot express are
//     preserved as comments, never silently dropped.
//
// The engine is deterministic and offline: no external tool is required for
// conversion itself (the blood CLI remains the external proof component).
// `marktrail blood grammar <bloodgraph|export|languages>` exposes it; the
// `grammar-engine` pipeline stage reports implemented once the engine runs.
package grammarport

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// EngineName is the identifier of the grammar engine feature.
const EngineName = "grammar-engine"

// Target is one supported target language for Blood export, keyed by its
// canonical name.
const (
	TargetGo      = "go"
	TargetPython  = "python"
	TargetTypeS   = "typescript"
	TargetRust    = "rust"
	TargetCSharp  = "csharp"
	TargetJava    = "java"
	TargetC       = "c"
	TargetBlood   = "blood"
	TargetJSON    = "json"
)

// AllTargets lists the export targets in help order.
var AllTargets = []string{
	TargetGo, TargetPython, TargetTypeS, TargetRust, TargetCSharp,
	TargetJava, TargetC, TargetBlood, TargetJSON,
}

// TargetAliases maps friendly names/aliases onto a canonical target.
var TargetAliases = map[string]string{
	"ts": TargetTypeS, "js": TargetTypeS, "javascript": TargetTypeS,
	"py": TargetPython, "python3": TargetPython,
	"golang": TargetGo,
	"rs":     TargetRust,
	"cs":     TargetCSharp, "c#": TargetCSharp, "dotnet": TargetCSharp,
	"json": TargetJSON,
	"graph": TargetBlood,
}

// ResolveTarget maps a raw target name (any casing, with aliases) to a
// canonical target. ok is false for an unknown name.
func ResolveTarget(raw string) (string, bool) {
	key := strings.ToLower(strings.TrimSpace(raw))
	if key == "" {
		return "", false
	}
	if can := TargetAliases[key]; can != "" {
		return can, true
	}
	for _, t := range AllTargets {
		if t == key {
			return t, true
		}
	}
	return "", false
}

// TargetGrammar is the grammar profile of a target language: how one language
// gives meaning through syntax and structure. A profile is data, not code —
// every language is described the same way, which is what makes the engine
// language agnostic.
type TargetGrammar struct {
	Name        string   `json:"name"`
	Extension   string   `json:"extension"`   // file extension including the dot
	CommentLine string   `json:"commentLine"` // line-comment marker
	Indent      string   `json:"indent"`      // one indent unit
	Keywords    []string `json:"keywords"`    // reserved words (name clashes get suffixed)
	// Notes is a one-line description of the profile (docs/hints).
	Notes string `json:"notes"`
}

// Grammars returns the grammar profile for a canonical target.
func Grammars(target string) (TargetGrammar, bool) {
	g, ok := grammarProfiles[target]
	return g, ok
}

// grammarProfiles holds one profile per target language. Keywords are the
// reserved words a Blood identifier must never collide with; they are used to
// sanitize names during export.
var grammarProfiles = map[string]TargetGrammar{
	TargetGo: {
		Name: TargetGo, Extension: ".go", CommentLine: "//", Indent: "\t",
		Keywords: []string{"break", "default", "func", "interface", "select", "case", "defer", "go", "map", "struct", "chan", "else", "goto", "package", "switch", "const", "fallthrough", "if", "range", "type", "continue", "for", "import", "return", "var"},
		Notes:    "type/interface/struct declarations; methods on *Receiver",
	},
	TargetPython: {
		Name: TargetPython, Extension: ".py", CommentLine: "#", Indent: "    ",
		Keywords: []string{"False", "None", "True", "and", "as", "assert", "async", "await", "break", "class", "continue", "def", "del", "elif", "else", "except", "finally", "for", "from", "global", "if", "import", "in", "is", "lambda", "nonlocal", "not", "or", "pass", "raise", "return", "try", "while", "with", "yield"},
		Notes:    "indentation-scoped; class/def declarations",
	},
	TargetTypeS: {
		Name: TargetTypeS, Extension: ".ts", CommentLine: "//", Indent: "    ",
		Keywords: []string{"break", "case", "catch", "class", "const", "continue", "debugger", "default", "delete", "do", "else", "enum", "export", "extends", "false", "finally", "for", "function", "if", "import", "in", "instanceof", "new", "null", "return", "super", "switch", "this", "throw", "true", "try", "typeof", "var", "void", "while", "with", "as", "implements", "interface", "let", "package", "private", "protected", "public", "static", "yield"},
		Notes:    "export/namespace scoping; class + interface declarations",
	},
	TargetRust: {
		Name: TargetRust, Extension: ".rs", CommentLine: "//", Indent: "    ",
		Keywords: []string{"as", "async", "await", "break", "const", "continue", "crate", "dyn", "else", "enum", "extern", "false", "fn", "for", "if", "impl", "in", "let", "loop", "match", "mod", "move", "mut", "pub", "ref", "return", "self", "Self", "static", "struct", "super", "trait", "true", "type", "unsafe", "use", "where", "while"},
		Notes:    "pub/fn/struct/enum/trait/impl declarations",
	},
	TargetCSharp: {
		Name: TargetCSharp, Extension: ".cs", CommentLine: "//", Indent: "    ",
		Keywords: []string{"abstract", "as", "base", "bool", "break", "byte", "case", "catch", "char", "checked", "class", "const", "continue", "decimal", "default", "delegate", "do", "double", "else", "enum", "event", "explicit", "extern", "false", "finally", "fixed", "float", "for", "foreach", "goto", "if", "implicit", "in", "int", "interface", "internal", "is", "lock", "long", "namespace", "new", "null", "object", "operator", "out", "override", "params", "private", "protected", "public", "readonly", "ref", "return", "sbyte", "sealed", "short", "sizeof", "stackalloc", "static", "string", "struct", "switch", "this", "throw", "true", "try", "typeof", "uint", "ulong", "unchecked", "unsafe", "ushort", "using", "virtual", "void", "volatile", "while"},
		Notes:    "namespace/class declarations; members inside braces",
	},
	TargetJava: {
		Name: TargetJava, Extension: ".java", CommentLine: "//", Indent: "    ",
		Keywords: []string{"abstract", "assert", "boolean", "break", "byte", "case", "catch", "char", "class", "const", "continue", "default", "do", "double", "else", "enum", "extends", "final", "finally", "float", "for", "goto", "if", "implements", "import", "instanceof", "int", "interface", "long", "native", "new", "package", "private", "protected", "public", "return", "short", "static", "strictfp", "super", "switch", "synchronized", "this", "throw", "throws", "transient", "try", "void", "volatile", "while"},
		Notes:    "package/class declarations; public members",
	},
	TargetC: {
		Name: TargetC, Extension: ".c", CommentLine: "//", Indent: "    ",
		Keywords: []string{"auto", "break", "case", "char", "const", "continue", "default", "do", "double", "else", "enum", "extern", "float", "for", "goto", "if", "inline", "int", "long", "register", "restrict", "return", "short", "signed", "sizeof", "static", "struct", "switch", "typedef", "union", "unsigned", "void", "volatile", "while"},
		Notes:    "typedef/struct declarations; functions with prototypes",
	},
	TargetBlood: {
		Name: TargetBlood, Extension: ".blood", CommentLine: "//", Indent: "    ",
		Keywords: nil, // Blood is the source grammar of the engine itself.
		Notes:    "the engine's native form (BloodGraph output; export to Blood is a no-op transcription)",
	},
	TargetJSON: {
		Name: TargetJSON, Extension: ".json", CommentLine: "", Indent: "  ",
		Keywords: nil,
		Notes:    "declarations as structured data (no comments; JSON has none)",
	},
}

// SourceGrammar is the grammar profile of a SOURCE language for bloodgraph:
// how to recognize the language's declarations so its structure can be read
// and converted entirely into Blood.
type SourceGrammar struct {
	Name          string   `json:"name"`
	Extensions    []string `json:"extensions"`    // recognized file extensions
	CommentLine   string   `json:"commentLine"`   // line-comment marker
	CommentBlock  [2]string `json:"commentBlock"` // block-comment open/close
	FnPattern     string   `json:"fnPattern"`     // human description of the fn rule
	StructPattern string   `json:"structPattern"`
	EnumPattern   string   `json:"enumPattern"`
	KeywordSet    string   `json:"keywordSet"` // which keyword list the scanner uses
}

// DefaultSourceGrammars returns the built-in source grammars bloodgraph
// recognizes. A source grammar is data: adding a language is adding a
// profile, never vendoring a compiler.
func DefaultSourceGrammars() map[string]SourceGrammar {
	return map[string]SourceGrammar{
		TargetGo: {
			Name: TargetGo, Extensions: []string{".go"},
			CommentLine: "//", CommentBlock: [2]string{"/*", "*/"},
			FnPattern:     "func name(args) returnType { ... }",
			StructPattern: "type Name struct { ... }",
			EnumPattern:   "const ( NAME iota ... )",
			KeywordSet:    "go",
		},
		TargetPython: {
			Name: TargetPython, Extensions: []string{".py"},
			CommentLine: "#", CommentBlock: [2]string{"", ""},
			FnPattern:     "def name(args):",
			StructPattern: "class Name:",
			EnumPattern:   "class Name(Enum):",
			KeywordSet:    "python",
		},
		TargetTypeS: {
			Name: TargetTypeS, Extensions: []string{".ts", ".tsx", ".js", ".jsx", ".mts", ".cts"},
			CommentLine: "//", CommentBlock: [2]string{"/*", "*/"},
			FnPattern:     "function name(args) { ... } | const name = (args) => { ... }",
			StructPattern: "interface Name { ... } | class Name { ... } | type Name = { ... }",
			EnumPattern:   "enum Name { ... }",
			KeywordSet:    "typescript",
		},
		TargetRust: {
			Name: TargetRust, Extensions: []string{".rs"},
			CommentLine: "//", CommentBlock: [2]string{"/*", "*/"},
			FnPattern:     "fn name(args) -> T { ... } | pub fn ...",
			StructPattern: "struct Name { ... }",
			EnumPattern:   "enum Name { ... }",
			KeywordSet:    "rust",
		},
		TargetCSharp: {
			Name: TargetCSharp, Extensions: []string{".cs"},
			CommentLine: "//", CommentBlock: [2]string{"/*", "*/"},
			FnPattern:     "T Name(args) { ... } (inside a class/struct)",
			StructPattern: "class Name { ... } | struct Name { ... }",
			EnumPattern:   "enum Name { ... }",
			KeywordSet:    "csharp",
		},
		TargetJava: {
			Name: TargetJava, Extensions: []string{".java"},
			CommentLine: "//", CommentBlock: [2]string{"/*", "*/"},
			FnPattern:     "T name(args) { ... } (inside a class)",
			StructPattern: "class Name { ... } | interface Name { ... }",
			EnumPattern:   "enum Name { ... }",
			KeywordSet:    "java",
		},
		TargetC: {
			Name: TargetC, Extensions: []string{".c", ".h"},
			CommentLine: "//", CommentBlock: [2]string{"/*", "*/"},
			FnPattern:     "T name(args); | T name(args) { ... }",
			StructPattern: "struct Name { ... } | typedef struct { ... } Name;",
			EnumPattern:   "enum Name { ... }",
			KeywordSet:    "c",
		},
	}
}

// DetectSource infers the source grammar for a file path (by extension).
// Returns the canonical language name and ok=false when the extension is not
// recognized by any built-in source grammar.
func DetectSource(path string) (string, bool) {
	ext := strings.ToLower(filepath.Ext(path))
	for name, g := range DefaultSourceGrammars() {
		for _, e := range g.Extensions {
			if e == ext {
				return name, true
			}
		}
	}
	return "", false
}

// SourceKeywords returns the scanner keyword set for a source language.
func SourceKeywords(lang string) []string {
	switch lang {
	case TargetGo:
		return []string{"package", "import", "func", "type", "struct", "interface", "const", "var", "return", "if", "else", "for", "range", "switch", "case", "default", "go", "defer", "chan", "map", "select", "break", "continue", "fallthrough", "goto"}
	case TargetPython:
		return []string{"def", "class", "import", "from", "return", "if", "elif", "else", "for", "while", "try", "except", "finally", "with", "as", "pass", "break", "continue", "lambda", "yield", "global", "nonlocal", "assert", "raise", "del", "in", "not", "and", "or", "is", "None", "True", "False"}
	case TargetTypeS:
		return []string{"function", "const", "let", "var", "class", "interface", "type", "enum", "import", "export", "default", "return", "if", "else", "for", "while", "switch", "case", "break", "continue", "new", "this", "super", "typeof", "instanceof", "in", "of", "void", "delete", "try", "catch", "finally", "throw", "async", "await", "yield", "extends", "implements", "public", "private", "protected", "static", "readonly", "namespace", "declare", "abstract"}
	case TargetRust:
		return []string{"fn", "struct", "enum", "trait", "impl", "mod", "use", "pub", "crate", "self", "Self", "super", "where", "async", "await", "move", "mut", "ref", "const", "static", "let", "if", "else", "for", "while", "loop", "match", "return", "break", "continue", "type", "unsafe", "extern", "dyn", "in", "as"}
	case TargetCSharp:
		return []string{"namespace", "using", "class", "struct", "interface", "enum", "record", "public", "private", "protected", "internal", "static", "readonly", "const", "void", "var", "return", "if", "else", "for", "foreach", "while", "do", "switch", "case", "default", "break", "continue", "try", "catch", "finally", "throw", "new", "this", "base", "override", "virtual", "abstract", "sealed", "partial", "async", "await", "yield", "get", "set", "value"}
	case TargetJava:
		return []string{"package", "import", "class", "interface", "enum", "record", "public", "private", "protected", "static", "final", "abstract", "extends", "implements", "void", "var", "return", "if", "else", "for", "while", "do", "switch", "case", "default", "break", "continue", "try", "catch", "finally", "throw", "throws", "new", "this", "super", "instanceof", "synchronized", "volatile", "transient", "native", "strictfp"}
	case TargetC:
		return []string{"typedef", "struct", "union", "enum", "sizeof", "static", "extern", "const", "volatile", "register", "inline", "restrict", "return", "if", "else", "for", "while", "do", "switch", "case", "default", "break", "continue", "goto"}
	}
	return nil
}

// LanguageInfo is one row of `marktrail blood grammar languages`.
type LanguageInfo struct {
	Kind       string   `json:"kind"` // target|source
	Name       string   `json:"name"`
	Extension  string   `json:"extension,omitempty"`
	Extensions []string `json:"extensions,omitempty"`
	Comment    string   `json:"comment,omitempty"`
	Notes      string   `json:"notes,omitempty"`
}

// Languages lists every language the engine knows: the export targets (with
// their grammar profiles) and the bloodgraph source grammars.
func Languages() []LanguageInfo {
	out := make([]LanguageInfo, 0, len(AllTargets)+8)
	for _, t := range AllTargets {
		g := grammarProfiles[t]
		out = append(out, LanguageInfo{Kind: "target", Name: t, Extension: g.Extension, Comment: g.CommentLine, Notes: g.Notes})
	}
	for name, g := range DefaultSourceGrammars() {
		out = append(out, LanguageInfo{Kind: "source", Name: name, Extensions: g.Extensions, Comment: g.CommentLine, Notes: g.FnPattern + " / " + g.StructPattern + " / " + g.EnumPattern})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Status is the grammar engine's pipeline status: the engine is implemented
// once the feature runs (the release build after it stays blocked until the
// toolchain is verified, per CHG-070).
type Status struct {
	Implemented bool     `json:"implemented"`
	Targets     []string `json:"targets"`
	Sources     []string `json:"sources"`
	Message     string   `json:"message"`
}

// Status reports the engine state for the pipeline stage.
func Status_() Status {
	return Status{
		Implemented: true,
		Targets:     AllTargets,
		Sources:     sourceNames(),
		Message:     "Grammar engine implemented: bloodgraph (source language -> Blood) + blood export (Blood -> target language). All languages are the same: syntax + structure give meaning.",
	}
}

func sourceNames() []string {
	names := make([]string, 0, 8)
	for name := range DefaultSourceGrammars() {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// ErrUnknownTarget is the error for an unsupported export target.
func ErrUnknownTarget(raw string) error {
	return fmt.Errorf("unknown export target %q — use one of: %s", raw, strings.Join(AllTargets, ", "))
}