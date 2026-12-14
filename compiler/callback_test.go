package compiler

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCallbackCExecution(t *testing.T) {
	var cc string
	for _, name := range []string{"cc", "gcc", "clang"} {
		if path, err := exec.LookPath(name); err == nil {
			cc = path
			break
		}
	}
	if cc == "" {
		t.Skip("no C compiler (cc, gcc, or clang) found")
	}

	generated := compileToC(t, `
extern i32 CallC(fn(i32, void*) -> i32 cb, i32 x, void* data);
extern void CallNoArgs(fn() -> void cb);
extern fn(i32, void*) -> i32 GetC();
extern i32 Identity(i32 x, void* data);

i32 AddData(i32 x, void* data) {
    return x + *cast<i32*>(data);
}
void Empty() {}
const fn(i32, void*) -> i32 saved = AddData;
i32 F() { return 42; }
i32 _nn_callback_init_1() { return 7; }

i32 Invoke(fn(i32, void*) -> i32 cb, i32 x, void* data) {
    return cb(x, data);
}
i32 Main() {
    i32 bias = 40;
    fn(i32, void*) -> i32 AddData = saved;
    fn() -> i32 F = F;
    i32 collision = _nn_callback_init_1();
    {
        fn() -> i32 F = F;
        if (F() != 42) { return 1; }
    }
    var received = GetC();
    CallNoArgs(Empty);
    return Invoke(AddData, 2, &bias) +
           CallC(AddData, 2, &bias) +
           CallC(Identity, 2, null) +
           received(2, null) + F() + collision - 137;
}
`)
	host := `
#include <stdint.h>
int32_t CallC(int32_t (*cb)(int32_t, void*), int32_t x, void* data) {
    return cb(x, data);
}
void CallNoArgs(void (*cb)(void)) {
    cb();
}
int32_t Identity(int32_t x, void* data) {
    (void)data;
    return x;
}
int32_t (*GetC(void))(int32_t, void*) {
    return Identity;
}
`

	dir := t.TempDir()
	nnFile, hostFile := filepath.Join(dir, "generated.c"), filepath.Join(dir, "host.c")
	for path, contents := range map[string]string{nnFile: generated, hostFile: host} {
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	executable := filepath.Join(dir, "callback")
	if runtime.GOOS == "windows" {
		executable += ".exe"
	}
	if output, err := exec.Command(cc, "-std=c11", "-Werror=incompatible-pointer-types", nnFile, hostFile, "-o", executable).CombinedOutput(); err != nil {
		t.Fatalf("C compilation failed: %v\n%s\n%s", err, output, generated)
	}
	if output, err := exec.Command(executable).CombinedOutput(); err != nil {
		t.Fatalf("callback program failed: %v\n%s", err, output)
	}
}

func TestCallbackRejectsInvalidTypes(t *testing.T) {
	cases := []struct {
		name, source, diagnostic string
	}{
		{"parameter mismatch", `
            extern void Accept(fn(i32) -> i32 cb);
            i32 Wrong(i64 x) { return 0; }
            i32 Main() { Accept(Wrong); return 0; }
        `, "expects fn(i32) -> i32, got fn(i64) -> i32"},
		{"result mismatch", `
            i64 Wrong(i32 x) { return 0; }
            i32 Main() { fn(i32) -> i32 cb = Wrong; return 0; }
        `, "cannot initialize"},
		{"async", `
            async i32 Work(i32 x) { return x; }
            i32 Main() { var cb = Work; return 0; }
        `, "cannot be used as a callback"},
		{"argument count", `
            i32 Run(fn(i32) -> i32 cb) { return cb(); }
        `, "callback cb expects 1 args, got 0"},
		{"argument type", `
            i32 Run(fn(i32) -> i32 cb) { return cb(null); }
        `, "callback cb arg 1 expects i32"},
		{"void parameter", `
            extern void Accept(fn(void) -> i32 cb);
        `, "callback parameters cannot be void"},
		{"variadic extern", `
            extern i32 Variadic(i32 x, ...);
            i32 Main() { var cb = Variadic; return 0; }
        `, "variadic extern"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tokens, err := NewLexer("test.nn", tc.source).Tokenize()
			if err != nil {
				t.Fatal(err)
			}
			prog, err := NewParser(tokens).ParseProgram()
			if err != nil {
				t.Fatal(err)
			}
			if err := NewChecker(prog).Check(); err == nil || !strings.Contains(err.Error(), tc.diagnostic) {
				t.Fatalf("expected %q, got %v", tc.diagnostic, err)
			}
		})
	}
}
