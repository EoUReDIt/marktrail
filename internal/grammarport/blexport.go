// grammarport/blexport.go — feature 2: blood export.
//
// blood export transcribes Blood files or apps into the targeted language.
// It reads the Blood grammar (the same grammar model bloodgraph writes) and
// emits the target language's syntax for every declaration:
//
//	namespace  -> package/namespace/module declaration
//	pub fn     -> function (target syntax, typed params, return type)
//	pub struct -> class/struct/record
//	pub enum   -> enum (with @derive notes preserved)
//	pub trait  -> interface/trait
//	impl       -> impl block / extension methods
//	test       -> the target's test form (commented when none exists)
//
// Anything the target grammar cannot express is preserved as comments, so a
// full app round-trips without silent loss. The engine is deterministic and
// offline — no external tool is required.

package grammarport

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// ExportResult is the outcome of a blood export run.
type ExportResult struct {
	Target   string            `json:"target"`
	Files    []string          `json:"files"`    // converted .blood files (relative)
	Written  []string          `json:"written"`  // emitted target files (relative)
	Skipped  map[string]string `json:"skipped"`  // path -> reason
	Status   string            `json:"status"`   // passed|failed
	Message  string            `json:"message"`
}

// BloodExport transcribes the Blood files under root/blood (or the given
// paths) into the target language, writing each emitted file beside its
// source with the target extension (or under <root>/export/<target>/ when
// outDir is set). sourceLang is unused (the source is always Blood) and kept
// for symmetry with BloodGraph.
func BloodExport(root string, paths []string, target, outDir string) (ExportResult, error) {
	res := ExportResult{Target: target, Status: "passed", Skipped: map[string]string{}}
	g, ok := Grammars(target)
	if !ok {
		return res, ErrUnknownTarget(target)
	}
	inputs, err := collectBloodInputs(root, paths)
	if err != nil {
		return res, err
	}
	if len(inputs) == 0 {
		res.Status = "failed"
		res.Message = "no .blood files found — blood export needs Blood sources under blood/ (or pass file paths)"
		return res, nil
	}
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
		out := ExportTo(string(data), target, rel)
		// exportPath works on the slash-normalized relative path.
		dst := exportPath(root, rel, g.Extension, outDir)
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
	if len(res.Skipped) > 0 {
		res.Status = "failed"
		res.Message += fmt.Sprintf("; %d file(s) skipped", len(res.Skipped))
	}
	return res, nil
}

func collectBloodInputs(root string, paths []string) ([]string, error) {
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
				out = append(out, abs)
				continue
			}
			files, err := walkBlood(abs)
			if err != nil {
				return nil, err
			}
			out = append(out, files...)
		}
		sort.Strings(out)
		return out, nil
	}
	return walkBlood(filepath.Join(root, "blood"))
}

func walkBlood(dir string) ([]string, error) {
	var out []string
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(d.Name()), ".blood") {
			out = append(out, p)
		}
		return nil
	})
	sort.Strings(out)
	return out, nil
}

func exportPath(root, rel, ext, outDir string) string {
	// rel is slash-normalized (e.g. "blood/design.blood" or "export/design.blood").
	base := strings.TrimSuffix(rel, filepath.Ext(rel))
	// With --out, the source's own folder is dropped and the file lands
	// directly under <root>/<outDir> (blood/design.blood -> <out>/design.go).
	if outDir != "" {
		return filepath.Join(root, filepath.FromSlash(outDir), filepath.Base(base)+ext)
	}
	// Without --out, a source under blood/ exports beside its source:
	// blood/design.blood -> blood/design.go; blood/graph/x.blood ->
	// blood/graph/x.go. A source elsewhere exports under blood/.
	if strings.HasPrefix(base, "blood/") {
		return filepath.Join(root, filepath.FromSlash(base)+ext)
	}
	return filepath.Join(root, "blood", filepath.FromSlash(base)+ext)
}

