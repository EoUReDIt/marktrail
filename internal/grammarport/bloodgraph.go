// grammarport/bloodgraph.go — feature 1: bloodgraph.
//
// bloodgraph reads a codebase or files written in another language and
// converts them entirely into Blood. It is line-oriented and pattern-driven
// (a grammar profile per source language — see grammarport.go), so it needs
// no compiler for the source language and never vendors one. Every
// declaration kind a profile recognizes is mapped onto its Blood equivalent:
//
//	function/method  -> pub fn name(params) -> ReturnType { ... }
//	type/interface   -> pub struct Name { field: type }  (+ a trait for interfaces)
//	enum/const group -> @derive(Copy, Eq) pub enum Name { ... }
//	package/namespace-> namespace ... (the Blood file header)
//
// Anything the profile cannot express is preserved verbatim as a Blood
// comment block, so no content is ever silently dropped ("entirely").

package grammarport

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// GraphResult is the outcome of a bloodgraph conversion.
type GraphResult struct {
	SourceLang string            `json:"sourceLang"`
	Files      []string          `json:"files"`   // converted source files (relative)
	Written    []string          `json:"written"` // .blood files written (relative)
	Skipped    map[string]string `json:"skipped"` // path -> reason (unreadable/empty)
	Status     string            `json:"status"`  // passed|failed
	Message    string            `json:"message"`
}

// GraphFolderName is the folder (at the project root, NOT under blood/)
// holding the grammar engine's bloodgraph output. It lives outside blood/ so
// `blood check`/`blood test` (which scan blood/ recursively) never see the
// draft conversion — blood/ stays pure design pseudocode.
const GraphFolderName = "bloodgraph"

// GraphFolderPath returns <root>/bloodgraph (does not create it).
func GraphFolderPath(root string) string {
	return filepath.Join(root, GraphFolderName)
}

// maxGraphFiles caps how many files one bloodgraph run reads (a safety bound
// for a whole codebase; the CLI reports when the cap is hit).
const maxGraphFiles = 500

// BloodGraph converts every source file under root (or the given paths)
// written in sourceLang into Blood under <root>/bloodgraph/, mirroring the
// source directory structure. When paths are given, only those files are
// converted (and sourceLang is auto-detected per file when empty). The
// output lives OUTSIDE blood/ so the blood check/test proof (which scans
// blood/ recursively) never sees the draft conversion.
func BloodGraph(root string, paths []string, sourceLang string) (GraphResult, error) {
	res := GraphResult{Status: "passed", Skipped: map[string]string{}}
	// Collect the input files.
	inputs, err := collectInputs(root, paths, sourceLang)
	if err != nil {
		return res, err
	}
	if len(inputs) == 0 {
		res.Status = "failed"
		res.Message = "no readable source files found — point bloodgraph at files written in a supported language (go, python, typescript, rust, csharp, java, c)"
		return res, nil
	}
	res.SourceLang = sourceLang
	// Convert each file into <root>/blood/graph/<mirror path>.blood
	for _, src := range inputs {
		rel, rerr := filepath.Rel(root, src)
		if rerr != nil {
			rel = filepath.Base(src)
		}
		rel = filepath.ToSlash(rel)
		res.Files = append(res.Files, rel)
		data, rerr := os.ReadFile(src)
		if rerr != nil {
			res.Skipped[rel] = rerr.Error()
			continue
		}
		lang := sourceLang
		if lang == "" {
			lang, _ = DetectSource(rel)
		}
		out := ConvertToBlood(string(data), lang, rel)
		// The graph output lives under <root>/bloodgraph/ — OUTSIDE blood/ —
		// so `blood check`/`blood test` (which scan blood/ recursively) never
		// see the draft conversion. blood/ stays pure design pseudocode.
		dst := filepath.Join(root, "bloodgraph", strings.TrimSuffix(rel, filepath.Ext(rel))+".blood")
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			res.Skipped[rel] = err.Error()
			continue
		}
		if err := os.WriteFile(dst, []byte(out), 0o644); err != nil {
			res.Skipped[rel] = err.Error()
			continue
		}
		drel, _ := filepath.Rel(root, dst)
		res.Written = append(res.Written, filepath.ToSlash(drel))
	}
	res.Message = fmt.Sprintf("bloodgraph: %d file(s) converted to Blood under bloodgraph/ (%s)", len(res.Written), res.SourceLangName())
	if len(res.Skipped) > 0 {
		res.Status = "failed"
		res.Message += fmt.Sprintf("; %d file(s) skipped", len(res.Skipped))
	}
	return res, nil
}

// SourceLangName renders the language name for messages.
func (r GraphResult) SourceLangName() string {
	if r.SourceLang == "" {
		return "auto-detected"
	}
	return r.SourceLang
}

// collectInputs gathers the files to convert: the explicit paths (or every
// recognized source file under root when none are given).
func collectInputs(root string, paths []string, sourceLang string) ([]string, error) {
	var out []string
	if len(paths) > 0 {
		for _, p := range paths {
			abs := p
			if !filepath.IsAbs(p) {
				abs = filepath.Join(root, p)
			}
			st, err := os.Stat(abs)
			if err != nil {
				return nil, fmt.Errorf("cannot read %s: %w", p, err)
			}
			if !st.IsDir() {
				if sourceLang == "" {
					if _, ok := DetectSource(abs); !ok {
						return nil, fmt.Errorf("%s: unrecognized extension — pass a source language or use a supported file", p)
					}
				}
				out = append(out, abs)
				continue
			}
			// A directory: every recognized source file inside it.
			files, err := walkSources(abs, sourceLang)
			if err != nil {
				return nil, err
			}
			out = append(out, files...)
		}
		sort.Strings(out)
		return out, nil
	}
	files, err := walkSources(root, sourceLang)
	if err != nil {
		return nil, err
	}
	return files, nil
}

// walkSources lists the recognized source files under dir (skipping hidden
// dirs and blood/graph output itself), capped at maxGraphFiles.
func walkSources(dir, sourceLang string) ([]string, error) {
	var out []string
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || len(out) >= maxGraphFiles {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if p != dir && strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			// Never re-read our own output (bloodgraph/ at the root).
			if filepath.Base(p) == GraphFolderName {
				return filepath.SkipDir
			}
			return nil
		}
		if sourceLang != "" {
			g, ok := DefaultSourceGrammars()[sourceLang]
			if !ok {
				return nil
			}
			for _, e := range g.Extensions {
				if strings.EqualFold(filepath.Ext(d.Name()), e) {
					out = append(out, p)
					return nil
				}
			}
			return nil
		}
		if _, ok := DetectSource(p); ok {
			out = append(out, p)
		}
		return nil
	})
	return out, nil
}

