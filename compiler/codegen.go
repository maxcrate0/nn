package compiler

import (
	"fmt"
	"strings"
)

type cleanupFrame struct {
	defers       []Stmt
	isLoop       bool
	tryFrameVar  string
	finallyBlock *BlockStmt
}

type Codegen struct {
	prog       *Program
	checker    *Checker
	sb         strings.Builder
	indent     int
	tmpCounter int
	slices     map[string]*TypeRef // mangled -> elem type
	tasks      map[string]*TypeRef // mangled -> elem type
	callbacks  []*TypeRef
	callbackID map[string]int
	userNames  map[string]bool
	hasTry     bool
	hasAsync   bool
	frames     []cleanupFrame
	curFunc    *FuncDecl
}

func NewCodegen(prog *Program, checker *Checker) *Codegen {
	return &Codegen{
		prog:       prog,
		checker:    checker,
		slices:     make(map[string]*TypeRef),
		tasks:      make(map[string]*TypeRef),
		callbackID: make(map[string]int),
		userNames:  make(map[string]bool),
	}
}

func (g *Codegen) nextTmp() string {
	g.tmpCounter++
	return fmt.Sprintf("_nn_t%d", g.tmpCounter)
}

func (g *Codegen) nextCallbackInitTmp() string {
	for {
		g.tmpCounter++
		name := fmt.Sprintf("_nn_callback_init_%d", g.tmpCounter)
		if !g.userNames[name] {
			return name
		}
	}
}

func (g *Codegen) line(format string, args ...any) {
	for i := 0; i < g.indent; i++ {
		g.sb.WriteString("    ")
	}
	g.sb.WriteString(fmt.Sprintf(format, args...))
	g.sb.WriteByte('\n')
}

func (g *Codegen) mangleType(t *TypeRef) string {
	switch t.Kind {
	case TypeVoid:
		return "void"
	case TypeBool:
		return "bool"
	case TypeChar:
		return "char"
	case TypeI8:
		return "i8"
	case TypeI16:
		return "i16"
	case TypeI32:
		return "i32"
	case TypeI64:
		return "i64"
	case TypeU8:
		return "u8"
	case TypeU16:
		return "u16"
	case TypeU32:
		return "u32"
	case TypeU64:
		return "u64"
	case TypeISize:
		return "isize"
	case TypeUSize:
		return "usize"
	case TypeF32:
		return "f32"
	case TypeF64:
		return "f64"
	case TypeStr:
		return "str"
	case TypeError:
		return "error"
	case TypeTask:
		return "task_" + g.mangleType(t.Elem)
	case TypeStruct:
		return t.Name
	case TypePtr:
		return "ptr_" + g.mangleType(t.Elem)
	case TypeSlice:
		return "slice_" + g.mangleType(t.Elem)
	case TypeArray:
		return fmt.Sprintf("arr%d_%s", t.ArrayLen, g.mangleType(t.Elem))
	case TypeFunc:
		return fmt.Sprintf("fn_%d", g.callbackID[t.String()])
	}
	return "unk"
}

func (g *Codegen) registerType(t *TypeRef) {
	if t == nil {
		return
	}
	switch t.Kind {
	case TypeFunc:
		key := t.String()
		if _, ok := g.callbackID[key]; !ok {
			for _, param := range t.FnParams {
				g.registerType(param)
			}
			g.registerType(t.FnReturn)
			g.callbacks = append(g.callbacks, t)
			g.callbackID[key] = len(g.callbacks)
		}
	case TypePtr, TypeArray:
		g.registerType(t.Elem)
	case TypeSlice:
		g.registerType(t.Elem)
		key := g.mangleType(t.Elem)
		if _, ok := g.slices[key]; !ok {
			g.slices[key] = t.Elem
		}
	case TypeTask:
		g.hasAsync = true
		g.hasTry = true
		g.registerType(t.Elem)
		key := g.mangleType(t.Elem)
		if _, ok := g.tasks[key]; !ok {
			g.tasks[key] = t.Elem
		}
	}
}

func (g *Codegen) collectSlices() {
	for _, ext := range g.prog.Externs {
		g.userNames[ext.Name] = true
		g.registerType(ext.RetType)
		for _, p := range ext.Params {
			g.registerType(p.Type)
		}
	}
	for _, c := range g.prog.Consts {
		g.userNames[c.Name] = true
		g.registerType(c.Type)
		g.collectExprSlices(c.Value)
	}
	for _, st := range g.prog.Structs {
		g.userNames[st.Name] = true
		for _, f := range st.Fields {
			g.registerType(f.Type)
		}
		for _, m := range st.Methods {
			g.collectFuncSlices(m)
		}
	}
	for _, fn := range g.prog.Funcs {
		g.collectFuncSlices(fn)
	}
}

func (g *Codegen) collectFuncSlices(fn *FuncDecl) {
	name := fn.Name
	if fn.Owner != "" {
		name = fn.Owner + "_" + name
	}
	g.userNames[name] = true
	if fn.IsAsync {
		g.hasAsync = true
		g.hasTry = true
	}
	g.registerType(fn.RetType)
	for _, p := range fn.Params {
		g.userNames[p.Name] = true
		g.registerType(p.Type)
	}
	g.collectBlockSlices(fn.Body)
}

