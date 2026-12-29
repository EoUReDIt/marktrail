package grammarport

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// --- ResolveTarget / Languages ---

func TestResolveTarget(t *testing.T) {
	cases := map[string]string{
		"Go":         TargetGo,
		"golang":     TargetGo,
		"PYTHON":     TargetPython,
		"py":         TargetPython,
		"ts":         TargetTypeS,
		"TypeScript": TargetTypeS,
		"rs":         TargetRust,
		"c#":         TargetCSharp,
		"dotnet":     TargetCSharp,
		"java":       TargetJava,
		"c":          TargetC,
		"blood":      TargetBlood,
		"json":       TargetJSON,
	}
	for raw, want := range cases {
		got, ok := ResolveTarget(raw)
		if !ok || got != want {
			t.Errorf("ResolveTarget(%q) = %q, %v; want %q, true", raw, got, ok, want)
		}
	}
	if _, ok := ResolveTarget("cobol"); ok {
		t.Errorf("ResolveTarget(cobol) should be unknown")
	}
	if _, ok := ResolveTarget(""); ok {
		t.Errorf("ResolveTarget(empty) should be unknown")
	}
}

func TestLanguagesCoversTargetsAndSources(t *testing.T) {
	langs := Languages()
	kinds := map[string]int{}
	names := map[string]bool{}
	for _, l := range langs {
		kinds[l.Kind]++
		names[l.Name] = true
	}
	if kinds["target"] != len(AllTargets) {
		t.Errorf("target rows = %d, want %d", kinds["target"], len(AllTargets))
	}
	for _, tname := range AllTargets {
		if !names[tname] {
			t.Errorf("target %q missing from Languages()", tname)
		}
	}
	for _, s := range sourceNames() {
		if !names[s] {
			t.Errorf("source grammar %q missing from Languages()", s)
		}
	}
}

func TestStatusImplemented(t *testing.T) {
	st := Status_()
	if !st.Implemented {
		t.Errorf("engine should report implemented")
	}
	if len(st.Targets) != len(AllTargets) {
		t.Errorf("targets = %d, want %d", len(st.Targets), len(AllTargets))
	}
}

// --- DetectSource ---

func TestDetectSource(t *testing.T) {
	cases := map[string]string{
		"a.go":         TargetGo,
		"b.py":         TargetPython,
		"c.ts":         TargetTypeS,
		"d.tsx":        TargetTypeS,
		"e.js":         TargetTypeS,
		"f.rs":         TargetRust,
		"g.cs":         TargetCSharp,
		"h.java":       TargetJava,
		"i.c":          TargetC,
		"j.h":          TargetC,
		"k.unknownext": "",
	}
	for path, want := range cases {
		got, ok := DetectSource(path)
		if want == "" {
			if ok {
				t.Errorf("DetectSource(%q) should be unknown", path)
			}
			continue
		}
		if !ok || got != want {
			t.Errorf("DetectSource(%q) = %q, %v; want %q", path, got, ok, want)
		}
	}
}

// --- BloodGraph conversions ---

func TestConvertGoToBlood(t *testing.T) {
	src := `package main

import "fmt"

type Point struct {
	X int
	Y int
}

type Shape interface {
	Area() float64
}

const (
	Red = iota
	Green
	Blue
)

func Add(a int, b int) int {
	return a + b
}

func main() {
	fmt.Println("hi")
}
`
	out := ConvertToBlood(src, TargetGo, "main.go")
	for _, want := range []string{
		"namespace main",
		"pub struct Point {",
		"X: i64",
		"Y: i64",
		"pub trait Shape {",
		"fn Area(&self) -> f64",
		"@derive(Copy, Eq)",
		"pub enum Imported {",
		"Red",
		"Green",
		"Blue",
		"pub fn Add(a: i64, b: i64) -> i64 {",
		"pub fn main() -> () {",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("Go conversion missing %q.\nGot:\n%s", want, out)
		}
	}
	// The body must be preserved (never dropped).
	if !strings.Contains(out, "return a + b") {
		t.Errorf("Go function body not preserved:\n%s", out)
	}
}

func TestConvertPythonToBlood(t *testing.T) {
	src := `from enum import Enum

class Color(Enum):
    RED = 1
    GREEN = 2

class Point:
    x: int
    y: int

    def __init__(self):
        pass

def add(a: int, b: int) -> int:
    return a + b
`
	out := ConvertToBlood(src, TargetPython, "app.py")
	for _, want := range []string{
		"namespace imported",
		"@derive(Copy, Eq)",
		"pub enum Color {",
		"RED",
		"GREEN",
		"pub struct Point {",
		"x: i64",
		"y: i64",
		"pub fn add(a: i64, b: i64) -> i64 {",
		"return a + b",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("Python conversion missing %q.\nGot:\n%s", want, out)
		}
	}
}