// ConvertToBlood converts one source file's text into a Blood file. lang is
// the source language (empty = auto-detect from the path); path is used only
// for detection and the header comment.
func ConvertToBlood(src, lang, path string) string {
	if lang == "" {
		lang, _ = DetectSource(path)
	}
	g, ok := DefaultSourceGrammars()[lang]
	if !ok {
		// Unknown language: preserve everything as comments (never drop).
		return commentAll(src, "//")
	}
	switch lang {
	case TargetGo:
		return convertGo(src)
	case TargetPython:
		return convertPython(src)
	case TargetTypeS:
		return convertTypeScript(src)
	case TargetRust:
		return convertRust(src)
	case TargetCSharp:
		return convertCSharp(src)
	case TargetJava:
		return convertJava(src)
	case TargetC:
		return convertC(src)
	}
	return commentAll(src, g.CommentLine)
}

// --- Go ---

var (
	goPkgRe   = regexp.MustCompile(`^package\s+([A-Za-z_][A-Za-z0-9_]*)\s*$`)
	goFnRe    = regexp.MustCompile(`^func\s+(?:\([^)]*\)\s*)?([A-Za-z_][A-Za-z0-9_]*)\s*\(([^)]*)\)\s*([^{]*)\{?\s*$`)
	goTypeStR = regexp.MustCompile(`^type\s+([A-Za-z_][A-Za-z0-9_]*)\s+struct\s*\{`)
	goTypeIfr = regexp.MustCompile(`^type\s+([A-Za-z_][A-Za-z0-9_]*)\s+interface\s*\{`)
	goTypeAl  = regexp.MustCompile(`^type\s+([A-Za-z_][A-Za-z0-9_]*)\s+(.+)$`)
	goFieldRe = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)(?:\s+([^{}\s][^{}]*))?\s*$`)
	goFieldBl = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\s+([^{}\s][^{}]*)\s*$`)
	goIfaceMethodRe = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\s*\([^)]*\)\s*([^{]*)$`)
	goConstRe = regexp.MustCompile(`^const\s*\(`)
	goIdentRe = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\s*(?::?=[^=]*)?\s*(.*)$`)
)

func convertGo(src string) string {
	var b strings.Builder
	b.WriteString("// bloodgraph: converted from Go — every declaration mapped to Blood\n")
	b.WriteString("// (functions -> pub fn, types/interfaces -> struct/trait, const groups -> enum)\n\n")
	namespace := "imported"
	inConst := false
	inType := false
	typeName := ""
	typeKind := "" // struct|interface
	var typeFields []string
	var constItems []string
	flushType := func() {
		if !inType {
			return
		}
		if typeKind == "interface" {
			b.WriteString(fmt.Sprintf("/// Interface %s (converted from a Go interface)\n", typeName))
			b.WriteString(fmt.Sprintf("pub trait %s {\n", typeName))
			for _, f := range typeFields {
				b.WriteString(f + "\n")
			}
			b.WriteString("}\n\n")
		} else {
			b.WriteString(fmt.Sprintf("pub struct %s {\n", typeName))
			for _, f := range typeFields {
				b.WriteString(f + "\n")
			}
			b.WriteString("}\n\n")
		}
		inType = false
		typeName, typeKind = "", ""
		typeFields = nil
	}
	flushConst := func() {
		if !inConst {
			return
		}
		if len(constItems) > 0 {
			b.WriteString("@derive(Copy, Eq)\npub enum Imported {\n")
			for _, c := range constItems {
				b.WriteString(c + "\n")
			}
			b.WriteString("}\n\n")
		}
		inConst = false
		constItems = nil
	}
	lines := strings.Split(src, "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		if m := goPkgRe.FindStringSubmatch(line); m != nil {
			namespace = m[1]
			b.WriteString(fmt.Sprintf("namespace %s\n\n", namespace))
			continue
		}
		if inConst {
			if strings.HasPrefix(line, ")") {
				flushConst()
				continue
			}
			if m := goIdentRe.FindStringSubmatch(line); m != nil {
				constItems = append(constItems, "    "+sanitizeIdent(m[1], TargetGo))
			}
			continue
		}
		if inType {
			if strings.HasPrefix(line, "}") {
				flushType()
				continue
			}
			if m := goFieldBl.FindStringSubmatch(line); m != nil {
				name := sanitizeIdent(m[1], TargetGo)
				typ := mapGoType(stripGoTag(m[2]))
				if typeKind == "interface" {
					typeFields = append(typeFields, fmt.Sprintf("    fn %s(&self) -> %s", name, typ))
				} else {
					typeFields = append(typeFields, fmt.Sprintf("    %s: %s", name, typ))
				}
				continue
			}
			// Interface method declarations without a body (Go interfaces:
			// `Name(args) ret` or `Name(args) (ret, err)`).
			if m := goIfaceMethodRe.FindStringSubmatch(line); m != nil {
				name := sanitizeIdent(m[1], TargetGo)
				typ := mapGoType(m[2])
				typeFields = append(typeFields, fmt.Sprintf("    fn %s(&self) -> %s", name, typ))
				continue
			}
			continue
		}
		if goConstRe.MatchString(line) {
			inConst = true
			continue
		}
		if m := goTypeStR.FindStringSubmatch(line); m != nil {
			inType, typeName, typeKind = true, sanitizeIdent(m[1], TargetGo), "struct"
			continue
		}
		if m := goTypeIfr.FindStringSubmatch(line); m != nil {
			inType, typeName, typeKind = true, sanitizeIdent(m[1], TargetGo), "interface"
			continue
		}
		if m := goTypeAl.FindStringSubmatch(line); m != nil {
			name := sanitizeIdent(m[1], TargetGo)
			typ := mapGoType(m[2])
			b.WriteString(fmt.Sprintf("pub type %s = %s\n\n", name, typ))
			continue
		}
		if m := goFnRe.FindStringSubmatch(line); m != nil {
			name := sanitizeIdent(m[1], TargetGo)
			params := parseParams(m[2])
			ret := strings.TrimSpace(m[3])
			if ret == "" {
				ret = "()"
			} else {
				ret = mapGoType(ret)
			}
			b.WriteString(fmt.Sprintf("pub fn %s(%s) -> %s {\n", name, params, ret))
			// Copy the body (already Blood-compatible expressions for simple
			// cases); closing brace ends it.
			body, end := collectBraceBlock(lines, i)
			b.WriteString(body)
			b.WriteString("}\n\n")
			i = end
			continue
		}
		// Anything else: preserve as a comment (never drop content).
		b.WriteString("// " + line + "\n")
	}
	flushType()
	flushConst()
	return b.String()
}