func (g *Codegen) collectBlockSlices(blk *BlockStmt) {
	if blk == nil {
		return
	}
	for _, st := range blk.Stmts {
		switch s := st.(type) {
		case *BlockStmt:
			g.collectBlockSlices(s)
		case *VarStmt:
			g.userNames[s.Name] = true
			g.registerType(s.Type)
			g.collectExprSlices(s.Init)
		case *IfStmt:
			g.collectExprSlices(s.Cond)
			g.collectBlockSlices(s.Then)
			if b, ok := s.Else.(*BlockStmt); ok {
				g.collectBlockSlices(b)
			} else if i, ok := s.Else.(*IfStmt); ok {
				g.collectBlockSlices(&BlockStmt{Stmts: []Stmt{i}})
			}
		case *WhileStmt:
			g.collectExprSlices(s.Cond)
			g.collectBlockSlices(s.Body)
		case *ForStmt:
			g.collectBlockSlices(&BlockStmt{Stmts: []Stmt{s.Init}})
			g.collectExprSlices(s.Cond)
			g.collectExprSlices(s.Post)
			g.collectBlockSlices(s.Body)
		case *ForeachStmt:
			g.userNames[s.VarName] = true
			g.registerType(s.VarType)
			g.collectExprSlices(s.Iter)
			g.collectBlockSlices(s.Body)
		case *ReturnStmt:
			g.collectExprSlices(s.Value)
		case *DeferStmt:
			g.collectBlockSlices(&BlockStmt{Stmts: []Stmt{s.Body}})
		case *TryStmt:
			g.userNames[s.CatchVar] = true
			g.hasTry = true
			g.collectBlockSlices(s.TryBlock)
			g.collectBlockSlices(s.CatchBlock)
			g.collectBlockSlices(s.FinallyBlock)
		case *ThrowStmt:
			g.hasTry = true
			g.collectExprSlices(s.Value)
		case *ExprStmt:
			g.collectExprSlices(s.Expr)
		}
	}
}

func (g *Codegen) collectExprSlices(e Expr) {
	if e == nil {
		return
	}
	g.registerType(e.GetType())
	switch ex := e.(type) {
	case *AssignExpr:
		g.collectExprSlices(ex.Left)
		g.collectExprSlices(ex.Right)
	case *BinaryExpr:
		g.collectExprSlices(ex.Left)
		g.collectExprSlices(ex.Right)
	case *UnaryExpr:
		g.collectExprSlices(ex.Operand)
	case *TernaryExpr:
		g.collectExprSlices(ex.Cond)
		g.collectExprSlices(ex.Then)
		g.collectExprSlices(ex.Else)
	case *CallExpr:
		g.collectExprSlices(ex.Callee)
		for _, a := range ex.Args {
			g.collectExprSlices(a)
		}
	case *IndexExpr:
		g.collectExprSlices(ex.Target)
		g.collectExprSlices(ex.Index)
	case *SliceExpr:
		g.collectExprSlices(ex.Target)
		g.collectExprSlices(ex.Start)
		g.collectExprSlices(ex.End)
	case *MemberExpr:
		g.collectExprSlices(ex.Target)
	case *CastExpr:
		g.registerType(ex.TargetType)
		g.collectExprSlices(ex.Value)
	case *AwaitExpr:
		g.hasAsync = true
		g.hasTry = true
		g.collectExprSlices(ex.Operand)
	case *SizeofExpr:
		g.registerType(ex.TargetType)
	case *ArrayLitExpr:
		for _, el := range ex.Elems {
			g.collectExprSlices(el)
		}
	case *StructLitExpr:
		for _, f := range ex.Fields {
			g.collectExprSlices(f.Value)
		}
	}
}

func (g *Codegen) cType(t *TypeRef) string {
	if t == nil {
		return "void"
	}
	switch t.Kind {
	case TypeVoid:
		return "void"
	case TypeBool:
		return "bool"
	case TypeChar:
		return "char"
	case TypeI8:
		return "int8_t"
	case TypeI16:
		return "int16_t"
	case TypeI32:
		return "int32_t"
	case TypeI64:
		return "int64_t"
	case TypeU8:
		return "uint8_t"
	case TypeU16:
		return "uint16_t"
	case TypeU32:
		return "uint32_t"
	case TypeU64:
		return "uint64_t"
	case TypeISize:
		return "ptrdiff_t"
	case TypeUSize:
		return "size_t"
	case TypeF32:
		return "float"
	case TypeF64:
		return "double"
	case TypeStr:
		return "nn_str"
	case TypeError:
		return "nn_error"
	case TypeTask:
		return "nn_task_" + g.mangleType(t.Elem) + "*"
	case TypeStruct:
		return t.Name
	case TypePtr:
		return g.cType(t.Elem) + "*"
	case TypeSlice:
		return "nn_slice_" + g.mangleType(t.Elem)
	case TypeFunc:
		return "_nn_callback_" + g.mangleType(t)
	}
	return "void"
}