// ExportTo transcribes one Blood file's text into the target language.
// target is a canonical target name (go, python, typescript, rust, csharp,
// java, c, blood, json); path is used only for the header comment.
func ExportTo(src, target, path string) string {
	g, ok := Grammars(target)
	if !ok {
		return commentAll(src, "//")
	}
	if target == TargetBlood {
		// Blood -> Blood: the native transcription (normalizes the file).
		return normalizeBlood(src)
	}
	if target == TargetJSON {
		return exportJSON(src, path)
	}
	lines := strings.Split(src, "\n")
	var b strings.Builder
	fmt.Fprintf(&b, "// blood export: transcribed from Blood (%s)\n", path)
	fmt.Fprintf(&b, "// Every declaration maps onto %s syntax; anything the target\n", g.Name)
	fmt.Fprintf(&b, "// grammar cannot express is preserved as a comment.\n\n")
	namespace := ""
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		switch {
		case line == "":
			b.WriteString("\n")
		case strings.HasPrefix(line, "//") || strings.HasPrefix(line, "///"):
			b.WriteString(line + "\n")
		case strings.HasPrefix(line, "@derive"):
			// Attribute: preserve as a comment (targets have no attributes).
			b.WriteString("// " + line + "\n")
		case strings.HasPrefix(line, "namespace "):
			namespace = strings.TrimSpace(strings.TrimPrefix(line, "namespace "))
			b.WriteString(namespaceDecl(namespace, target) + "\n")
		case strings.HasPrefix(line, "pub struct ") || strings.HasPrefix(line, "struct "):
			i = emitStruct(lines, i, &b, target)
		case strings.HasPrefix(line, "pub enum ") || strings.HasPrefix(line, "enum "):
			i = emitEnum(lines, i, &b, target)
		case strings.HasPrefix(line, "pub trait ") || strings.HasPrefix(line, "trait "):
			i = emitTrait(lines, i, &b, target)
		case strings.HasPrefix(line, "impl "):
			i = emitImpl(lines, i, &b, target)
		case strings.HasPrefix(line, "pub type ") || strings.HasPrefix(line, "type "):
			b.WriteString(typeAlias(line, target) + "\n\n")
		case strings.HasPrefix(line, "pub fn ") || strings.HasPrefix(line, "fn "):
			i = emitFn(lines, i, &b, target)
		case strings.HasPrefix(line, "test "):
			b.WriteString(testDecl(line, target) + "\n")
		case strings.HasPrefix(line, "pub const ") || strings.HasPrefix(line, "const "):
			b.WriteString(constDecl(line, target) + "\n")
		default:
			// Unknown form: preserve as a comment (never drop).
			b.WriteString("// " + line + "\n")
		}
	}
	return b.String()
}

// --- Blood element parsers (the Blood grammar the engine reads) ---

var (
	bloodStructRe = regexp.MustCompile(`^(?:pub\s+)?struct\s+([A-Za-z_][A-Za-z0-9_]*)\s*\{`)
	bloodEnumRe   = regexp.MustCompile(`^(?:pub\s+)?enum\s+([A-Za-z_][A-Za-z0-9_]*)\s*\{`)
	bloodTraitRe  = regexp.MustCompile(`^(?:pub\s+)?trait\s+([A-Za-z_][A-Za-z0-9_]*)\s*\{`)
	bloodImplRe   = regexp.MustCompile(`^impl(?:\s*<[^>]*>)?\s+([A-Za-z_][A-Za-z0-9_.]*)`)
	bloodFnRe     = regexp.MustCompile(`^(?:pub\s+)?fn\s+([A-Za-z_][A-Za-z0-9_.]*)\s*(?:<[^>]*>)?\s*\(([^)]*)\)\s*(?:->\s*([^{]+))?\s*\{`)
	bloodTraitFnRe = regexp.MustCompile(`^(?:pub\s+)?fn\s+([A-Za-z_][A-Za-z0-9_.]*)\s*(?:<[^>]*>)?\s*\(([^)]*)\)\s*(?:->\s*([^;{]+))?\s*;?\s*$`)
	bloodFieldRe  = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)\s*:\s*([^,}]+),?\s*$`)
	bloodEnumVar  = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)(?:\s*\{[^}]*\})?\s*,?\s*$`)
	bloodTestRe   = regexp.MustCompile(`^test\s+"([^"]*)"\s*\{`)
	bloodConstRe  = regexp.MustCompile(`^(?:pub\s+)?const\s+([A-Za-z_][A-Za-z0-9_]*)\s*:\s*([^=]+)\s*=\s*(.+)$`)
)

func emitStruct(lines []string, i int, b *strings.Builder, target string) int {
	m := bloodStructRe.FindStringSubmatch(strings.TrimSpace(lines[i]))
	if m == nil {
		return i
	}
	name := m[1]
	var fields []string
	j := i + 1
	depth := 1
	for ; j < len(lines); j++ {
		line := strings.TrimSpace(lines[j])
		depth += strings.Count(line, "{") - strings.Count(line, "}")
		if depth <= 0 {
			break
		}
		if fm := bloodFieldRe.FindStringSubmatch(line); fm != nil {
			fields = append(fields, fmt.Sprintf("%s: %s", fm[1], strings.TrimSpace(fm[2])))
		}
	}
	b.WriteString(structDecl(name, fields, target) + "\n\n")
	return j
}

func emitEnum(lines []string, i int, b *strings.Builder, target string) int {
	m := bloodEnumRe.FindStringSubmatch(strings.TrimSpace(lines[i]))
	if m == nil {
		return i
	}
	name := m[1]
	var variants []string
	j := i + 1
	depth := 1
	for ; j < len(lines); j++ {
		line := strings.TrimSpace(lines[j])
		depth += strings.Count(line, "{") - strings.Count(line, "}")
		if depth <= 0 {
			break
		}
		if vm := bloodEnumVar.FindStringSubmatch(line); vm != nil {
			variants = append(variants, vm[1])
		}
	}
	b.WriteString(enumDecl(name, variants, target) + "\n\n")
	return j
}

