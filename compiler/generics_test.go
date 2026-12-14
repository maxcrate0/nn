package compiler

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenericFunctionsCLI(t *testing.T) {
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("gcc required for nn CLI execution")
	}
	dir := t.TempDir()
	spanPath, err := filepath.Abs("../std/span.nn")
	if err != nil {
		t.Fatal(err)
	}
	span, err := os.ReadFile(spanPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "span.nn"), span, 0644); err != nil {
		t.Fatal(err)
	}
	main := `
import "span.nn" as spans;
struct Box { i32 num; }

T Identity<T, U>(T value, U unused) {
    T result = value;
    return result;
}

int Answer() { return 42; }
i32 Negate(i32 value) { return -value; }

T Apply<T>(fn(T)->T callback, T value) {
    return callback(value);
}

int Main() {
    i32 _nn_generic_0 = 99;
    u8[3] bytes = { 5, 10, 15 };
    i32[3] ints = { 100, 200, 300 };
    u8 byteValue = 0;
    i32 intValue = 0;
    Span<u8> byteSlice = bytes[..];
    Span<i32> intSlice = ints[..];
    if (!spans.TrySlice::<u8>(bytes[..], 1, 3, &byteSlice)) { return 1; }
    if (!spans.TrySlice::<i32>(ints[..], 0, 2, &intSlice)) { return 2; }
    if (!spans.TryGet::<u8>(byteSlice, 0, &byteValue) || byteValue != 10) { return 3; }
    if (!spans.TryGet::<i32>(intSlice, 1, &intValue) || intValue != 200) { return 4; }
    if (spans.TryGet::<byte>(byteSlice, 2, &byteValue) || byteValue != 10) { return 5; }
    if (spans.TrySlice::<i32>(ints[..], 2, 1, &intSlice) || intSlice.len != 2) { return 6; }
    Box box = new Box { num = 42 };
    Box copy = Identity::<Box, i32*>(box, &intValue);
    if (copy.num != 42) { return 7; }
    fn()->i32 Identity = Answer;
    if (Identity() != 42 || _nn_generic_0 != 99) { return 8; }
    if (Apply::<i32>(Negate, intValue) != -200) { return 9; }
    return 0;
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.nn"), []byte(main), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "run", ".", "run", filepath.Join(dir, "main.nn"))
	cmd.Dir = ".."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("nn CLI failed: %v\n%s", err, out)
	}
}

func TestGenericFunctionErrors(t *testing.T) {
	const identity = `T Identity<T>(T x) { return x; }`
	for _, tc := range []struct {
		name string
		src  string
		want string
	}{
		{"missing arguments", identity + ` int Main() { return Identity(1); }`, "requires explicit type arguments"},
		{"wrong arity", identity + ` int Main() { return Identity::<i32, u8>(1); }`, "expects 1 type arguments, got 2"},
		{"not generic", `int F() { return 0; } int Main() { return F::<i32>(); }`, "is not a generic function"},
		{"unknown type", identity + ` int Main() { return Identity::<Missing>(1); }`, "unsupported generic type argument Missing"},
		{"callback argument", identity + ` int Main() { return Identity::<fn(i32)->i32>(1); }`, "unsupported generic type argument fn"},
		{"invalid concrete body", `T Bad<T>(T x) { return x.noSuchMember; } int Main() { return Bad::<i32>(1); }`, "member"},
		{"expanding recursion", `int Grow<T>() { return Grow::<T*>(); } int Main() { return Grow::<i32>(); }`, "specialization limit"},
		{"duplicate parameter", `void F<T,T>() { }`, "duplicate type parameter"},
		{"duplicate template", identity + identity, "duplicate function"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tokens, err := NewLexer("generic.nn", tc.src).Tokenize()
			if err != nil {
				t.Fatal(err)
			}
			p, err := NewParser(tokens).ParseProgram()
			if err == nil {
				err = NewChecker(p).Check()
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
		})
	}
}

func TestGenericRecursionAndAliasReuse(t *testing.T) {
	c := compileToC(t, `
T Last<T>(Span<T> items, usize i) {
    if (i + 1 == items.len) { return items[i]; }
    return Last::<T>(items, i + 1);
}

int Main() {
    i32[2] items = { 1, 2 };
    return Last::<i32>(items[..], 0) - Last::<int>(items[..], 0);
}
`)
	if strings.Contains(c, "_nn_generic_1") || !strings.Contains(c, "_nn_generic_0") {
		t.Fatalf("expected one specialization:\n%s", c)
	}
}

func TestGenericSpecializationBudgetIsPerRoot(t *testing.T) {
	var declarations, calls strings.Builder
	for i := 0; i <= maxSpecializationsPerRoot; i++ {
		fmt.Fprintf(&declarations, "T F%d<T>(T value) { return value; }\n", i)
		fmt.Fprintf(&calls, "F%d::<i32>(0);\n", i)
	}
	compileToC(t, declarations.String()+"int Main() {\n"+calls.String()+"return 0;\n}")
}