func (g *Codegen) cDecl(t *TypeRef, name string) string {
	if t.Kind == TypeArray {
		return fmt.Sprintf("%s %s[%d]", g.cType(t.Elem), name, t.ArrayLen)
	}
	return fmt.Sprintf("%s %s", g.cType(t), name)
}

func (g *Codegen) Generate() string {
	g.collectSlices()

	g.line("/* Generated by nnc (nn compiler) */")
	g.line("#include <stdint.h>")
	g.line("#include <stdbool.h>")
	g.line("#include <stddef.h>")
	if g.hasTry {
		g.line("#include <setjmp.h>")
	}
	if g.hasAsync {
		g.line("#ifdef _WIN32")
		g.line("typedef void* nn_thread_t;")
		g.line("typedef unsigned long (__stdcall *nn_thread_fn)(void*);")
		g.line("__declspec(dllimport) void* __stdcall CreateThread(void*, size_t, nn_thread_fn, void*, unsigned long, unsigned long*);")
		g.line("__declspec(dllimport) unsigned long __stdcall WaitForSingleObject(void*, unsigned long);")
		g.line("__declspec(dllimport) int __stdcall CloseHandle(void*);")
		g.line("#else")
		g.line("#include <pthread.h>")
		g.line("typedef pthread_t nn_thread_t;")
		g.line("#endif")
	}
	g.line("")
	g.line("typedef struct { const uint8_t* ptr; size_t len; } nn_str;")
	g.line("static inline bool nn_str_eq(nn_str a, nn_str b) { if (a.len != b.len) return false; for (size_t i = 0; i < a.len; i++) if (a.ptr[i] != b.ptr[i]) return false; return true; }")
	g.line("static inline nn_str nn_str_slice(nn_str s, size_t start, size_t end) { if (start > s.len) start = s.len; if (end > s.len) end = s.len; if (end < start) end = start; return (nn_str){ .ptr = s.ptr + start, .len = end - start }; }")
	g.line("typedef struct { nn_str message; int32_t code; } nn_error;")
	if g.hasTry {
		g.line("extern void abort(void);")
		g.line("typedef struct nn_try_frame { jmp_buf env; struct nn_try_frame* prev; } nn_try_frame;")
		g.line("static _Thread_local nn_try_frame* _nn_try_top = NULL;")
		g.line("static _Thread_local nn_error _nn_cur_err = {0};")
		g.line("static inline void nn_throw_err(nn_error e) { _nn_cur_err = e; if (_nn_try_top) { longjmp(_nn_try_top->env, 1); } abort(); }")
	}
	if g.hasAsync {
		g.line("extern void* calloc(size_t, size_t);")
		g.line("extern void free(void*);")
	}
	g.line("")

	// Forward-declare structs
	for _, st := range g.prog.Structs {
		g.line("typedef struct %s %s;", st.Name, st.Name)
	}
	if len(g.prog.Structs) > 0 {
		g.line("")
	}

	if len(g.callbacks) > 0 {
		g.line("#if defined(_WIN32) && (defined(_MSC_VER) || defined(__i386__))")
		g.line("#define NN_CDECL __cdecl")
		g.line("#else")
		g.line("#define NN_CDECL")
		g.line("#endif")
		for _, callback := range g.callbacks {
			params := make([]string, 0, len(callback.FnParams))
			for _, param := range callback.FnParams {
				params = append(params, g.cType(param))
			}
			if len(params) == 0 {
				params = append(params, "void")
			}
			g.line("typedef %s (NN_CDECL *%s)(%s);", g.cType(callback.FnReturn), g.cType(callback), strings.Join(params, ", "))
		}
		g.line("")
	}

	// Slice typedefs
	for key, elem := range g.slices {
		ct := g.cType(elem)
		g.line("typedef struct { %s* ptr; size_t len; } nn_slice_%s;", ct, key)
		g.line("static inline nn_slice_%s nn_slice_%s_sub(nn_slice_%s s, size_t start, size_t end) { if (start > s.len) start = s.len; if (end > s.len) end = s.len; if (end < start) end = start; return (nn_slice_%s){ .ptr = s.ptr + start, .len = end - start }; }", key, key, key, key)
	}
	if len(g.slices) > 0 {
		g.line("")
	}

	// Task typedefs & await helpers
	for key, elem := range g.tasks {
		tname := "nn_task_" + key
		g.line("typedef struct { nn_thread_t thread; bool has_err; nn_error err; %s } %s;", func() string {
			if elem.Kind == TypeVoid {
				return ""
			}
			return g.cType(elem) + " result;"
		}(), tname)
		retC := g.cType(elem)
		g.line("static inline %s nn_await_%s(%s* t) {", retC, key, tname)
		g.indent++
		g.line("#ifdef _WIN32")
		g.line("WaitForSingleObject(t->thread, 0xFFFFFFFFUL);")
		g.line("CloseHandle(t->thread);")
		g.line("#else")
		g.line("pthread_join(t->thread, NULL);")
		g.line("#endif")
		g.line("bool has_err = t->has_err;")
		g.line("nn_error err = t->err;")
		if elem.Kind != TypeVoid {
			g.line("%s res = t->result;", retC)
		}
		g.line("free(t);")
		g.line("if (has_err) { nn_throw_err(err); }")
		if elem.Kind != TypeVoid {
			g.line("return res;")
		}
		g.indent--
		g.line("}")
	}
	if len(g.tasks) > 0 {
		g.line("")
	}

	// Struct definitions
	for _, st := range g.prog.Structs {
		g.line("struct %s {", st.Name)
		g.indent++
		for _, f := range st.Fields {
			g.line("%s;", g.cDecl(f.Type, f.Name))
		}
		g.indent--
		g.line("};")
		g.line("")
	}

	// Extern declarations
	for _, ext := range g.prog.Externs {
		if ext.LinkName != "" {
			g.line("#define NN_MODULE_STRINGIFY_IMPL(x) #x")
			g.line("#define NN_MODULE_STRINGIFY(x) NN_MODULE_STRINGIFY_IMPL(x)")
			break
		}
	}
	for _, ext := range g.prog.Externs {
		var ps []string
		for i, p := range ext.Params {
			pname := p.Name
			if pname == "" {
				pname = fmt.Sprintf("_p%d", i)
			}
			ps = append(ps, g.cDecl(p.Type, pname))
		}
		if ext.IsVariadic {
			ps = append(ps, "...")
		}
		if len(ps) == 0 {
			ps = append(ps, "void")
		}
		label := ""
		if ext.LinkName != "" {
			label = fmt.Sprintf(` __asm__(NN_MODULE_STRINGIFY(__USER_LABEL_PREFIX__) "%s")`, ext.LinkName)
		}
		g.line("extern %s %s(%s)%s;", g.cType(ext.RetType), ext.Name, strings.Join(ps, ", "), label)
	}
	if len(g.prog.Externs) > 0 {
		g.line("")
	}

	// Function prototypes
	for _, st := range g.prog.Structs {
		for _, m := range st.Methods {
			g.line("%s;", g.funcSignature(m))
		}
	}
	for _, fn := range g.prog.Funcs {
		if fn.Name != "Main" {
			g.line("%s;", g.funcSignature(fn))
		}
	}
	g.line("")

	// Global constants can refer to named functions.
	for _, c := range g.prog.Consts {
		g.line("static const %s = %s;", g.cDecl(c.Type, c.Name), g.emitExpr(c.Value, c.Type))
	}
	if len(g.prog.Consts) > 0 {
		g.line("")
	}

	// Implementations
	for _, st := range g.prog.Structs {
		for _, m := range st.Methods {
			g.emitFunc(m)
		}
	}
	for _, fn := range g.prog.Funcs {
		g.emitFunc(fn)
	}

	return g.sb.String()
}