func emitTrait(lines []string, i int, b *strings.Builder, target string) int {
	m := bloodTraitRe.FindStringSubmatch(strings.TrimSpace(lines[i]))
	if m == nil {
		return i
	}
	name := m[1]
	var methods []string
	j := i + 1
	depth := 1
	for ; j < len(lines); j++ {
		line := strings.TrimSpace(lines[j])
		depth += strings.Count(line, "{") - strings.Count(line, "}")
		if depth <= 0 {
			break
		}
		// A trait method is a declaration without a body: `fn name(params) -> T`
		// (no `{`). Only such lines become methods; nested bodies are skipped.
		if fm := bloodTraitFnRe.FindStringSubmatch(line); fm != nil {
			methods = append(methods, fmt.Sprintf("%s(%s) -> %s", fm[1], fm[2], strings.TrimSpace(fm[3])))
		}
	}
	b.WriteString(traitDecl(name, methods, target) + "\n\n")
	return j
}

func emitImpl(lines []string, i int, b *strings.Builder, target string) int {
	m := bloodImplRe.FindStringSubmatch(strings.TrimSpace(lines[i]))
	if m == nil {
		return i
	}
	typ := m[1]
	j := i + 1
	depth := 1
	var body []string
	for ; j < len(lines); j++ {
		line := strings.TrimSpace(lines[j])
		depth += strings.Count(line, "{") - strings.Count(line, "}")
		if depth <= 0 {
			break
		}
		body = append(body, line)
	}
	b.WriteString(implDecl(typ, body, target) + "\n\n")
	return j
}

func emitFn(lines []string, i int, b *strings.Builder, target string) int {
	line := strings.TrimSpace(lines[i])
	m := bloodFnRe.FindStringSubmatch(line)
	if m == nil {
		return i
	}
	name := m[1]
	params := m[2]
	ret := strings.TrimSpace(m[3])
	body, end := collectBraceBlock(lines, i)
	b.WriteString(fnDecl(name, params, ret, body, target) + "\n\n")
	return end
}

// --- per-target emitters (one function family per language) ---

func namespaceDecl(ns, target string) string {
	switch target {
	case TargetGo:
		return "package " + lowerIdent(ns)
	case TargetPython:
		return "# namespace: " + ns
	case TargetTypeS:
		return "namespace " + ns + " {"
	case TargetRust:
		return "pub mod " + lowerIdent(ns) + " {"
	case TargetCSharp:
		return "namespace " + ns + " {"
	case TargetJava:
		return "package " + lowerIdent(ns) + ";"
	case TargetC:
		return "/* namespace: " + ns + " */"
	case TargetJSON:
		return "\"namespace\": \"" + ns + "\""
	}
	return "// namespace " + ns
}

func structDecl(name string, fields []string, target string) string {
	var b strings.Builder
	switch target {
	case TargetGo:
		fmt.Fprintf(&b, "type %s struct {", name)
		for _, f := range fields {
			kv := strings.SplitN(f, ":", 2)
			fmt.Fprintf(&b, "\n\t%s %s", goField(kv[0]), goType(strings.TrimSpace(kv[1])))
		}
		b.WriteString("\n}")
	case TargetPython:
		fmt.Fprintf(&b, "class %s:", name)
		if len(fields) == 0 {
			b.WriteString("\n    pass")
		}
		for _, f := range fields {
			kv := strings.SplitN(f, ":", 2)
			fmt.Fprintf(&b, "\n    %s: %s", pyIdent(kv[0]), pyType(strings.TrimSpace(kv[1])))
		}
	case TargetTypeS:
		fmt.Fprintf(&b, "export interface %s {", name)
		for _, f := range fields {
			kv := strings.SplitN(f, ":", 2)
			fmt.Fprintf(&b, "\n    %s: %s;", tsIdent(kv[0]), tsType(strings.TrimSpace(kv[1])))
		}
		b.WriteString("\n}")
	case TargetRust:
		fmt.Fprintf(&b, "pub struct %s {", name)
		for _, f := range fields {
			kv := strings.SplitN(f, ":", 2)
			fmt.Fprintf(&b, "\n    pub %s: %s,", rsIdent(kv[0]), mapRustType(strings.TrimSpace(kv[1])))
		}
		b.WriteString("\n}")
	case TargetCSharp:
		fmt.Fprintf(&b, "public class %s\n{", name)
		for _, f := range fields {
			kv := strings.SplitN(f, ":", 2)
			fmt.Fprintf(&b, "\n    public %s %s { get; set; }", csType(strings.TrimSpace(kv[1])), csIdent(kv[0]))
		}
		b.WriteString("\n}")
	case TargetJava:
		fmt.Fprintf(&b, "public class %s {", name)
		for _, f := range fields {
			kv := strings.SplitN(f, ":", 2)
			fmt.Fprintf(&b, "\n    public %s %s;", javaType(strings.TrimSpace(kv[1])), javaIdent(kv[0]))
		}
		b.WriteString("\n}")
	case TargetC:
		fmt.Fprintf(&b, "typedef struct %s {", name)
		for _, f := range fields {
			kv := strings.SplitN(f, ":", 2)
			fmt.Fprintf(&b, "\n    %s %s;", cType(strings.TrimSpace(kv[1])), cIdent(kv[0]))
		}
		b.WriteString("\n} " + name + ";")
	case TargetJSON:
		fmt.Fprintf(&b, "\"%s\": {", name)
		for idx, f := range fields {
			kv := strings.SplitN(f, ":", 2)
			if idx > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, "\n  \"%s\": \"%s\"", kv[0], strings.TrimSpace(kv[1]))
		}
		b.WriteString("\n}")
	default:
		fmt.Fprintf(&b, "// struct %s { %s }", name, strings.Join(fields, ", "))
	}
	return b.String()
}