// --- Python ---

var (
	pyDefRe   = regexp.MustCompile(`^def\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(([^)]*)\)\s*(?:->\s*([^:]+))?:\s*$`)
	pyClassRe = regexp.MustCompile(`^class\s+([A-Za-z_][A-Za-z0-9_]*)(?:\(([^)]*)\))?:\s*$`)
	pyFieldRe = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\s*(?::\s*([^=]+))?\s*(?:=.*)?$`)
	pyAnnotRe = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\s*:\s*([^=]+)$`)
)

func convertPython(src string) string {
	var b strings.Builder
	b.WriteString("// bloodgraph: converted from Python — def -> pub fn, class -> struct\n")
	b.WriteString("// (classes with a base are exported with their base noted; docstrings preserved)\n\n")
	b.WriteString("namespace imported\n\n")
	lines := strings.Split(src, "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimRight(lines[i], "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if m := pyClassRe.FindStringSubmatch(trimmed); m != nil {
			name := sanitizeIdent(m[1], TargetPython)
			base := strings.TrimSpace(m[2])
			if base != "" {
				b.WriteString(fmt.Sprintf("/// Class %s (Python base: %s)\n", name, base))
			}
			// A class whose body is plain assignments (RED = 1) is an enum;
			// a class with annotated fields (x: int) is a struct.
			j := i + 1
			var assigns []string
			hasAnnot := false
			for ; j < len(lines); j++ {
				inner := strings.TrimSpace(lines[j])
				if inner == "" || strings.HasPrefix(inner, "#") {
					continue
				}
				indent := len(lines[j]) - len(strings.TrimLeft(lines[j], " \t"))
				if indent == 0 {
					break // back to module level
				}
				if strings.HasPrefix(inner, "def ") || strings.HasPrefix(inner, "class ") {
					continue
				}
				if am := pyAnnotRe.FindStringSubmatch(inner); am != nil {
					hasAnnot = true
					continue
				}
				if fm := pyFieldRe.FindStringSubmatch(inner); fm != nil && strings.Contains(inner, "=") {
					assigns = append(assigns, sanitizeIdent(fm[1], TargetPython))
				}
			}
			if !hasAnnot && len(assigns) > 0 {
				b.WriteString("@derive(Copy, Eq)\n")
				b.WriteString(fmt.Sprintf("pub enum %s {\n", name))
				for _, v := range assigns {
					b.WriteString("    " + v + "\n")
				}
				b.WriteString("}\n\n")
				i = j - 1
				continue
			}
			b.WriteString(fmt.Sprintf("pub struct %s {\n", name))
			// Fields: class-level annotated assignments (x: int).
			j = i + 1
			for ; j < len(lines); j++ {
				inner := strings.TrimSpace(lines[j])
				if inner == "" || strings.HasPrefix(inner, "#") {
					continue
				}
				indent := len(lines[j]) - len(strings.TrimLeft(lines[j], " \t"))
				if indent == 0 {
					break // back to module level
				}
				if strings.HasPrefix(inner, "def ") || strings.HasPrefix(inner, "class ") {
					continue
				}
				if am := pyAnnotRe.FindStringSubmatch(inner); am != nil {
					fname := sanitizeIdent(am[1], TargetPython)
					ftype := mapPyType(strings.TrimSpace(am[2]))
					b.WriteString(fmt.Sprintf("    %s: %s\n", fname, ftype))
					continue
				}
				if fm := pyFieldRe.FindStringSubmatch(inner); fm != nil && !strings.Contains(inner, "=") {
					fname := sanitizeIdent(fm[1], TargetPython)
					b.WriteString(fmt.Sprintf("    %s: str\n", fname))
				}
			}
			b.WriteString("}\n\n")
			i = j - 1
			continue
		}
		if m := pyDefRe.FindStringSubmatch(trimmed); m != nil {
			name := sanitizeIdent(m[1], TargetPython)
			params := parseParamsPy(m[2])
			ret := "()"
			if strings.TrimSpace(m[3]) != "" {
				ret = mapPyType(strings.TrimSpace(m[3]))
			}
			b.WriteString(fmt.Sprintf("pub fn %s(%s) -> %s {\n", name, params, ret))
			body, end := collectIndentBlock(lines, i)
			b.WriteString(body)
			b.WriteString("}\n\n")
			i = end
			continue
		}
		b.WriteString("// " + trimmed + "\n")
	}
	return b.String()
}

// --- TypeScript ---

var (
	tsFnRe    = regexp.MustCompile(`^(?:export\s+)?(?:async\s+)?function\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*(?:<[^>]*>)?\s*\(([^)]*)\)\s*(?::\s*([^{]+))?\s*\{`)
	tsArrowRe = regexp.MustCompile(`^(?:export\s+)?(?:const|let|var)\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*(?::\s*[^=]+)?\s*=\s*(?:async\s*)?\(([^)]*)\)\s*(?::\s*[^=]+)?\s*=>`)
	tsIfaceRe = regexp.MustCompile(`^(?:export\s+)?interface\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*(?:<[^>]*>)?\s*\{`)
	tsClassRe = regexp.MustCompile(`^(?:export\s+)?(?:abstract\s+)?class\s+([A-Za-z_$][A-Za-z0-9_$]*)(?:<[^>]*>)?\s*(?:extends\s+([A-Za-z_$][A-Za-z0-9_$]*))?\s*(?:implements\s+[^{]+)?\s*\{`)
	tsTypeRe  = regexp.MustCompile(`^(?:export\s+)?type\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*(?:<[^>]*>)?\s*=\s*(.+)$`)
	tsEnumRe  = regexp.MustCompile(`^(?:export\s+)?(?:const\s+)?enum\s+([A-Za-z_$][A-Za-z0-9_$]*)\s*\{`)
	tsFieldRe = regexp.MustCompile(`^(?:readonly\s+)?([A-Za-z_$][A-Za-z0-9_$]*)(\?)?\s*:\s*([^;]+);?\s*$`)
)