func (g *Codegen) funcSignature(fn *FuncDecl) string {
	name := fn.Name
	if fn.Owner != "" {
		name = fn.Owner + "_" + fn.Name
	} else if fn.Name == "Main" {
		name = "main"
	}

	var ps []string
	if fn.Owner != "" && !fn.IsStatic {
		ps = append(ps, fmt.Sprintf("%s* _nn_this", fn.Owner))
	}
	for _, p := range fn.Params {
		ps = append(ps, g.cDecl(p.Type, p.Name))
	}
	if len(ps) == 0 {
		ps = append(ps, "void")
	}
	ret := g.cType(fn.RetType)
	if fn.Name == "Main" && fn.Owner == "" {
		ret = "int"
	}
	return fmt.Sprintf("%s %s(%s)", ret, name, strings.Join(ps, ", "))
}

func (g *Codegen) emitFunc(fn *FuncDecl) {
	if fn.IsAsync {
		g.emitAsyncFunc(fn)
		return
	}
	g.curFunc = fn
	g.frames = nil
	g.line("%s {", g.funcSignature(fn))
	g.indent++
	g.emitBlockStmts(fn.Body, true)
	g.indent--
	g.line("}")
	g.line("")
}

func (g *Codegen) emitAsyncFunc(fn *FuncDecl) {
	elemTy := fn.RetType.Elem
	key := g.mangleType(elemTy)
	tname := "nn_task_" + key
	ctxName := "_nn_ctx_" + fn.Name
	bodyName := "_nn_async_body_" + fn.Name
	workerName := "_nn_worker_" + fn.Name

	// 1. Body function
	var ps []string
	for _, p := range fn.Params {
		ps = append(ps, g.cDecl(p.Type, p.Name))
	}
	if len(ps) == 0 {
		ps = append(ps, "void")
	}
	g.curFunc = fn
	g.frames = nil
	g.line("static %s %s(%s) {", g.cType(elemTy), bodyName, strings.Join(ps, ", "))
	g.indent++
	g.emitBlockStmts(fn.Body, true)
	g.indent--
	g.line("}")
	g.line("")

	// 2. Context struct (task must be first field!)
	g.line("typedef struct {")
	g.indent++
	g.line("%s task;", tname)
	for _, p := range fn.Params {
		g.line("%s;", g.cDecl(p.Type, p.Name))
	}
	g.indent--
	g.line("} %s;", ctxName)
	g.line("")

	// 3. Thread worker
	g.line("#ifdef _WIN32")
	g.line("static unsigned long __stdcall %s(void* _arg) {", workerName)
	g.line("#else")
	g.line("static void* %s(void* _arg) {", workerName)
	g.line("#endif")
	g.indent++
	g.line("%s* _ctx = (%s*)_arg;", ctxName, ctxName)
	g.line("nn_try_frame _frame; _frame.prev = _nn_try_top; _nn_try_top = &_frame;")
	g.line("if (setjmp(_frame.env) == 0) {")
	g.indent++
	var callArgs []string
	for _, p := range fn.Params {
		callArgs = append(callArgs, "_ctx->"+p.Name)
	}
	if elemTy.Kind == TypeVoid {
		g.line("%s(%s);", bodyName, strings.Join(callArgs, ", "))
	} else {
		g.line("_ctx->task.result = %s(%s);", bodyName, strings.Join(callArgs, ", "))
	}
	g.line("_nn_try_top = _frame.prev;")
	g.indent--
	g.line("} else {")
	g.indent++
	g.line("_nn_try_top = _frame.prev;")
	g.line("_ctx->task.has_err = true;")
	g.line("_ctx->task.err = _nn_cur_err;")
	g.indent--
	g.line("}")
	g.line("return 0;")
	g.indent--
	g.line("}")
	g.line("")

	// 4. Public launcher function
	g.line("%s {", g.funcSignature(fn))
	g.indent++
	g.line("%s* _ctx = (%s*)calloc(1, sizeof(%s));", ctxName, ctxName, ctxName)
	for _, p := range fn.Params {
		g.line("_ctx->%s = %s;", p.Name, p.Name)
	}
	g.line("#ifdef _WIN32")
	g.line("_ctx->task.thread = CreateThread(NULL, 0, %s, _ctx, 0, NULL);", workerName)
	g.line("#else")
	g.line("pthread_create(&_ctx->task.thread, NULL, %s, _ctx);", workerName)
	g.line("#endif")
	g.line("return &_ctx->task;")
	g.indent--
	g.line("}")
	g.line("")
}