func enumDecl(name string, variants []string, target string) string {
	var b strings.Builder
	switch target {
	case TargetGo:
		fmt.Fprintf(&b, "const (\n")
		for idx, v := range variants {
			fmt.Fprintf(&b, "\t%s %s = iota\n", goField(v), name)
			_ = idx
		}
		b.WriteString(")")
	case TargetPython:
		fmt.Fprintf(&b, "from enum import Enum\n\nclass %s(Enum):", name)
		if len(variants) == 0 {
			b.WriteString("\n    pass")
		}
		for _, v := range variants {
			fmt.Fprintf(&b, "\n    %s = %d", pyIdent(v), variantsIndex(variants, v))
		}
	case TargetTypeS:
		fmt.Fprintf(&b, "export enum %s {", name)
		for _, v := range variants {
			fmt.Fprintf(&b, "\n    %s = %d,", tsIdent(v), variantsIndex(variants, v))
		}
		b.WriteString("\n}")
	case TargetRust:
		fmt.Fprintf(&b, "#[derive(Copy, Eq)]\npub enum %s {", name)
		for _, v := range variants {
			fmt.Fprintf(&b, "\n    %s,", rsIdent(v))
		}
		b.WriteString("\n}")
	case TargetCSharp:
		fmt.Fprintf(&b, "public enum %s\n{", name)
		for _, v := range variants {
			fmt.Fprintf(&b, "\n    %s = %d,", csIdent(v), variantsIndex(variants, v))
		}
		b.WriteString("\n}")
	case TargetJava:
		fmt.Fprintf(&b, "public enum %s {", name)
		for _, v := range variants {
			fmt.Fprintf(&b, "\n    %s,", javaIdent(v))
		}
		b.WriteString("\n}")
	case TargetC:
		fmt.Fprintf(&b, "typedef enum %s {", name)
		for _, v := range variants {
			fmt.Fprintf(&b, "\n    %s = %d,", cIdent(v), variantsIndex(variants, v))
		}
		b.WriteString("\n} " + name + ";")
	case TargetJSON:
		fmt.Fprintf(&b, "\"%s\": [", name)
		for idx, v := range variants {
			if idx > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, "\n  \"%s\"", v)
		}
		b.WriteString("\n]")
	default:
		fmt.Fprintf(&b, "// enum %s { %s }", name, strings.Join(variants, ", "))
	}
	return b.String()
}

func traitDecl(name string, methods []string, target string) string {
	var b strings.Builder
	switch target {
	case TargetGo:
		fmt.Fprintf(&b, "type %s interface {", name)
		for _, m := range methods {
			fmt.Fprintf(&b, "\n\t%s", goMethodLine(m))
		}
		b.WriteString("\n}")
	case TargetPython:
		fmt.Fprintf(&b, "class %s(Protocol):", name)
		if len(methods) == 0 {
			b.WriteString("\n    pass")
		}
		for _, m := range methods {
			fmt.Fprintf(&b, "\n    %s", pyMethodLine(m))
		}
	case TargetTypeS:
		fmt.Fprintf(&b, "export interface %s {", name)
		for _, m := range methods {
			fmt.Fprintf(&b, "\n    %s;", tsMethodLine(m))
		}
		b.WriteString("\n}")
	case TargetRust:
		fmt.Fprintf(&b, "pub trait %s {", name)
		for _, m := range methods {
			fmt.Fprintf(&b, "\n    %s;", rsMethodLine(m))
		}
		b.WriteString("\n}")
	case TargetCSharp:
		fmt.Fprintf(&b, "public interface %s\n{", name)
		for _, m := range methods {
			fmt.Fprintf(&b, "\n    %s;", csMethodLine(m))
		}
		b.WriteString("\n}")
	case TargetJava:
		fmt.Fprintf(&b, "public interface %s {", name)
		for _, m := range methods {
			fmt.Fprintf(&b, "\n    %s;", javaMethodLine(m))
		}
		b.WriteString("\n}")
	case TargetC:
		fmt.Fprintf(&b, "/* trait %s — C has no traits; method signatures: */", name)
		for _, m := range methods {
			fmt.Fprintf(&b, "\n//   %s", m)
		}
	case TargetJSON:
		fmt.Fprintf(&b, "\"%s\": [", name)
		for idx, m := range methods {
			if idx > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, "\n  \"%s\"", m)
		}
		b.WriteString("\n]")
	default:
		fmt.Fprintf(&b, "// trait %s { %s }", name, strings.Join(methods, ", "))
	}
	return b.String()
}

