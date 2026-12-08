package compiler

import (
	"strings"
	"testing"
)

func compileToC(t *testing.T, src string) string {
	t.Helper()
	lex := NewLexer("test.nn", src)
	toks, err := lex.Tokenize()
	if err != nil {
		t.Fatalf("lex error: %v", err)
	}
	p := NewParser(toks)
	prog, err := p.ParseProgram()
	if err != nil {
		t.Fatalf("parse error: %v", err)
	}
	chk := NewChecker(prog)
	if err := chk.Check(); err != nil {
		t.Fatalf("check error: %v", err)
	}
	cg := NewCodegen(prog, chk)
	return cg.Generate()
}

func TestDeferOnEarlyReturn(t *testing.T) {
	src := `
extern void free(void* p);
extern void* malloc(usize s);

int Foo(bool early) {
    void* p = malloc(16);
    defer free(p);
    if (early) {
        return 42;
    }
    return 10;
}
`
	c := compileToC(t, src)
	if strings.Count(c, "free(p);") != 3 {
		t.Fatalf("expected defer free(p) emitted at early return, normal return, and block exit; got:\n%s", c)
	}
}

func TestSlicesAndForeach(t *testing.T) {
	src := `
int Sum(Span<int> s) {
    int total = 0;
    foreach (var x in s) {
        total += x;
    }
    return total;
}

int Main() {
    int[3] a = { 1, 2, 3 };
    return Sum(a[0..3]);
}
`
	c := compileToC(t, src)
	if !strings.Contains(c, "nn_slice_i32") {
		t.Fatalf("expected nn_slice_i32 typedef in generated C:\n%s", c)
	}
}

func TestStructMethodsAndPointers(t *testing.T) {
	src := `
struct Counter {
    public int val;
    public void Inc(int by) {
        this.val += by;
    }
}

int Main() {
    var c = new Counter { val = 5 };
    Counter* ptr = &c;
    ptr->Inc(7);
    return ptr->val;
}
`
	c := compileToC(t, src)
	if !strings.Contains(c, "Counter_Inc(ptr, 7)") {
		t.Fatalf("expected Counter_Inc(ptr, 7) in generated C:\n%s", c)
	}
}

func TestStringFrontendRejectsInvalidOps(t *testing.T) {
	cases := []string{
		`int Main() { str a = "x"; str b = "y"; str c = a + b; return 0; }`,
		`int Main() { str a = "abc"; a[0] = 'z'; return 0; }`,
	}
	for _, src := range cases {
		lex := NewLexer("test.nn", src)
		toks, err := lex.Tokenize()
		if err != nil {
			t.Fatalf("lex error: %v", err)
		}
		p := NewParser(toks)
		prog, err := p.ParseProgram()
		if err != nil {
			t.Fatalf("parse error: %v", err)
		}
		chk := NewChecker(prog)
		if err := chk.Check(); err == nil {
			t.Fatalf("expected typechecker error for %s, got nil", src)
		}
	}
}

func TestTryCatchAndAsyncCodegen(t *testing.T) {
	src := `
async int Work(int x) {
    if (x < 0) {
        throw "negativo";
    }
    return x * 2;
}

int Main() {
    int res = 0;
    try {
        var t = Work(21);
        res = await t;
    } catch (var e) {
        res = -1;
    } finally {
        res += 0;
    }
    return res;
}
`
	c := compileToC(t, src)
	if !strings.Contains(c, "nn_await_i32") || !strings.Contains(c, "setjmp") {
		t.Fatalf("expected async await and setjmp in generated C:\n%s", c)
	}
}

func TestDeferInBreakAndContinue(t *testing.T) {
	src := `
extern void free(void* p);
extern void* malloc(usize s);

void LoopTest(bool stop) {
    for (int i = 0; i < 5; i++) {
        void* p = malloc(8);
        defer free(p);
        if (i == 1) {
            continue;
        }
        if (stop) {
            break;
        }
    }
}
`
	c := compileToC(t, src)
	if strings.Count(c, "free(p);") != 3 {
		t.Fatalf("expected free(p) on continue, break, and normal loop exit (3 times), got %d:\n%s", strings.Count(c, "free(p);"), c)
	}
}

func TestReturnInsideTryRunsFinally(t *testing.T) {
	src := `
extern void Cleanup();

int Foo() {
    try {
        return 42;
    } finally {
        Cleanup();
    }
    return 0;
}
`
	c := compileToC(t, src)
	retIdx := strings.Index(c, "return _nn_t")
	cleanIdx := strings.Index(c, "Cleanup();")
	if retIdx == -1 || cleanIdx == -1 || cleanIdx > retIdx {
		t.Fatalf("expected Cleanup() from finally to run before return:\n%s", c)
	}
}

func TestCheckerRejectsInvalidTypesBeforeGCC(t *testing.T) {
	cases := []string{
		`int Main() { int x = "abc"; return x; }`,
		`int Main() { return "abc"; }`,
		`void F() { return 1; }`,
		`int Main() { break; return 0; }`,
		`int Main() { UnknownType x; return 0; }`,
		`int Main() { int[2] a = {1, 2}; return a["k"]; }`,
		`int Main() { int* p = &123; return 0; }`,
		`int Main() { if ("abc") { return 1; } return 0; }`,
	}
	for _, src := range cases {
		lex := NewLexer("test.nn", src)
		toks, err := lex.Tokenize()
		if err != nil {
			continue
		}
		p := NewParser(toks)
		prog, err := p.ParseProgram()
		if err != nil {
			continue
		}
		chk := NewChecker(prog)
		if err := chk.Check(); err == nil {
			t.Fatalf("expected typechecker error for %s, got nil", src)
		}
	}
}