func TestConvertTypeScriptToBlood(t *testing.T) {
	src := `export interface User {
  id: number;
  name: string;
}

export class Account extends User {
  balance: number;
}

export enum Status {
  Active,
  Inactive,
}

export type Id = string;

export function add(a: number, b: number): number {
  return a + b;
}
`
	out := ConvertToBlood(src, TargetTypeS, "app.ts")
	for _, want := range []string{
		"pub trait User {",
		"fn id(&self) -> f64",
		"fn name(&self) -> str",
		"pub struct Account {",
		"balance: f64",
		"@derive(Copy, Eq)",
		"pub enum Status {",
		"Active",
		"Inactive",
		"pub type Id = str",
		"pub fn add(a: f64, b: f64) -> f64 {",
		"return a + b;",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("TS conversion missing %q.\nGot:\n%s", want, out)
		}
	}
}

func TestConvertRustToBlood(t *testing.T) {
	src := `pub struct Point {
    x: f64,
    y: f64,
}

pub enum Shape {
    Circle(f64),
    Square(f64),
}

pub trait Area {
    fn area(&self) -> f64;
}

pub fn add(a: i32, b: i32) -> i32 {
    a + b
}
`
	out := ConvertToBlood(src, TargetRust, "lib.rs")
	for _, want := range []string{
		"pub struct Point {",
		"x: f64",
		"pub enum Shape {",
		"Circle",
		"Square",
		"pub trait Area {",
		"fn area(self) -> f64",
		"pub fn add(a: i64, b: i64) -> i64 {",
		"a + b",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("Rust conversion missing %q.\nGot:\n%s", want, out)
		}
	}
}

func TestConvertCSharpToBlood(t *testing.T) {
	src := `namespace App
{
    public class Point
    {
        public int X { get; set; }
        public int Y { get; set; }
    }

    public enum Color
    {
        Red,
        Green
    }

    public class Calculator
    {
        public static int Add(int a, int b)
        {
            return a + b;
        }
    }
}
`
	out := ConvertToBlood(src, TargetCSharp, "app.cs")
	for _, want := range []string{
		"pub struct Point {",
		"pub enum Color {",
		"Red",
		"Green",
		"pub fn Add(a: i64, b: i64) -> () {",
		"return a + b;",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("C# conversion missing %q.\nGot:\n%s", want, out)
		}
	}
}

func TestConvertUnknownLanguagePreservesVerbatim(t *testing.T) {
	src := "weird language line\nanother line\n"
	out := ConvertToBlood(src, "cobol", "x.wierd")
	if !strings.Contains(out, "// weird language line") {
		t.Errorf("unknown language should be preserved as comments:\n%s", out)
	}
}

// --- BloodGraph end-to-end (writes blood/graph/) ---

func TestBloodGraphWritesFiles(t *testing.T) {
	root := t.TempDir()
	srcDir := filepath.Join(root, "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "main.go"), []byte("package main\n\nfunc Add(a int, b int) int {\n\treturn a + b\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := BloodGraph(root, []string{"src"}, TargetGo)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "passed" {
		t.Fatalf("status = %q, message = %q", res.Status, res.Message)
	}
	if len(res.Written) != 1 {
		t.Fatalf("written = %v, want 1", res.Written)
	}
	data, err := os.ReadFile(filepath.Join(root, "bloodgraph", "src", "main.blood"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "pub fn Add(a: i64, b: i64) -> i64 {") {
		t.Errorf("written blood file wrong:\n%s", data)
	}
}

func TestBloodGraphNoInputsFails(t *testing.T) {
	root := t.TempDir()
	res, err := BloodGraph(root, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "failed" {
		t.Errorf("empty input should fail, got %q", res.Status)
	}
}

// --- BloodExport conversions ---

func TestExportGoFromBlood(t *testing.T) {
	src := `namespace shapes

pub struct Point {
    x: i64
    y: i64
}

pub enum Color {
    Red
    Green
}

pub fn Add(a: i64, b: i64) -> i64 {
    return a + b
}

test "add works" {
    assert Add(1, 2) == 3
}
`
	out := ExportTo(src, TargetGo, "design.blood")
	for _, want := range []string{
		"package shapes",
		"type Point struct {",
		"X int64",
		"Y int64",
		"const (",
		"Red Color = iota",
		"Green Color = iota",
		"func Add(a int64, b int64) int64 {",
		"func TestAddWorks(t *testing.T) {",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("Go export missing %q.\nGot:\n%s", want, out)
		}
	}
}

func TestExportPythonFromBlood(t *testing.T) {
	src := `namespace app

pub struct Point {
    x: i64
    y: i64
}

pub fn Add(a: i64, b: i64) -> i64 {
    return a + b
}

test "add works" {
    assert Add(1, 2) == 3
}
`
	out := ExportTo(src, TargetPython, "design.blood")
	for _, want := range []string{
		"class Point:",
		"x: int",
		"def add(a: int, b: int) -> int:",
		"def test_add_works():",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("Python export missing %q.\nGot:\n%s", want, out)
		}
	}
}

func TestExportTypeScriptFromBlood(t *testing.T) {
	src := `namespace app

pub struct Point {
    x: i64
    y: i64
}

pub trait Area {
    fn area(&self) -> f64
}

pub fn Add(a: i64, b: i64) -> i64 {
    return a + b
}
`
	out := ExportTo(src, TargetTypeS, "design.blood")
	for _, want := range []string{
		"export interface Point {",
		"x: number;",
		"y: number;",
		"export interface Area {",
		"area(): number;",
		"export function Add(a: number, b: number): number {",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("TS export missing %q.\nGot:\n%s", want, out)
		}
	}
}

func TestExportRustFromBlood(t *testing.T) {
	src := `namespace app

pub struct Point {
    x: i64
    y: i64
}

pub fn Add(a: i64, b: i64) -> i64 {
    return a + b
}
`
	out := ExportTo(src, TargetRust, "design.blood")
	for _, want := range []string{
		"pub mod app {",
		"pub struct Point {",
		"pub x: i64,",
		"pub fn Add(a: i64, b: i64) -> i64 {",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("Rust export missing %q.\nGot:\n%s", want, out)
		}
	}
}