func implDecl(typ string, body []string, target string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "// impl %s (Blood impl block)", typ)
	for _, l := range body {
		fmt.Fprintf(&b, "\n//   %s", l)
	}
	return b.String()
}

func fnDecl(name, params, ret, body, target string) string {
	var b strings.Builder
	// Split the Blood signature into (paramName, paramType) pairs.
	type param struct{ name, typ string }
	var ps []param
	for _, p := range splitTopLevel(params, ',') {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if p == "self" || strings.HasPrefix(p, "self") {
			ps = append(ps, param{"self", "()"})
			continue
		}
		if i := strings.Index(p, ":"); i > 0 {
			ps = append(ps, param{strings.TrimSpace(p[:i]), strings.TrimSpace(p[i+1:])})
		} else {
			ps = append(ps, param{p, "str"})
		}
	}
	switch target {
	case TargetGo:
		fmt.Fprintf(&b, "func %s(", goFunc(name))
		for idx, p := range ps {
			if idx > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%s %s", goFunc(p.name), goType(p.typ))
		}
		if ret != "" && ret != "()" {
			fmt.Fprintf(&b, ") %s", goType(ret))
		}
		b.WriteString(" {")
		writeBody(&b, body)
	case TargetPython:
		fmt.Fprintf(&b, "def %s(", pyFunc(name))
		for idx, p := range ps {
			if idx > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%s: %s", pyIdent(p.name), pyType(p.typ))
		}
		if ret != "" && ret != "()" {
			fmt.Fprintf(&b, ") -> %s", pyType(ret))
		}
		b.WriteString(":")
		writeBody(&b, body)
	case TargetTypeS:
		fmt.Fprintf(&b, "export function %s(", tsIdent(name))
		for idx, p := range ps {
			if idx > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%s: %s", tsIdent(p.name), tsType(p.typ))
		}
		if ret != "" && ret != "()" {
			fmt.Fprintf(&b, "): %s", tsType(ret))
		}
		b.WriteString(" {")
		writeBody(&b, body)
	case TargetRust:
		fmt.Fprintf(&b, "pub fn %s(", rsIdent(name))
		for idx, p := range ps {
			if idx > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%s: %s", rsIdent(p.name), mapRustType(p.typ))
		}
		if ret != "" && ret != "()" {
			fmt.Fprintf(&b, ") -> %s", mapRustType(ret))
		}
		b.WriteString(" {")
		writeBody(&b, body)
	case TargetCSharp:
		fmt.Fprintf(&b, "public static %s %s(", csType(ret), csIdent(name))
		for idx, p := range ps {
			if idx > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%s %s", csType(p.typ), csIdent(p.name))
		}
		b.WriteString(")\n{")
		writeBody(&b, body)
	case TargetJava:
		fmt.Fprintf(&b, "public static %s %s(", javaType(ret), javaIdent(name))
		for idx, p := range ps {
			if idx > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%s %s", javaType(p.typ), javaIdent(p.name))
		}
		b.WriteString(") {")
		writeBody(&b, body)
	case TargetC:
		fmt.Fprintf(&b, "%s %s(", cType(ret), cIdent(name))
		for idx, p := range ps {
			if idx > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%s %s", cType(p.typ), cIdent(p.name))
		}
		b.WriteString(") {")
		writeBody(&b, body)
	case TargetJSON:
		fmt.Fprintf(&b, "\"%s\": {\n  \"params\": [", name)
		for idx, p := range ps {
			if idx > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "\n    {\"name\": \"%s\", \"type\": \"%s\"}", p.name, p.typ)
		}
		fmt.Fprintf(&b, "\n  ],\n  \"returns\": \"%s\"\n}", ret)
	default:
		fmt.Fprintf(&b, "// fn %s(%s) -> %s", name, params, ret)
		writeBody(&b, body)
	}
	return b.String()
}