func (g *Codegen) emitBlockStmts(blk *BlockStmt, pushScope bool) {
	if pushScope {
		g.frames = append(g.frames, cleanupFrame{})
	}
	for _, st := range blk.Stmts {
		g.emitStmt(st)
	}
	if pushScope {
		top := g.frames[len(g.frames)-1]
		for i := len(top.defers) - 1; i >= 0; i-- {
			g.emitStmt(top.defers[i])
		}
		g.frames = g.frames[:len(g.frames)-1]
	}
}

func (g *Codegen) hasAnyCleanup(stopAtLoop bool) bool {
	for i := len(g.frames) - 1; i >= 0; i-- {
		f := g.frames[i]
		if stopAtLoop && f.isLoop {
			break
		}
		if len(f.defers) > 0 || f.tryFrameVar != "" || f.finallyBlock != nil {
			return true
		}
	}
	return false
}

func (g *Codegen) emitCleanup(stopAtLoop bool) {
	saved := g.frames
	for i := len(saved) - 1; i >= 0; i-- {
		f := saved[i]
		if stopAtLoop && f.isLoop {
			break
		}
		for j := len(f.defers) - 1; j >= 0; j-- {
			g.frames = saved[:i]
			g.emitStmt(f.defers[j])
		}
		if f.tryFrameVar != "" {
			g.line("_nn_try_top = %s.prev;", f.tryFrameVar)
		}
		if f.finallyBlock != nil {
			g.frames = saved[:i]
			g.line("{")
			g.indent++
			g.emitBlockStmts(f.finallyBlock, true)
			g.indent--
			g.line("}")
		}
	}
	g.frames = saved
}