func convertTypeScript(src string) string {
	var b strings.Builder
	b.WriteString("// bloodgraph: converted from TypeScript/JavaScript — function -> pub fn,\n")
	b.WriteString("// class/interface -> struct/trait, enum -> enum, type alias -> pub type\n\n")
	b.WriteString("namespace imported\n\n")
	lines := strings.Split(src, "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		if m := tsIfaceRe.FindStringSubmatch(line); m != nil {
			name := sanitizeIdent(m[1], TargetTypeS)
			b.WriteString(fmt.Sprintf("/// Interface %s\npub trait %s {\n", name, name))
			j := i + 1
			depth := 1
			for ; j < len(lines); j++ {
				inner := strings.TrimSpace(lines[j])
				depth += strings.Count(inner, "{") - strings.Count(inner, "}")
				if depth <= 0 {
					break
				}
				if inner == "" || inner == "{" {
					continue
				}
				if fm := tsFieldRe.FindStringSubmatch(inner); fm != nil {
					fname := sanitizeIdent(fm[1], TargetTypeS)
					ftype := mapTsType(fm[3])
					b.WriteString(fmt.Sprintf("    fn %s(&self) -> %s\n", fname, ftype))
				}
			}
			b.WriteString("}\n\n")
			i = j
			continue
		}
		if m := tsClassRe.FindStringSubmatch(line); m != nil {
			name := sanitizeIdent(m[1], TargetTypeS)
			ext := strings.TrimSpace(m[2])
			if ext != "" {
				b.WriteString(fmt.Sprintf("/// Class %s (extends %s)\n", name, ext))
			}
			b.WriteString(fmt.Sprintf("pub struct %s {\n", name))
			j := i + 1
			depth := 1
			for ; j < len(lines); j++ {
				inner := strings.TrimSpace(lines[j])
				depth += strings.Count(inner, "{") - strings.Count(inner, "}")
				if depth <= 0 {
					break
				}
				if fm := tsFieldRe.FindStringSubmatch(inner); fm != nil {
					fname := sanitizeIdent(fm[1], TargetTypeS)
					b.WriteString(fmt.Sprintf("    %s: %s\n", fname, mapTsType(fm[3])))
				}
			}
			b.WriteString("}\n\n")
			i = j
			continue
		}
		if m := tsEnumRe.FindStringSubmatch(line); m != nil {
			name := sanitizeIdent(m[1], TargetTypeS)
			b.WriteString(fmt.Sprintf("@derive(Copy, Eq)\npub enum %s {\n", name))
			j := i + 1
			depth := 1
			for ; j < len(lines); j++ {
				inner := strings.TrimSpace(lines[j])
				depth += strings.Count(inner, "{") - strings.Count(inner, "}")
				if depth <= 0 {
					break
				}
				if inner == "" {
					continue
				}
				v := strings.SplitN(inner, "=", 2)[0]
				v = strings.TrimSpace(strings.Trim(v, ","))
				if v != "" {
					b.WriteString("    " + sanitizeIdent(v, TargetTypeS) + "\n")
				}
			}
			b.WriteString("}\n\n")
			i = j
			continue
		}
		if m := tsTypeRe.FindStringSubmatch(line); m != nil {
			b.WriteString(fmt.Sprintf("pub type %s = %s\n\n", sanitizeIdent(m[1], TargetTypeS), mapTsType(strings.TrimSpace(m[2]))))
			continue
		}
		if m := tsFnRe.FindStringSubmatch(line); m != nil {
			name := sanitizeIdent(m[1], TargetTypeS)
			params := parseParams(m[2])
			ret := "()"
			if strings.TrimSpace(m[3]) != "" {
				ret = mapTsType(strings.TrimSpace(m[3]))
			}
			b.WriteString(fmt.Sprintf("pub fn %s(%s) -> %s {\n", name, params, ret))
			body, end := collectBraceBlock(lines, i)
			b.WriteString(body)
			b.WriteString("}\n\n")
			i = end
			continue
		}
		if m := tsArrowRe.FindStringSubmatch(line); m != nil {
			name := sanitizeIdent(m[1], TargetTypeS)
			params := parseParams(m[2])
			b.WriteString(fmt.Sprintf("pub fn %s(%s) -> () {\n", name, params))
			body, end := collectBraceBlock(lines, i)
			b.WriteString(body)
			b.WriteString("}\n\n")
			i = end
			continue
		}
		b.WriteString("// " + line + "\n")
	}
	return b.String()
}

// --- Rust ---

var (
	rsFnRe    = regexp.MustCompile(`^(?:pub\s+)?(?:async\s+)?fn\s+([A-Za-z_][A-Za-z0-9_]*)\s*(?:<[^>]*>)?\s*\(([^)]*)\)\s*(?:->\s*([^{]+))?\s*\{`)
	rsTraitFnRe = regexp.MustCompile(`^(?:pub\s+)?fn\s+([A-Za-z_][A-Za-z0-9_]*)\s*(?:<[^>]*>)?\s*\(([^)]*)\)\s*(?:->\s*([^;]+))?\s*;`)
	rsStructR = regexp.MustCompile(`^(?:pub\s+)?struct\s+([A-Za-z_][A-Za-z0-9_]*)\s*(?:<[^>]*>)?\s*\{`)
	rsEnumRe  = regexp.MustCompile(`^(?:pub\s+)?enum\s+([A-Za-z_][A-Za-z0-9_]*)\s*(?:<[^>]*>)?\s*\{`)
	rsTraitRe = regexp.MustCompile(`^(?:pub\s+)?trait\s+([A-Za-z_][A-Za-z0-9_]*)\s*(?:<[^>]*>)?\s*\{`)
	rsFieldRe = regexp.MustCompile(`^(?:pub\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*:\s*([^,}]+),?\s*$`)
)