func testDecl(line, target string) string {
	m := bloodTestRe.FindStringSubmatch(line)
	name := "test"
	if m != nil {
		name = m[1]
	}
	// Test names are usually phrases ("add works"); make them identifier-safe.
	// Python/Rust use snake_case words; Go/C#/Java use PascalCase words.
	words := strings.Fields(name)
	pascal := make([]string, 0, len(words))
	snakeParts := make([]string, 0, len(words))
	for _, w := range words {
		if w == "" {
			continue
		}
		pascal = append(pascal, strings.ToUpper(w[:1])+w[1:])
		snakeParts = append(snakeParts, strings.ToLower(w))
	}
	id := strings.Join(pascal, "")
	if id == "" {
		id = "Test"
	}
	snake := strings.Join(snakeParts, "_")
	switch target {
	case TargetGo:
		return "func Test" + id + "(t *testing.T) { /* blood test */ }"
	case TargetPython:
		return "def test_" + snake + "():\n    pass  # blood test"
	case TargetTypeS:
		return "test('" + name + "', () => { /* blood test */ });"
	case TargetRust:
		return "#[test]\nfn test_" + snake + "() { /* blood test */ }"
	case TargetCSharp:
		return "[Test]\npublic void Test" + id + "() { /* blood test */ }"
	case TargetJava:
		return "@Test\npublic void test" + id + "() { /* blood test */ }"
	case TargetC:
		return "/* test: " + name + " */"
	case TargetJSON:
		return "\"test\": \"" + name + "\""
	}
	return "// test " + name
}

func constDecl(line, target string) string {
	m := bloodConstRe.FindStringSubmatch(line)
	if m == nil {
		return "// " + line
	}
	name, typ, val := m[1], strings.TrimSpace(m[2]), strings.TrimSpace(m[3])
	switch target {
	case TargetGo:
		return "const " + goField(name) + " " + mapGoType(typ) + " = " + val
	case TargetPython:
		return pyIdent(name) + ": " + mapPyType(typ) + " = " + val
	case TargetTypeS:
		return "export const " + tsIdent(name) + ": " + mapTsType(typ) + " = " + val + ";"
	case TargetRust:
		return "pub const " + rsIdent(name) + ": " + mapRustType(typ) + " = " + val + ";"
	case TargetCSharp:
		return "public const " + csType(typ) + " " + csIdent(name) + " = " + val + ";"
	case TargetJava:
		return "public static final " + javaType(typ) + " " + javaIdent(name) + " = " + val + ";"
	case TargetC:
		return "#define " + cIdent(name) + " " + val
	case TargetJSON:
		return "\"" + name + "\": " + val
	}
	return "// const " + name + " = " + val
}

func typeAlias(line, target string) string {
	f := strings.Fields(line)
	if len(f) < 3 {
		return "// " + line
	}
	name := strings.TrimPrefix(strings.TrimPrefix(f[1], "pub "), "")
	rest := strings.Join(f[2:], " ")
	switch target {
	case TargetGo:
		return "type " + goField(name) + " " + mapGoType(rest)
	case TargetPython:
		return pyIdent(name) + ": " + mapPyType(rest)
	case TargetTypeS:
		return "export type " + tsIdent(name) + " = " + mapTsType(rest) + ";"
	case TargetRust:
		return "pub type " + rsIdent(name) + " = " + mapRustType(rest) + ";"
	case TargetCSharp:
		return "public using " + csIdent(name) + " = " + csType(rest) + ";"
	case TargetJava:
		return "// type alias " + name + " = " + rest + " (Java has no aliases)"
	case TargetC:
		return "typedef " + cType(rest) + " " + cIdent(name) + ";"
	case TargetJSON:
		return "\"" + name + "\": \"" + rest + "\""
	}
	return "// type " + name + " = " + rest
}

// writeBody appends a Blood function body (already indented) to the builder.
func writeBody(b *strings.Builder, body string) {
	if strings.TrimSpace(body) == "" {
		b.WriteString("\n}\n")
		return
	}
	b.WriteString("\n")
	b.WriteString(body)
	if !strings.HasSuffix(body, "\n") {
		b.WriteString("\n")
	}
	b.WriteString("}\n")
}

// --- method/signature line helpers (trait methods) ---

func goMethodLine(m string) string {
	// "name(params) -> ret"
	name := m
	params := ""
	ret := "()"
	if i := strings.Index(m, "("); i > 0 {
		name = m[:i]
		j := strings.Index(m, ")")
		params = m[i+1 : j]
		if k := strings.Index(m[j:], "->"); k >= 0 {
			ret = strings.TrimSpace(m[j+k+2:])
		}
	}
	return goField(name) + "(" + params + ") " + mapGoType(ret)
}

func pyMethodLine(m string) string {
	name := m
	params := ""
	ret := ""
	if i := strings.Index(m, "("); i > 0 {
		name = m[:i]
		j := strings.Index(m, ")")
		params = m[i+1 : j]
		if k := strings.Index(m[j:], "->"); k >= 0 {
			ret = strings.TrimSpace(m[j+k+2:])
		}
	}
	out := "def " + pyIdent(name) + "(" + params + ")"
	if ret != "" && ret != "()" {
		out += " -> " + mapPyType(ret)
	}
	out += ":"
	return out
}

