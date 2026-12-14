package compiler

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeModuleSources(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, source := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "entry.nn")
}

func TestModuleExportsAndScope(t *testing.T) {
	entry := writeModuleSources(t, map[string]string{
		"legacy.nn": `i32 Legacy() { return 4; }`,
		"one.nn": `
module Counter;
import "legacy.nn";
private i32 hidden() { return Legacy(); }
public const i32 Step = 2;
public struct Counter { i32 value; i32 Get() { return this->value; } }
public Counter New(i32 value) { return new Counter { value = hidden() + value }; }
`,
		"two.nn": `
module Counter;
import "one.nn" as first;
i32 hidden() { return 8; }
i32 Main() { return 999; }
public const i32 Step = 3;
public struct Counter { i32 value; }
public i32 New(i32 value) { return first.Step + Step + hidden() + value; }
`,
		"entry.nn": `
module Application;
import "one.nn" as one;
import "./one.nn" as alsoOne;
import "two.nn" as two;
i32 Main() {
    one.Counter value = alsoOne.New(1);
    one.Counter* pointer = &value;
    two.Counter other = new two.Counter { value = two.New(one.Step) };
    {
        two.Counter one = other;
        other.value = one.value + 1;
    }
    return pointer->Get() + other.value - 21;
}
`,
	})
	program, err := LoadProgram(entry)
	if err != nil {
		t.Fatal(err)
	}
	if len(program.Structs) != 2 || program.Structs[0].Name == program.Structs[1].Name {
		t.Fatalf("wanted two distinct struct names: %#v", program.Structs)
	}
	checker := NewChecker(program)
	if err := checker.Check(); err != nil {
		t.Fatal(err)
	}
	if generated := NewCodegen(program, checker).Generate(); strings.Count(generated, "int main(void)") != 1 {
		t.Fatalf("wanted exactly one emitted entry point:\n%s", generated)
	}
}

func TestModuleImportErrors(t *testing.T) {
	for _, tc := range []struct {
		name, source, want string
	}{
		{"private function", `import "lib.nn" as m; i32 Main() { return m.hidden(); }`, "m.hidden is private"},
		{"private constant", `import "lib.nn" as m; i32 Main() { return m.Secret; }`, "m.Secret is private"},
		{"private type", `import "lib.nn" as m; i32 Main() { m.Hidden value; return 0; }`, "m.Hidden is private"},
		{"absent member", `import "lib.nn" as m; i32 Main() { return m.Missing(); }`, `has no declaration "Missing"`},
		{"duplicate alias", `import "lib.nn" as m; import "lib.nn" as m;`, `duplicate import alias "m"`},
		{"missing alias", `import "lib.nn";`, "must be imported with an alias"},
		{"non-module", `import "legacy.nn" as m;`, "is not a module"},
		{"unknown type qualifier", `import "lib.nn" as m; unknown.Visible Make() { }`, `unknown import alias "unknown"`},
		{"alias is not transitive", `module Entry; import "middle.nn" as m; i32 Main() { return m.Visible(); }`, `has no declaration "Visible"`},
		{"cycle", `module Entry; import "cycle.nn" as m;`, "module import cycle"},
		{"legacy name not imported", `import "legacy.nn"; import "unrelated.nn" as m;`, `"Legacy" is not visible in module "Unrelated"`},
		{"hidden legacy import", `import "boxed.nn" as m; i32 Main() { return Legacy(); }`, `"Legacy" is not visible in this legacy source`},
		{"hidden legacy import in plain dependency", `import "consumer.nn"; import "boxed.nn" as m;`, `"Legacy" is not visible in this legacy source`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := writeModuleSources(t, map[string]string{
				"entry.nn":     tc.source,
				"lib.nn":       `module Lib; struct Hidden {} public struct Visible {} const i32 Secret = 1; i32 hidden() { return Secret; }`,
				"legacy.nn":    `i32 Legacy() { return 9; }`,
				"middle.nn":    `module Middle; import "lib.nn" as m;`,
				"cycle.nn":     `module Cycle; import "entry.nn" as m;`,
				"unrelated.nn": `module Unrelated; i32 MissingImport() { return Legacy(); }`,
				"boxed.nn":     `module Boxed; import "legacy.nn"; public i32 Run() { return Legacy(); }`,
				"consumer.nn":  `i32 Consume() { return Legacy(); }`,
			})
			_, err := LoadProgram(entry)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestModulePrivateLegacyClosures(t *testing.T) {
	entry := writeModuleSources(t, map[string]string{
		"entry.nn": `
import "one.nn" as one;
import "two.nn" as two;
import "consumer.nn";
import "shared-root.nn";
i32 Main() { return one.Run() + two.Run() + Consume() - 19; }
`,
		"consumer.nn":    `i32 Consume() { return Legacy(); }`,
		"shared-root.nn": `i32 Legacy() { return 4; }`,
		"one.nn":         `module One; import "helper-one.nn"; public i32 Run() { return Wrap(Legacy()); }`,
		"two.nn":         `module Two; import "helper-two.nn"; public i32 Run() { return Wrap(Legacy()); }`,
		"helper-one.nn":  `import "legacy-one.nn"; i32 Wrap(Result r) { return r.value + 1; }`,
		"helper-two.nn":  `import "legacy-two.nn"; i32 Wrap(Result r) { return r.value + 2; }`,
		"legacy-one.nn":  `struct Result { i32 value; } Result Legacy() { return new Result { value = 5 }; }`,
		"legacy-two.nn":  `struct Result { i32 value; } Result Legacy() { return new Result { value = 7 }; }`,
	})
	program, err := LoadProgram(entry)
	if err != nil {
		t.Fatal(err)
	}
	if err := NewChecker(program).Check(); err != nil {
		t.Fatal(err)
	}
	if program.Structs[0].Name == program.Structs[1].Name {
		t.Fatal("private legacy dependency types were merged")
	}
}