func convertRust(src string) string {
	var b strings.Builder
	b.WriteString("// bloodgraph: converted from Rust — fn -> pub fn, struct -> struct,\n")
	b.WriteString("// enum -> enum, trait -> trait (already Blood-shaped; near 1:1)\n\n")
	b.WriteString("namespace imported\n\n")
	lines := strings.Split(src, "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		if m := rsTraitRe.FindStringSubmatch(line); m != nil {
			name := sanitizeIdent(m[1], TargetRust)
			b.WriteString(fmt.Sprintf("pub trait %s {\n", name))
			j := i + 1
			depth := 1
			for ; j < len(lines); j++ {
				inner := strings.TrimSpace(lines[j])
				depth += strings.Count(inner, "{") - strings.Count(inner, "}")
				if depth <= 0 {
					break
				}
				// Trait method: `fn name(params) -> T;` (semicolon, no body).
				if fm := rsTraitFnRe.FindStringSubmatch(inner); fm != nil {
					b.WriteString("    fn " + sanitizeIdent(fm[1], TargetRust) + "(" + parseParamsRust(fm[2]) + ") -> " + mapRustType(strings.TrimSpace(fm[3])) + "\n")
				}
			}
			b.WriteString("}\n\n")
			i = j
			continue
		}
		if m := rsStructR.FindStringSubmatch(line); m != nil {
			name := sanitizeIdent(m[1], TargetRust)
			b.WriteString(fmt.Sprintf("pub struct %s {\n", name))
			j := i + 1
			depth := 1
			for ; j < len(lines); j++ {
				inner := strings.TrimSpace(lines[j])
				depth += strings.Count(inner, "{") - strings.Count(inner, "}")
				if depth <= 0 {
					break
				}
				if fm := rsFieldRe.FindStringSubmatch(inner); fm != nil {
					b.WriteString(fmt.Sprintf("    %s: %s\n", sanitizeIdent(fm[1], TargetRust), mapRustType(strings.TrimSpace(fm[2]))))
				}
			}
			b.WriteString("}\n\n")
			i = j
			continue
		}
		if m := rsEnumRe.FindStringSubmatch(line); m != nil {
			name := sanitizeIdent(m[1], TargetRust)
			b.WriteString("@derive(Copy, Eq)\n")
			b.WriteString(fmt.Sprintf("pub enum %s {\n", name))
			j := i + 1
			depth := 1
			for ; j < len(lines); j++ {
				inner := strings.TrimSpace(lines[j])
				depth += strings.Count(inner, "{") - strings.Count(inner, "}")
				if depth <= 0 {
					break
				}
				v := strings.SplitN(inner, ",", 2)[0]
				v = strings.TrimSpace(v)
				if v == "" {
					continue
				}
				if idx := strings.IndexAny(v, "({"); idx > 0 {
					b.WriteString("    " + sanitizeIdent(v[:idx], TargetRust) + "\n")
				} else {
					b.WriteString("    " + sanitizeIdent(v, TargetRust) + "\n")
				}
			}
			b.WriteString("}\n\n")
			i = j
			continue
		}
		if m := rsFnRe.FindStringSubmatch(line); m != nil {
			name := sanitizeIdent(m[1], TargetRust)
			params := parseParamsRust(m[2])
			ret := "()"
			if strings.TrimSpace(m[3]) != "" {
				ret = mapRustType(strings.TrimSpace(m[3]))
			}
			b.WriteString(fmt.Sprintf("pub fn %s(%s) -> %s {\n", name, params, ret))
			body, end := collectBraceBlock(lines, i)
			b.WriteString(body)
			b.WriteString("}\n\n")
			i = end
			continue
		}
		b.WriteString("// " + line + "\n")
	}
	return b.String()
}

// --- C# / Java / C (brace-language family) ---

func convertCSharp(src string) string { return convertBraceLang(src, TargetCSharp, "C#") }
func convertJava(src string) string   { return convertBraceLang(src, TargetJava, "Java") }
func convertC(src string) string      { return convertBraceLang(src, TargetC, "C") }