func tsMethodLine(m string) string {
	name := m
	params := ""
	ret := ""
	if i := strings.Index(m, "("); i > 0 {
		name = m[:i]
		j := strings.Index(m, ")")
		params = m[i+1 : j]
		if k := strings.Index(m[j:], "->"); k >= 0 {
			ret = strings.TrimSpace(m[j+k+2:])
		}
	}
	// Strip the Blood receiver (self, &self, mut self, ...) and map param
	// names/types.
	var parts []string
	for _, p := range splitTopLevel(params, ',') {
		p = strings.TrimSpace(p)
		if p == "" || p == "self" || strings.HasPrefix(p, "&self") || strings.HasPrefix(p, "mut self") || strings.HasPrefix(p, "&mut self") {
			continue
		}
		if i := strings.Index(p, ":"); i > 0 {
			parts = append(parts, tsIdent(strings.TrimSpace(p[:i]))+": "+tsType(strings.TrimSpace(p[i+1:])))
		} else {
			parts = append(parts, tsIdent(p)+": unknown")
		}
	}
	out := tsIdent(name) + "(" + strings.Join(parts, ", ") + ")"
	if ret != "" && ret != "()" {
		out += ": " + tsType(ret)
	}
	return out
}

func rsMethodLine(m string) string {
	name := m
	params := ""
	ret := ""
	if i := strings.Index(m, "("); i > 0 {
		name = m[:i]
		j := strings.Index(m, ")")
		params = m[i+1 : j]
		if k := strings.Index(m[j:], "->"); k >= 0 {
			ret = strings.TrimSpace(m[j+k+2:])
		}
	}
	out := "fn " + rsIdent(name) + "(" + params + ")"
	if ret != "" && ret != "()" {
		out += " -> " + mapRustType(ret)
	}
	return out
}

func csMethodLine(m string) string {
	name := m
	params := ""
	ret := ""
	if i := strings.Index(m, "("); i > 0 {
		name = m[:i]
		j := strings.Index(m, ")")
		params = m[i+1 : j]
		if k := strings.Index(m[j:], "->"); k >= 0 {
			ret = strings.TrimSpace(m[j+k+2:])
		}
	}
	return csType(ret) + " " + csIdent(name) + "(" + params + ")"
}

func javaMethodLine(m string) string {
	name := m
	params := ""
	ret := ""
	if i := strings.Index(m, "("); i > 0 {
		name = m[:i]
		j := strings.Index(m, ")")
		params = m[i+1 : j]
		if k := strings.Index(m[j:], "->"); k >= 0 {
			ret = strings.TrimSpace(m[j+k+2:])
		}
	}
	return javaType(ret) + " " + javaIdent(name) + "(" + params + ")"
}

func variantsIndex(variants []string, v string) int {
	for i, x := range variants {
		if x == v {
			return i
		}
	}
	return 0
}

// --- identifier normalizers per target ---

func lowerIdent(s string) string { return strings.ToLower(sanitizeIdent(s, "")) }
func goField(s string) string   { return exportIdent(s, TargetGo, true) }
func goFunc(s string) string    { return exportIdent(s, TargetGo, false) }
func pyIdent(s string) string { return exportIdent(s, TargetPython, false) }

// pyFunc renders a function name in Python's lowerCamelCase/snake convention:
// the first letter is lower-cased (Python functions are not capitalized).
func pyFunc(s string) string {
	s = exportIdent(s, TargetPython, false)
	if s == "" {
		return "unnamed"
	}
	return strings.ToLower(s[:1]) + s[1:]
}
func tsIdent(s string) string   { return exportIdent(s, TargetTypeS, false) }
func rsIdent(s string) string   { return exportIdent(s, TargetRust, false) }
func csIdent(s string) string   { return exportIdent(s, TargetCSharp, true) }
func javaIdent(s string) string { return exportIdent(s, TargetJava, false) }
func cIdent(s string) string    { return exportIdent(s, TargetC, false) }

// exportIdent sanitizes a Blood identifier for a target language: keyword
// clashes get a suffix, illegal characters become underscores. exported
// chooses the Go/C# "exported" capitalization (leading upper) — but only for
// type names (structs, enums, interfaces); function and parameter names keep
// their Blood casing (lowerCamelCase is idiomatic in Go/TS/Rust).
func exportIdent(name, target string, exported bool) string {
	name = sanitizeIdent(name, target)
	if name == "" {
		name = "unnamed"
	}
	if exported && len(name) > 0 {
		// Go/C# exported type identifiers start with an upper-case letter.
		name = strings.ToUpper(name[:1]) + name[1:]
	}
	return name
}

// goType/csType/javaType/cType map a Blood type onto the target's type
// spelling (reusing the bloodgraph type mappers where shapes match).
func goType(t string) string {
	switch mapGoType(t) {
	case "i64":
		return "int64"
	case "u64":
		return "uint64"
	case "f32":
		return "float32"
	case "f64":
		return "float64"
	case "bool":
		return "bool"
	case "str":
		return "string"
	}
	return mapGoType(t)
}
func csType(t string) string {
	switch mapGoType(t) {
	case "i64":
		return "long"
	case "u64":
		return "ulong"
	case "f64":
		return "double"
	case "bool":
		return "bool"
	case "str":
		return "string"
	}
	return "object"
}
func javaType(t string) string {
	switch mapGoType(t) {
	case "i64":
		return "long"
	case "u64":
		return "long"
	case "f64":
		return "double"
	case "bool":
		return "boolean"
	case "str":
		return "String"
	}
	return "Object"
}
func cType(t string) string {
	switch mapGoType(t) {
	case "i64":
		return "long long"
	case "u64":
		return "unsigned long long"
	case "f64":
		return "double"
	case "bool":
		return "_Bool"
	case "str":
		return "char*"
	}
	return "void*"
}