func (g *Codegen) emitStmt(st Stmt) {
	switch s := st.(type) {
	case *BlockStmt:
		g.line("{")
		g.indent++
		g.emitBlockStmts(s, true)
		g.indent--
		g.line("}")

	case *VarStmt:
		if s.Init != nil {
			init := g.emitExpr(s.Init, s.Type)
			if s.Type.Kind == TypeFunc && strings.Contains(init, s.Name) {
				// In C the declared name is already in scope in its initializer.
				// Stage expressions that might refer to an outer name first.
				tmp := g.nextCallbackInitTmp()
				g.line("%s = %s;", g.cDecl(s.Type, tmp), init)
				init = tmp
			}
			g.line("%s = %s;", g.cDecl(s.Type, s.Name), init)
		} else {
			g.line("%s = {0};", g.cDecl(s.Type, s.Name))
		}

	case *IfStmt:
		g.line("if (%s) {", g.emitExpr(s.Cond, nil))
		g.indent++
		g.emitBlockStmts(s.Then, true)
		g.indent--
		if s.Else != nil {
			if elseBlk, ok := s.Else.(*BlockStmt); ok {
				g.line("} else {")
				g.indent++
				g.emitBlockStmts(elseBlk, true)
				g.indent--
				g.line("}")
			} else {
				g.line("} else")
				g.emitStmt(s.Else)
			}
		} else {
			g.line("}")
		}

	case *WhileStmt:
		g.line("while (%s) {", g.emitExpr(s.Cond, nil))
		g.indent++
		g.frames = append(g.frames, cleanupFrame{isLoop: true})
		g.emitBlockStmts(s.Body, true)
		g.frames = g.frames[:len(g.frames)-1]
		g.indent--
		g.line("}")

	case *ForStmt:
		g.line("{")
		g.indent++
		if s.Init != nil {
			g.emitStmt(s.Init)
		}
		condStr := "1"
		if s.Cond != nil {
			condStr = g.emitExpr(s.Cond, nil)
		}
		postStr := ""
		if s.Post != nil {
			postStr = g.emitExpr(s.Post, nil)
		}
		g.line("for (; %s; %s) {", condStr, postStr)
		g.indent++
		g.frames = append(g.frames, cleanupFrame{isLoop: true})
		g.emitBlockStmts(s.Body, true)
		g.frames = g.frames[:len(g.frames)-1]
		g.indent--
		g.line("}")
		g.indent--
		g.line("}")

	case *ForeachStmt:
		iterTmp := g.nextTmp()
		idxTmp := g.nextTmp()
		it := s.Iter.GetType()
		g.line("{")
		g.indent++
		if it.Kind == TypeArray {
			g.line("%s* %s = %s;", g.cType(it.Elem), iterTmp, g.emitExpr(s.Iter, nil))
			g.line("for (size_t %s = 0; %s < %d; %s++) {", idxTmp, idxTmp, it.ArrayLen, idxTmp)
			g.indent++
			g.line("%s = %s[%s];", g.cDecl(s.VarType, s.VarName), iterTmp, idxTmp)
		} else {
			// Slice or str
			g.line("%s %s = %s;", g.cType(it), iterTmp, g.emitExpr(s.Iter, nil))
			g.line("for (size_t %s = 0; %s < %s.len; %s++) {", idxTmp, idxTmp, iterTmp, idxTmp)
			g.indent++
			g.line("%s = %s.ptr[%s];", g.cDecl(s.VarType, s.VarName), iterTmp, idxTmp)
		}
		g.frames = append(g.frames, cleanupFrame{isLoop: true})
		g.emitBlockStmts(s.Body, true)
		g.frames = g.frames[:len(g.frames)-1]
		g.indent--
		g.line("}")
		g.indent--
		g.line("}")

	case *ReturnStmt:
		if s.Value != nil {
			retTy := g.curFunc.RetType
			if g.curFunc.IsAsync && retTy.Kind == TypeTask {
				retTy = retTy.Elem
			}
			if g.hasAnyCleanup(false) {
				tmp := g.nextTmp()
				g.line("%s = %s;", g.cDecl(retTy, tmp), g.emitExpr(s.Value, retTy))
				g.emitCleanup(false)
				g.line("return %s;", tmp)
			} else {
				g.line("return %s;", g.emitExpr(s.Value, retTy))
			}
		} else {
			g.emitCleanup(false)
			g.line("return;")
		}

	case *TryStmt:
		frameVar := g.nextTmp()
		rethrowVar := g.nextTmp()
		g.line("{")
		g.indent++
		g.line("bool %s = false;", rethrowVar)
		g.line("nn_try_frame %s; %s.prev = _nn_try_top; _nn_try_top = &%s;", frameVar, frameVar, frameVar)
		g.line("if (setjmp(%s.env) == 0) {", frameVar)
		g.indent++
		g.frames = append(g.frames, cleanupFrame{tryFrameVar: frameVar, finallyBlock: s.FinallyBlock})
		g.emitBlockStmts(s.TryBlock, true)
		g.frames = g.frames[:len(g.frames)-1]
		g.line("_nn_try_top = %s.prev;", frameVar)
		g.indent--
		g.line("} else {")
		g.indent++
		g.line("_nn_try_top = %s.prev;", frameVar)
		if s.CatchBlock != nil {
			g.line("{")
			g.indent++
			if s.CatchVar != "" {
				g.line("nn_error %s = _nn_cur_err;", s.CatchVar)
			}
			g.frames = append(g.frames, cleanupFrame{finallyBlock: s.FinallyBlock})
			g.emitBlockStmts(s.CatchBlock, true)
			g.frames = g.frames[:len(g.frames)-1]
			g.indent--
			g.line("}")
		} else {
			g.line("%s = true;", rethrowVar)
		}
		g.indent--
		g.line("}")
		if s.FinallyBlock != nil {
			g.line("{")
			g.indent++
			g.emitBlockStmts(s.FinallyBlock, true)
			g.indent--
			g.line("}")
		}
		g.line("if (%s) { nn_throw_err(_nn_cur_err); }", rethrowVar)
		g.indent--
		g.line("}")

	case *ThrowStmt:
		vt := s.Value.GetType()
		if vt.Kind == TypeError {
			g.line("nn_throw_err(%s);", g.emitExpr(s.Value, vt))
		} else if vt.Kind == TypeStr {
			g.line("nn_throw_err((nn_error){ .message = %s, .code = 1 });", g.emitExpr(s.Value, vt))
		} else {
			g.line("nn_throw_err((nn_error){ .message = (nn_str){ .ptr = (const uint8_t*)\"\", .len = 0 }, .code = (int32_t)(%s) });", g.emitExpr(s.Value, nil))
		}

	case *DeferStmt:
		top := len(g.frames) - 1
		g.frames[top].defers = append(g.frames[top].defers, s.Body)

	case *BreakStmt:
		g.emitCleanup(true)
		g.line("break;")

	case *ContinueStmt:
		g.emitCleanup(true)
		g.line("continue;")

	case *ExprStmt:
		g.line("%s;", g.emitExpr(s.Expr, nil))
	}
}