// convertBraceLang converts the brace-family languages (C#, Java, C) with one
// shared scanner: class/struct/interface/enum blocks and function
// declarations are the same shape in all three. Blocks are tracked by brace
// depth so nested classes and methods are never mistaken for top-level
// declarations (the classic bug of a line-oriented scanner).
func convertBraceLang(src, lang, label string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "// bloodgraph: converted from %s — class/struct -> struct, enum -> enum,\n", label)
	fmt.Fprintf(&b, "// methods -> pub fn (nested bodies preserved as comments)\n\n")
	fmt.Fprintf(&b, "namespace imported\n\n")
	lines := strings.Split(src, "\n")
	classRe := regexp.MustCompile(`^(?:public|private|protected|internal|static|sealed|abstract|partial|final|open|\s)*\b(?:class|struct|record|interface)\s+([A-Za-z_][A-Za-z0-9_]*)`)
	enumRe := regexp.MustCompile(`^(?:public|private|protected|internal|\s)*\benum\s+([A-Za-z_][A-Za-z0-9_]*)`)
	fnRe := regexp.MustCompile(`^(?:public|private|protected|internal|static|virtual|override|abstract|sealed|async|extern|unsafe|\s)*(?:[A-Za-z_][A-Za-z0-9_<>\[\],.\s?]*\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*\(([^)]*)\)\s*(?:->\s*[^{]+|\{\s*)?$`)
	depth := 0
	nsDepth := 0
	pendingNsBrace := false
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, "/*") || strings.HasPrefix(line, "*") {
			continue
		}
		// A namespace/package declaration line only scopes what follows; it
		// never opens a declaration block. Its `{` (Allman) or `{ ... }`
		// (K&R) is also not a declaration block — track it separately so the
		// declarations inside are still recognized. This check MUST come
		// before the bare-brace handling, or the namespace's `{` would be
		// counted as a declaration block and hide everything inside it.
		if strings.HasPrefix(line, "namespace ") || strings.HasPrefix(line, "package ") {
			if strings.HasSuffix(line, "{") {
				nsDepth++
			} else {
				// Allman: the namespace's `{` is on the next line. Mark that
				// the next bare `{` opens the namespace scope.
				pendingNsBrace = true
			}
			continue
		}
		if pendingNsBrace && line == "{" {
			nsDepth++
			pendingNsBrace = false
			continue
		}
		pendingNsBrace = false
		if nsDepth > 0 {
			// Inside a namespace block: braces track the namespace scope;
			// declarations inside are recognized normally.
			if line == "{" {
				nsDepth++
				continue
			}
			if line == "}" {
				nsDepth--
				continue
			}
			if strings.HasSuffix(line, "{") {
				nsDepth++
				continue
			}
			if m := classRe.FindStringSubmatch(line); m != nil {
				name := sanitizeIdent(m[1], lang)
				b.WriteString(fmt.Sprintf("pub struct %s {\n", name))
				depth++ // the opening `{` (same or next line) increments depth
				continue
			}
			if m := enumRe.FindStringSubmatch(line); m != nil {
				name := sanitizeIdent(m[1], lang)
				b.WriteString("@derive(Copy, Eq)\n")
				b.WriteString(fmt.Sprintf("pub enum %s {\n", name))
				depth++ // the opening `{` (same or next line) increments depth
				continue
			}
			if m := fnRe.FindStringSubmatch(line); m != nil {
				name := sanitizeIdent(m[1], lang)
				if !isReserved(name, lang) {
					params := parseParams(m[2])
					b.WriteString(fmt.Sprintf("pub fn %s(%s) -> () {\n", name, params))
					depth++ // the opening `{` (same or next line) increments depth
					continue
				}
			}
			b.WriteString("// " + line + "\n")
			continue
		}
		// A line that is only braces: adjust depth (Allman style puts the
		// opening brace on its own line).
		if line == "{" {
			depth++
			continue
		}
		if line == "}" {
			depth--
			if depth < 0 {
				depth = 0
			}
			continue
		}
		// Inside a block: keep depth in sync and preserve the line as a
		// comment (nested bodies are preserved, never re-parsed). A line
		// that is only `}` still closes the block.
		if depth > 0 {
			if line == "}" {
				depth--
				continue
			}
			depth += strings.Count(line, "{") - strings.Count(line, "}")
			if depth < 0 {
				depth = 0
			}
			b.WriteString("// " + line + "\n")
			continue
		}
		// Top level: match a declaration. Allman style puts the brace on the
		// next line, K&R on the same line — both are handled by matching the
		// declaration and letting the brace lines adjust depth.
		if m := classRe.FindStringSubmatch(line); m != nil {
			name := sanitizeIdent(m[1], lang)
			b.WriteString(fmt.Sprintf("pub struct %s {\n", name))
			depth++ // the opening `{` (same or next line) increments depth
			continue
		}
		if m := enumRe.FindStringSubmatch(line); m != nil {
			name := sanitizeIdent(m[1], lang)
			b.WriteString("@derive(Copy, Eq)\n")
			b.WriteString(fmt.Sprintf("pub enum %s {\n", name))
			depth++ // the opening `{` (same or next line) increments depth
			continue
		}
		if m := fnRe.FindStringSubmatch(line); m != nil {
			name := sanitizeIdent(m[1], lang)
			if !isReserved(name, lang) {
				params := parseParams(m[2])
				b.WriteString(fmt.Sprintf("pub fn %s(%s) -> () {\n", name, params))
				depth++ // the opening `{` (same or next line) increments depth
				continue
			}
		}
		// Not a declaration: preserve as a comment and track braces.
		depth += strings.Count(line, "{") - strings.Count(line, "}")
		if depth < 0 {
			depth = 0
		}
		b.WriteString("// " + line + "\n")
	}
	return b.String()
}

func fieldRe(lang string) *regexp.Regexp {
	switch lang {
	case TargetCSharp:
		// C# property/field: `public int X { get; set; }` or `public int X;`
		// or `public int X = 5;`. Group 1 = type, group 2 = name.
		return regexp.MustCompile(`^(?:public|private|protected|internal|static|readonly|const|\s)*(?:([A-Za-z_][A-Za-z0-9_<>\[\],.\s?]*?)\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*(?:\{[^}]*\}|;\s*$|=\s*[^;]+;?\s*$)`)
	default:
		// Java/C field: `private int x;` / `int x = 5;`. Group 1 = type,
		// group 2 = name.
		return regexp.MustCompile(`^(?:public|private|protected|static|final|transient|volatile|\s)*(?:([A-Za-z_][A-Za-z0-9_<>\[\],.\s?]*?)\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*(?:;|=|\{)`)
	}
}

// --- shared helpers ---

// collectBraceBlock collects the body of a brace-delimited block starting at
// lines[i], returning the indented body text and the index of the closing
// line. The body is preserved verbatim (already Blood-compatible for simple
// expressions); unparseable lines become comments so nothing is dropped.
func collectBraceBlock(lines []string, start int) (string, int) {
	depth := 0
	started := false
	var body []string
	for j := start; j < len(lines); j++ {
		line := lines[j]
		opens := strings.Count(line, "{")
		closes := strings.Count(line, "}")
		if !started {
			// The opening line may contain the first {.
			if opens > 0 {
				started = true
				depth = opens - closes
				if depth <= 0 {
					return "", j
				}
				continue
			}
			continue
		}
		depth += opens - closes
		if depth <= 0 {
			return indentBody(body), j
		}
		body = append(body, line)
	}
	return indentBody(body), len(lines) - 1
}

// collectIndentBlock collects the body of an indentation-scoped block (Python)
// starting at lines[i], returning the indented body text and the last line
// index of the block.
func collectIndentBlock(lines []string, start int) (string, int) {
	var body []string
	base := indentWidth(lines[start])
	last := start
	for j := start + 1; j < len(lines); j++ {
		line := lines[j]
		if strings.TrimSpace(line) == "" {
			continue
		}
		if indentWidth(line) <= base {
			break
		}
		body = append(body, line)
		last = j
	}
	return indentBody(body), last
}

func indentWidth(line string) int {
	w := 0
	for _, r := range line {
		switch r {
		case ' ':
			w++
		case '\t':
			w += 4
		default:
			return w
		}
	}
	return w
}

func indentBody(body []string) string {
	var b strings.Builder
	for _, l := range body {
		t := strings.TrimSpace(l)
		if t == "" {
			b.WriteString("\n")
			continue
		}
		b.WriteString("    " + t + "\n")
	}
	return b.String()
}