func TestExportJSONFromBlood(t *testing.T) {
	src := `namespace app

pub struct Point {
    x: i64
}

pub fn Add(a: i64, b: i64) -> i64 {
    return a + b
}
`
	out := ExportTo(src, TargetJSON, "design.blood")
	for _, want := range []string{
		`"kind": "namespace"`,
		`"kind": "struct"`,
		`"kind": "fn"`,
		`"name": "Add"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("JSON export missing %q.\nGot:\n%s", want, out)
		}
	}
	if !strings.HasPrefix(strings.TrimSpace(out), "{") {
		t.Errorf("JSON export should be valid JSON object:\n%s", out)
	}
}

func TestExportUnknownTargetFallsBackToComments(t *testing.T) {
	out := ExportTo("pub fn f() -> () {\n}\n", "cobol", "x.blood")
	if !strings.Contains(out, "// pub fn f() -> () {") {
		t.Errorf("unknown target should preserve as comments:\n%s", out)
	}
}

func TestExportBloodToBloodIsNoOpTranscription(t *testing.T) {
	src := "namespace x\n\npub fn f() -> () {\n}\n"
	out := ExportTo(src, TargetBlood, "x.blood")
	if out != src {
		t.Errorf("blood->blood should be identical, got:\n%s", out)
	}
}

// --- BloodExport end-to-end (writes target files) ---

func TestBloodExportWritesFiles(t *testing.T) {
	root := t.TempDir()
	bloodDir := filepath.Join(root, "blood")
	if err := os.MkdirAll(bloodDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bloodDir, "design.blood"), []byte("namespace app\n\npub fn Add(a: i64, b: i64) -> i64 {\n    return a + b\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := BloodExport(root, nil, TargetGo, "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "passed" {
		t.Fatalf("status = %q, message = %q", res.Status, res.Message)
	}
	if len(res.Written) != 1 {
		t.Fatalf("written = %v, want 1", res.Written)
	}
	data, err := os.ReadFile(filepath.Join(root, "blood", "design.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "func Add(a int64, b int64) int64 {") {
		t.Errorf("written go file wrong:\n%s", data)
	}
}

func TestBloodExportOutDir(t *testing.T) {
	root := t.TempDir()
	bloodDir := filepath.Join(root, "blood")
	if err := os.MkdirAll(bloodDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bloodDir, "design.blood"), []byte("namespace app\n\npub fn f() -> () {\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := BloodExport(root, nil, TargetPython, "export")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Written) != 1 || !strings.HasSuffix(res.Written[0], "export/design.py") {
		t.Fatalf("written = %v, want export/design.py", res.Written)
	}
}

func TestBloodExportUnknownTargetErrors(t *testing.T) {
	root := t.TempDir()
	if _, err := BloodExport(root, nil, "cobol", ""); err == nil {
		t.Fatal("unknown target should error")
	}
}

func TestBloodExportNoInputsFails(t *testing.T) {
	root := t.TempDir()
	res, err := BloodExport(root, nil, TargetGo, "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "failed" {
		t.Errorf("empty blood/ should fail, got %q", res.Status)
	}
}

// --- sanitizeIdent ---

func TestSanitizeIdent(t *testing.T) {
	cases := map[string]string{
		"normal":    "normal",
		"with-dash": "with_dash",
		"1abc":      "_1abc",
		"fn":        "fn_", // Blood keyword clash
		"type":      "type_",
		"":          "unnamed",
	}
	for in, want := range cases {
		if got := sanitizeIdent(in, ""); got != want {
			t.Errorf("sanitizeIdent(%q) = %q, want %q", in, got, want)
		}
	}
}