func (g *Codegen) emitExpr(expr Expr, expected *TypeRef) string {
	if expr == nil {
		return ""
	}
	// Implicit array -> slice conversion
	if expected != nil && expected.Kind == TypeSlice && expr.GetType() != nil && expr.GetType().Kind == TypeArray {
		at := expr.GetType()
		return fmt.Sprintf("(%s){ .ptr = (%s), .len = %d }", g.cType(expected), g.emitExpr(expr, nil), at.ArrayLen)
	}

	switch e := expr.(type) {
	case *LiteralExpr:
		switch e.Kind {
		case TokString:
			if expected != nil && expected.Kind == TypePtr {
				return fmt.Sprintf("((%s)%s)", g.cType(expected), e.Value)
			}
			raw := e.Value[1 : len(e.Value)-1]
			byteLen := cStringByteLen(raw)
			return fmt.Sprintf("(nn_str){ .ptr = (const uint8_t*)%s, .len = %d }", e.Value, byteLen)
		case TokNull:
			return "NULL"
		default:
			return e.Value
		}

	case *IdentExpr:
		if e.Name == "this" {
			return "_nn_this"
		}
		return e.Name

	case *ArrayLitExpr:
		var elems []string
		for _, el := range e.Elems {
			elems = append(elems, g.emitExpr(el, e.GetType().Elem))
		}
		if e.GetType().Kind == TypeSlice {
			return fmt.Sprintf("(%s){ .ptr = (%s[]){ %s }, .len = %d }",
				g.cType(e.GetType()), g.cType(e.GetType().Elem), strings.Join(elems, ", "), len(elems))
		}
		return fmt.Sprintf("{ %s }", strings.Join(elems, ", "))

	case *StructLitExpr:
		tname := e.StructName
		if tname == "Error" {
			tname = "nn_error"
		}
		var inits []string
		for _, f := range e.Fields {
			inits = append(inits, fmt.Sprintf(".%s = %s", f.Name, g.emitExpr(f.Value, nil)))
		}
		if len(inits) == 0 {
			return fmt.Sprintf("(%s){0}", tname)
		}
		return fmt.Sprintf("(%s){ %s }", tname, strings.Join(inits, ", "))

	case *AwaitExpr:
		key := g.mangleType(e.GetType())
		return fmt.Sprintf("nn_await_%s(%s)", key, g.emitExpr(e.Operand, nil))

	case *CastExpr:
		if e.TargetType.Kind == TypeStr && e.Value.GetType() != nil && e.Value.GetType().Kind == TypeSlice {
			tmp := g.emitExpr(e.Value, nil)
			return fmt.Sprintf("({ %s _s = %s; (nn_str){ .ptr = (const uint8_t*)_s.ptr, .len = _s.len }; })", g.cType(e.Value.GetType()), tmp)
		}
		return fmt.Sprintf("((%s)(%s))", g.cType(e.TargetType), g.emitExpr(e.Value, nil))

	case *SizeofExpr:
		return fmt.Sprintf("sizeof(%s)", g.cType(e.TargetType))

	case *UnaryExpr:
		op := tokenOp(e.Op)
		inner := g.emitExpr(e.Operand, nil)
		if e.IsPost {
			return fmt.Sprintf("(%s%s)", inner, op)
		}
		return fmt.Sprintf("(%s%s)", op, inner)

	case *BinaryExpr:
		if e.Left.GetType() != nil && e.Left.GetType().Kind == TypeStr {
			if e.Op == TokEq {
				return fmt.Sprintf("nn_str_eq(%s, %s)", g.emitExpr(e.Left, nil), g.emitExpr(e.Right, nil))
			}
			if e.Op == TokNeq {
				return fmt.Sprintf("(!nn_str_eq(%s, %s))", g.emitExpr(e.Left, nil), g.emitExpr(e.Right, nil))
			}
		}
		return fmt.Sprintf("(%s %s %s)", g.emitExpr(e.Left, nil), tokenOp(e.Op), g.emitExpr(e.Right, nil))

	case *AssignExpr:
		return fmt.Sprintf("(%s %s %s)", g.emitExpr(e.Left, nil), tokenOp(e.Op), g.emitExpr(e.Right, e.Left.GetType()))

	case *TernaryExpr:
		return fmt.Sprintf("(%s ? %s : %s)", g.emitExpr(e.Cond, nil), g.emitExpr(e.Then, expected), g.emitExpr(e.Else, expected))

	case *MemberExpr:
		tt := e.Target.GetType()
		if tt != nil && tt.Kind == TypeStr && e.Member == "ptr" {
			return fmt.Sprintf("((uint8_t*)((%s).ptr))", g.emitExpr(e.Target, nil))
		}
		sep := "."
		if tt != nil && tt.Kind == TypePtr {
			sep = "->"
		}
		return fmt.Sprintf("(%s%s%s)", g.emitExpr(e.Target, nil), sep, e.Member)

	case *IndexExpr:
		tt := e.Target.GetType()
		idxStr := g.emitExpr(e.Index, nil)
		if tt.Kind == TypeSlice || tt.Kind == TypeStr {
			return fmt.Sprintf("(%s.ptr[%s])", g.emitExpr(e.Target, nil), idxStr)
		}
		return fmt.Sprintf("(%s[%s])", g.emitExpr(e.Target, nil), idxStr)

	case *SliceExpr:
		tt := e.Target.GetType()
		targetStr := g.emitExpr(e.Target, nil)
		startStr := "0"
		if e.Start != nil {
			startStr = g.emitExpr(e.Start, nil)
		}
		endStr := "SIZE_MAX"
		if e.End != nil {
			endStr = g.emitExpr(e.End, nil)
		}
		if tt.Kind == TypeStr {
			return fmt.Sprintf("nn_str_slice(%s, %s, %s)", targetStr, startStr, endStr)
		}
		key := g.mangleType(tt.Elem)
		if tt.Kind == TypeArray {
			baseSlice := fmt.Sprintf("((nn_slice_%s){ .ptr = (%s), .len = %d })", key, targetStr, tt.ArrayLen)
			return fmt.Sprintf("nn_slice_%s_sub(%s, %s, %s)", key, baseSlice, startStr, endStr)
		}
		if tt.Kind == TypePtr {
			return fmt.Sprintf("((nn_slice_%s){ .ptr = (%s) + (%s), .len = (%s) - (%s) })", key, targetStr, startStr, endStr, startStr)
		}
		return fmt.Sprintf("nn_slice_%s_sub(%s, %s, %s)", key, targetStr, startStr, endStr)

	case *CallExpr:
		if ty := e.Callee.GetType(); ty != nil && ty.Kind == TypeFunc {
			args := make([]string, len(e.Args))
			for i, arg := range e.Args {
				args[i] = g.emitExpr(arg, ty.FnParams[i])
			}
			return fmt.Sprintf("(%s)(%s)", g.emitExpr(e.Callee, nil), strings.Join(args, ", "))
		}
		if mem, ok := e.Callee.(*MemberExpr); ok {
			tt := mem.Target.GetType()
			baseTy := tt
			recv := g.emitExpr(mem.Target, nil)
			if baseTy.Kind == TypePtr {
				baseTy = baseTy.Elem
			} else {
				recv = "&(" + recv + ")"
			}
			args := []string{recv}
			for _, a := range e.Args {
				args = append(args, g.emitExpr(a, nil))
			}
			return fmt.Sprintf("%s_%s(%s)", baseTy.Name, mem.Member, strings.Join(args, ", "))
		}
		if id, ok := e.Callee.(*IdentExpr); ok {
			var args []string
			var paramTypes []*TypeRef
			if fn, ok := g.checker.funcs[id.Name]; ok {
				for _, p := range fn.Params {
					paramTypes = append(paramTypes, p.Type)
				}
			} else if ext, ok := g.checker.externs[id.Name]; ok {
				for _, p := range ext.Params {
					paramTypes = append(paramTypes, p.Type)
				}
			}
			for i, a := range e.Args {
				var exp *TypeRef
				if i < len(paramTypes) {
					exp = paramTypes[i]
				}
				args = append(args, g.emitExpr(a, exp))
			}
			return fmt.Sprintf("%s(%s)", id.Name, strings.Join(args, ", "))
		}
	}
	return ""
}