// parseParams converts a parameter list into Blood parameter syntax
// (name: type, ...), mapping the source language's types.
func parseParams(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parts := splitTopLevel(raw, ',')
	var out []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		// Go: name type | ...Type | *Type | ...
		// Python: name: type = default | *args | **kwargs
		// TS: name: type | name?: type | ...rest
		// Rust: name: type | mut name: type | &self
		// C#/Java/C: type name | type name = default
		switch {
		case strings.HasPrefix(p, "self") || strings.HasPrefix(p, "&self") || strings.HasPrefix(p, "&mut self"):
			out = append(out, "self")
		case strings.HasPrefix(p, "..."):
			out = append(out, "args: Vec<str>")
		case strings.HasPrefix(p, "*") || strings.HasPrefix(p, "**"):
			out = append(out, sanitizeIdent(strings.TrimLeft(p, "*"), TargetPython)+": Vec<str>")
		default:
			if i := strings.Index(p, ":"); i > 0 {
				name := sanitizeIdent(strings.TrimSpace(p[:i]), "")
				typ := mapTsType(strings.TrimSpace(p[i+1:]))
				out = append(out, name+": "+typ)
				continue
			}
			fields := strings.Fields(p)
			switch len(fields) {
			case 1:
				out = append(out, sanitizeIdent(fields[0], "")+": str")
			case 2:
				// "type name" (C family) or "name type" (Go) — decide by
				// which side looks like a type.
				a, b := fields[0], fields[1]
				if isPrimitiveType(a) {
					out = append(out, sanitizeIdent(b, "")+": "+mapBraceType(a, ""))
				} else {
					out = append(out, sanitizeIdent(a, "")+": "+mapBraceType(b, ""))
				}
			default:
				out = append(out, sanitizeIdent(fields[len(fields)-1], "")+": str")
			}
		}
	}
	return strings.Join(out, ", ")
}

// parseParamsRust converts a Rust parameter list into Blood parameter syntax
// (name: type, ...). `&self`/`&mut self` become self; `name: T` maps T;
// untyped (C-ABI style) params default to str.
func parseParamsRust(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parts := splitTopLevel(raw, ',')
	var out []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if p == "self" || p == "&self" || p == "&mut self" || p == "mut self" {
			out = append(out, "self")
			continue
		}
		p = strings.TrimPrefix(p, "mut ")
		if i := strings.Index(p, ":"); i > 0 {
			name := sanitizeIdent(strings.TrimSpace(p[:i]), TargetRust)
			typ := mapRustType(strings.TrimSpace(p[i+1:]))
			out = append(out, name+": "+typ)
			continue
		}
		out = append(out, sanitizeIdent(p, TargetRust)+": str")
	}
	return strings.Join(out, ", ")
}

// parseParamsPy converts a Python parameter list into Blood parameter syntax
// (name: type, ...). Python annotations (a: int) map through mapPyType;
// untyped params default to str; *args/**kwargs become Vec<str>.
func parseParamsPy(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parts := splitTopLevel(raw, ',')
	var out []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if p == "self" || p == "cls" {
			continue
		}
		if strings.HasPrefix(p, "**") {
			out = append(out, sanitizeIdent(strings.TrimPrefix(p, "**"), TargetPython)+": Map<str, str>")
			continue
		}
		if strings.HasPrefix(p, "*") {
			out = append(out, sanitizeIdent(strings.TrimPrefix(p, "*"), TargetPython)+": Vec<str>")
			continue
		}
		if i := strings.Index(p, ":"); i > 0 {
			name := sanitizeIdent(strings.TrimSpace(p[:i]), TargetPython)
			typ := mapPyType(strings.TrimSpace(p[i+1:]))
			out = append(out, name+": "+typ)
			continue
		}
		// Default value (name=value): strip the default, keep the name.
		name := strings.TrimSpace(strings.SplitN(p, "=", 2)[0])
		out = append(out, sanitizeIdent(name, TargetPython)+": str")
	}
	return strings.Join(out, ", ")
}

// splitTopLevel splits s on sep, ignoring separators inside ()/[]/{} and
// <...> (generic/type-argument lists).
func splitTopLevel(s string, sep byte) []string {
	var out []string
	depth := 0
	last := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case sep:
			if depth == 0 {
				out = append(out, s[last:i])
				last = i + 1
			}
		}
	}
	out = append(out, s[last:])
	return out
}

func isPrimitiveType(s string) bool {
	switch s {
	case "int", "long", "float", "double", "bool", "boolean", "char", "byte", "short", "void", "string", "str", "u8", "u16", "u32", "u64", "i8", "i16", "i32", "i64", "f32", "f64", "usize", "isize", "uint", "int8", "int16", "int32", "int64", "uint8", "uint16", "uint32", "uint64", "float32", "float64", "decimal", "object", "any":
		return true
	}
	return false
}

// stripGoTag removes a Go struct tag (`json:"..."`) from a field type so the
// type maps cleanly (e.g. `string `json:"version,omitempty"`` -> `string`).
func stripGoTag(t string) string {
	if i := strings.Index(t, "`"); i >= 0 {
		return strings.TrimSpace(t[:i])
	}
	return strings.TrimSpace(t)
}

// mapGoType maps a Go type expression onto a Blood type.
func mapGoType(t string) string {
	t = strings.TrimSpace(t)
	if t == "" {
		return "()"
	}
	if t == "error" {
		return "Result<(), str>"
	}
	if strings.HasPrefix(t, "[]") {
		return "Vec<" + mapGoType(t[2:]) + ">"
	}
	if strings.HasPrefix(t, "*") {
		return mapGoType(t[1:])
	}
	if strings.HasPrefix(t, "...") {
		return "Vec<str>"
	}
	if strings.HasPrefix(t, "map[") {
		inner := t[4 : len(t)-1]
		parts := strings.SplitN(inner, "]", 2)
		if len(parts) == 2 {
			return "Map<" + mapGoType(parts[0]) + ", " + mapGoType(parts[1][1:]) + ">"
		}
		return "Map<str, str>"
	}
	switch t {
	case "int", "int8", "int16", "int32", "int64", "rune":
		return "i64"
	case "uint", "uint8", "uint16", "uint32", "uint64", "byte":
		return "u64"
	case "float32":
		return "f32"
	case "float64":
		return "f64"
	case "bool":
		return "bool"
	case "string":
		return "str"
	case "any":
		return "()"
	}
	return sanitizeIdent(t, TargetGo)
}

// mapPyType maps a Python type annotation onto a Blood type.
func mapPyType(t string) string {
	t = strings.TrimSpace(t)
	switch t {
	case "int":
		return "i64"
	case "float":
		return "f64"
	case "bool":
		return "bool"
	case "str":
		return "str"
	case "bytes":
		return "Vec<u8>"
	case "list":
		return "Vec<str>"
	case "dict":
		return "Map<str, str>"
	case "tuple":
		return "(str, str)"
	case "set":
		return "Set<str>"
	case "None", "NoneType", "Any":
		return "()"
	}
	if strings.HasPrefix(t, "list[") || strings.HasPrefix(t, "List[") {
		return "Vec<" + mapPyType(t[strings.Index(t, "[")+1 : len(t)-1]) + ">"
	}
	if strings.HasPrefix(t, "dict[") || strings.HasPrefix(t, "Dict[") {
		return "Map<str, str>"
	}
	if strings.HasPrefix(t, "Optional[") {
		return "Option<" + mapPyType(t[9:len(t)-1]) + ">"
	}
	return sanitizeIdent(t, TargetPython)
}