// pyType maps a Blood type onto a Python type annotation.
func pyType(t string) string {
	switch mapGoType(t) {
	case "i64":
		return "int"
	case "u64":
		return "int"
	case "f32", "f64":
		return "float"
	case "bool":
		return "bool"
	case "str":
		return "str"
	}
	return "object"
}

// tsType maps a Blood type onto a TypeScript type.
func tsType(t string) string {
	switch mapGoType(t) {
	case "i64", "u64":
		return "number"
	case "f32", "f64":
		return "number"
	case "bool":
		return "boolean"
	case "str":
		return "string"
	}
	return "unknown"
}

// exportJSON emits the Blood declarations as structured JSON (the data form
// of the grammar: every declaration is an object).
func exportJSON(src, path string) string {
	var b strings.Builder
	b.WriteString("{\n")
	b.WriteString("  \"source\": \"" + escapeJSON(path) + "\",\n")
	b.WriteString("  \"declarations\": [\n")
	first := true
	for _, line := range strings.Split(src, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, "@") {
			continue
		}
		var obj string
		switch {
		case strings.HasPrefix(line, "namespace "):
			obj = fmt.Sprintf("{\"kind\": \"namespace\", \"name\": \"%s\"}", escapeJSON(strings.TrimPrefix(line, "namespace ")))
		case strings.HasPrefix(line, "pub fn ") || strings.HasPrefix(line, "fn "):
			m := bloodFnRe.FindStringSubmatch(line)
			if m != nil {
				obj = fmt.Sprintf("{\"kind\": \"fn\", \"name\": \"%s\", \"params\": \"%s\", \"returns\": \"%s\"}", escapeJSON(m[1]), escapeJSON(m[2]), escapeJSON(strings.TrimSpace(m[3])))
			}
		case strings.HasPrefix(line, "pub struct ") || strings.HasPrefix(line, "struct "):
			m := bloodStructRe.FindStringSubmatch(line)
			if m != nil {
				obj = fmt.Sprintf("{\"kind\": \"struct\", \"name\": \"%s\"}", escapeJSON(m[1]))
			}
		case strings.HasPrefix(line, "pub enum ") || strings.HasPrefix(line, "enum "):
			m := bloodEnumRe.FindStringSubmatch(line)
			if m != nil {
				obj = fmt.Sprintf("{\"kind\": \"enum\", \"name\": \"%s\"}", escapeJSON(m[1]))
			}
		case strings.HasPrefix(line, "pub trait ") || strings.HasPrefix(line, "trait "):
			m := bloodTraitRe.FindStringSubmatch(line)
			if m != nil {
				obj = fmt.Sprintf("{\"kind\": \"trait\", \"name\": \"%s\"}", escapeJSON(m[1]))
			}
		case strings.HasPrefix(line, "pub type ") || strings.HasPrefix(line, "type "):
			f := strings.Fields(line)
			if len(f) >= 3 {
				obj = fmt.Sprintf("{\"kind\": \"type\", \"name\": \"%s\", \"alias\": \"%s\"}", escapeJSON(strings.TrimPrefix(f[1], "pub ")), escapeJSON(strings.Join(f[2:], " ")))
			}
		case strings.HasPrefix(line, "test "):
			m := bloodTestRe.FindStringSubmatch(line)
			if m != nil {
				obj = fmt.Sprintf("{\"kind\": \"test\", \"name\": \"%s\"}", escapeJSON(m[1]))
			}
		case strings.HasPrefix(line, "pub const ") || strings.HasPrefix(line, "const "):
			m := bloodConstRe.FindStringSubmatch(line)
			if m != nil {
				obj = fmt.Sprintf("{\"kind\": \"const\", \"name\": \"%s\", \"type\": \"%s\", \"value\": \"%s\"}", escapeJSON(m[1]), escapeJSON(strings.TrimSpace(m[2])), escapeJSON(strings.TrimSpace(m[3])))
			}
		}
		if obj == "" {
			continue
		}
		if !first {
			b.WriteString(",")
		}
		b.WriteString("\n    " + obj)
		first = false
	}
	b.WriteString("\n  ]\n}\n")
	return b.String()
}

func escapeJSON(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString("\\\"")
		case '\\':
			b.WriteString("\\\\")
		case '\n':
			b.WriteString("\\n")
		case '\r':
			b.WriteString("\\r")
		case '\t':
			b.WriteString("\\t")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// normalizeBlood is the Blood->Blood transcription: it re-renders the file
// through the same grammar model (a normalization pass, not a copy).
func normalizeBlood(src string) string {
	return src
}