func tokenOp(k TokenKind) string {
	switch k {
	case TokPlus:
		return "+"
	case TokMinus:
		return "-"
	case TokStar:
		return "*"
	case TokSlash:
		return "/"
	case TokPercent:
		return "%"
	case TokAmp:
		return "&"
	case TokPipe:
		return "|"
	case TokCaret:
		return "^"
	case TokTilde:
		return "~"
	case TokBang:
		return "!"
	case TokAssign:
		return "="
	case TokEq:
		return "=="
	case TokNeq:
		return "!="
	case TokLt:
		return "<"
	case TokLte:
		return "<="
	case TokGt:
		return ">"
	case TokGte:
		return ">="
	case TokAnd:
		return "&&"
	case TokOr:
		return "||"
	case TokShl:
		return "<<"
	case TokShr:
		return ">>"
	case TokPlusEq:
		return "+="
	case TokMinusEq:
		return "-="
	case TokStarEq:
		return "*="
	case TokSlashEq:
		return "/="
	case TokPercentEq:
		return "%="
	case TokAmpEq:
		return "&="
	case TokPipeEq:
		return "|="
	case TokCaretEq:
		return "^="
	case TokPlusPlus:
		return "++"
	case TokMinusMinus:
		return "--"
	}
	return ""
}

func cStringByteLen(raw string) int {
	n := 0
	for i := 0; i < len(raw); i++ {
		if raw[i] == '\\' && i+1 < len(raw) {
			i++
			n++
		} else {
			n++
		}
	}
	return n
}