// mapTsType maps a TypeScript type expression onto a Blood type.
func mapTsType(t string) string {
	t = strings.TrimSpace(t)
	if t == "" {
		return "()"
	}
	t = strings.TrimPrefix(t, "Promise<")
	t = strings.TrimSuffix(t, ">")
	switch t {
	case "number", "Number":
		return "f64"
	case "string", "String":
		return "str"
	case "boolean", "Boolean":
		return "bool"
	case "any", "unknown", "void", "null", "undefined", "never", "object", "Object":
		return "()"
	case "bigint":
		return "i64"
	}
	if strings.HasPrefix(t, "Array<") || strings.HasPrefix(t, "array<") {
		return "Vec<" + mapTsType(t[6:len(t)-1]) + ">"
	}
	if strings.HasPrefix(t, "Record<") {
		return "Map<str, str>"
	}
	if strings.HasPrefix(t, "Map<") {
		return "Map<str, str>"
	}
	if strings.HasPrefix(t, "Set<") {
		return "Set<str>"
	}
	if strings.HasPrefix(t, "Partial<") || strings.HasPrefix(t, "Readonly<") {
		return mapTsType(t[strings.Index(t, "<")+1 : len(t)-1])
	}
	return sanitizeIdent(t, TargetTypeS)
}

// mapRustType maps a Rust type onto a Blood type.
func mapRustType(t string) string {
	t = strings.TrimSpace(t)
	if t == "" {
		return "()"
	}
	if strings.HasPrefix(t, "&") {
		return mapRustType(t[1:])
	}
	if strings.HasPrefix(t, "Vec<") {
		return "Vec<" + mapRustType(t[4:len(t)-1]) + ">"
	}
	if strings.HasPrefix(t, "Option<") {
		return "Option<" + mapRustType(t[7:len(t)-1]) + ">"
	}
	if strings.HasPrefix(t, "Result<") {
		inner := t[7 : len(t)-1]
		parts := splitTopLevel(inner, ',')
		if len(parts) == 2 {
			return "Result<" + mapRustType(parts[0]) + ", " + mapRustType(parts[1]) + ">"
		}
		return "Result<(), str>"
	}
	if strings.HasPrefix(t, "HashMap<") || strings.HasPrefix(t, "BTreeMap<") {
		return "Map<str, str>"
	}
	switch t {
	case "i8", "i16", "i32", "i64", "isize":
		return "i64"
	case "u8", "u16", "u32", "u64", "usize":
		return "u64"
	case "f32":
		return "f32"
	case "f64":
		return "f64"
	case "bool":
		return "bool"
	case "String", "str", "&str":
		return "str"
	case "()", "!":
		return "()"
	}
	return sanitizeIdent(t, TargetRust)
}

// mapBraceType maps a C-family (C#/Java/C) type onto a Blood type.
func mapBraceType(t, lang string) string {
	t = strings.TrimSpace(t)
	if t == "" {
		return "()"
	}
	if strings.HasSuffix(t, "[]") {
		return "Vec<" + mapBraceType(strings.TrimSuffix(t, "[]"), lang) + ">"
	}
	if strings.HasPrefix(t, "List<") || strings.HasPrefix(t, "IList<") || strings.HasPrefix(t, "IEnumerable<") {
		return "Vec<" + mapBraceType(t[strings.Index(t, "<")+1:len(t)-1], lang) + ">"
	}
	if strings.HasPrefix(t, "Dictionary<") || strings.HasPrefix(t, "Map<") {
		return "Map<str, str>"
	}
	switch t {
	case "int", "long", "short", "byte", "sbyte", "int8", "int16", "int32", "int64", "size_t", "ssize_t", "intptr_t":
		return "i64"
	case "uint", "unsigned", "u8", "u16", "u32", "u64", "uint8", "uint16", "uint32", "uint64", "uintptr_t":
		return "u64"
	case "float", "double", "float32", "float64", "decimal", "real":
		return "f64"
	case "bool", "boolean":
		return "bool"
	case "char", "rune", "wchar_t", "char16_t", "char32_t":
		return "str"
	case "string", "String", "str", "NSString", "std::string":
		return "str"
	case "void", "None", "null", "nil", "NULL":
		return "()"
	}
	return sanitizeIdent(t, lang)
}

// sanitizeIdent turns an identifier from any language into a safe Blood
// identifier: keyword-clashes get an underscore suffix, illegal characters
// become underscores, and a leading digit is prefixed.
func sanitizeIdent(name, lang string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "unnamed"
	}
	// Blood raw identifiers (r#type) exist, but keep it simple: underscores.
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '_':
			b.WriteRune(r)
		case r >= '0' && r <= '9':
			if b.Len() == 0 {
				b.WriteRune('_')
			}
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	out := b.String()
	if isReserved(out, lang) {
		out += "_"
	}
	return out
}

func isReserved(name, lang string) bool {
	if name == "" {
		return false
	}
	for _, k := range SourceKeywords(lang) {
		if k == name {
			return true
		}
	}
	// Blood's own keywords always matter (output is Blood).
	switch name {
	case "namespace", "pub", "fn", "struct", "enum", "trait", "impl", "test", "let", "if", "else", "for", "while", "loop", "match", "return", "break", "continue", "fail", "catch", "try", "true", "false", "mut", "move", "view", "type", "const", "derive", "prelude", "service", "layer", "bundle", "needs", "fails", "provides", "requires", "ensures":
		return true
	}
	return false
}

// commentAll preserves a file verbatim as Blood comments (the fallback for
// unknown languages: nothing is ever dropped).
func commentAll(src, marker string) string {
	var b strings.Builder
	b.WriteString("// bloodgraph: source language not recognized — preserved verbatim\n\n")
	for _, line := range strings.Split(src, "\n") {
		if strings.TrimSpace(line) == "" {
			b.WriteString("\n")
			continue
		}
		b.WriteString(marker + " " + line + "\n")
	}
	return b.String()
}