package compiler

import (
	"fmt"
	"strings"
)

type Scope struct {
	parent *Scope
	vars   map[string]*TypeRef
}

func newScope(parent *Scope) *Scope {
	return &Scope{parent: parent, vars: make(map[string]*TypeRef)}
}

func (s *Scope) define(name string, ty *TypeRef) {
	s.vars[name] = ty
}

func (s *Scope) lookup(name string) *TypeRef {
	for cur := s; cur != nil; cur = cur.parent {
		if t, ok := cur.vars[name]; ok {
			return t
		}
	}
	return nil
}

type Checker struct {
	prog         *Program
	structs      map[string]*StructDecl
	funcs        map[string]*FuncDecl
	externs      map[string]*ExternDecl
	consts       map[string]*TypeRef
	curFunc      *FuncDecl
	loopDepth    int
	genericFuncs map[string]*FuncDecl
}

func NewChecker(prog *Program) *Checker {
	return &Checker{
		prog:    prog,
		structs: make(map[string]*StructDecl),
		funcs:   make(map[string]*FuncDecl),
		externs: make(map[string]*ExternDecl),
		consts:  make(map[string]*TypeRef),
	}
}

func (c *Checker) Check() error {
	templates, err := specializeGenericFunctions(c.prog)
	if err != nil {
		return err
	}
	c.genericFuncs = templates
	for _, st := range c.prog.Structs {
		if _, exists := c.structs[st.Name]; exists {
			return fmt.Errorf("%s:%d:%d: duplicate struct %q", st.Tok.File, st.Tok.Line, st.Tok.Col, st.Name)
		}
		c.structs[st.Name] = st
	}
	for _, ext := range c.prog.Externs {
		c.externs[ext.Name] = ext
		for _, param := range ext.Params {
			if err := c.validateCallbackTypes(param.Type, param.Tok); err != nil {
				return err
			}
		}
		if err := c.validateCallbackTypes(ext.RetType, ext.Tok); err != nil {
			return err
		}
	}
	for _, fn := range c.prog.Funcs {
		if _, exists := c.funcs[fn.Name]; exists {
			return fmt.Errorf("%s:%d:%d: duplicate function %q", fn.Tok.File, fn.Tok.Line, fn.Tok.Col, fn.Name)
		}
		c.funcs[fn.Name] = fn
	}

	for _, st := range c.prog.Structs {
		for _, f := range st.Fields {
			if err := c.validateType(f.Type, f.Tok); err != nil {
				return err
			}
		}
	}

	global := newScope(nil)
	for _, co := range c.prog.Consts {
		if err := c.validateCallbackTypes(co.Type, co.Tok); err != nil {
			return err
		}
		if err := c.checkExpr(co.Value, global, co.Type); err != nil {
			return err
		}
		if co.Type.Kind == TypeVar {
			co.Type = co.Value.GetType()
		} else if (co.Type.Kind == TypeFunc || co.Value.GetType().Kind == TypeFunc) && !isAssignable(co.Type, co.Value.GetType(), co.Value) {
			return fmt.Errorf("%s:%d:%d: cannot initialize constant %s with %s", co.Tok.File, co.Tok.Line, co.Tok.Col, co.Type, co.Value.GetType())
		}
		c.consts[co.Name] = co.Type
		global.define(co.Name, co.Type)
	}

	for _, st := range c.prog.Structs {
		for _, m := range st.Methods {
			if err := c.checkFunc(m, global); err != nil {
				return err
			}
		}
	}

	for _, fn := range c.prog.Funcs {
		if err := c.checkFunc(fn, global); err != nil {
			return err
		}
	}
	return nil
}

func (c *Checker) checkFunc(fn *FuncDecl, global *Scope) error {
	if err := c.validateType(fn.RetType, fn.Tok); err != nil {
		return err
	}
	c.curFunc = fn
	c.loopDepth = 0
	sc := newScope(global)
	if fn.Owner != "" && !fn.IsStatic {
		sc.define("this", &TypeRef{Kind: TypePtr, Elem: &TypeRef{Kind: TypeStruct, Name: fn.Owner}})
	}
	for _, p := range fn.Params {
		if err := c.validateType(p.Type, p.Tok); err != nil {
			return err
		}
		sc.define(p.Name, p.Type)
	}
	return c.checkBlock(fn.Body, sc)
}

func (c *Checker) checkBlock(blk *BlockStmt, parent *Scope) error {
	sc := newScope(parent)
	for _, st := range blk.Stmts {
		if err := c.checkStmt(st, sc); err != nil {
			return err
		}
	}
	return nil
}

func (c *Checker) checkStmt(st Stmt, sc *Scope) error {
	switch s := st.(type) {
	case *BlockStmt:
		return c.checkBlock(s, sc)
	case *VarStmt:
		if _, dup := sc.vars[s.Name]; dup {
			return fmt.Errorf("%s:%d:%d: duplicate variable %q in same scope", s.Tok.File, s.Tok.Line, s.Tok.Col, s.Name)
		}
		if s.Type.Kind != TypeVar {
			if err := c.validateType(s.Type, s.Tok); err != nil {
				return err
			}
		}
		if s.Init != nil {
			var expected *TypeRef
			if s.Type.Kind != TypeVar {
				expected = s.Type
			}
			if err := c.checkExpr(s.Init, sc, expected); err != nil {
				return err
			}
			if s.Type.Kind == TypeVar {
				inferred := s.Init.GetType()
				if inferred == nil || inferred.Kind == TypeVoid || inferred.Kind == TypeUnknown {
					return fmt.Errorf("%s:%d:%d: cannot infer type for %q", s.Tok.File, s.Tok.Line, s.Tok.Col, s.Name)
				}
				s.Type = inferred
			} else if !isAssignable(s.Type, s.Init.GetType(), s.Init) {
				return fmt.Errorf("%s:%d:%d: cannot initialize %s (%s) with %s", s.Tok.File, s.Tok.Line, s.Tok.Col, s.Name, s.Type.String(), s.Init.GetType().String())
			}
		} else if s.Type.Kind == TypeVar {
			return fmt.Errorf("%s:%d:%d: 'var' requires an initializer", s.Tok.File, s.Tok.Line, s.Tok.Col)
		}
		sc.define(s.Name, s.Type)
		return nil
	case *IfStmt:
		if err := c.checkExpr(s.Cond, sc, &TypeRef{Kind: TypeBool}); err != nil {
			return err
		}
		if !isConditionType(s.Cond.GetType()) {
			return fmt.Errorf("%s:%d:%d: if condition must be bool, numeric, or pointer, got %s", s.Tok.File, s.Tok.Line, s.Tok.Col, s.Cond.GetType().String())
		}
		if err := c.checkBlock(s.Then, sc); err != nil {
			return err
		}
		if s.Else != nil {
			return c.checkStmt(s.Else, sc)
		}
		return nil
	case *WhileStmt:
		if err := c.checkExpr(s.Cond, sc, &TypeRef{Kind: TypeBool}); err != nil {
			return err
		}
		if !isConditionType(s.Cond.GetType()) {
			return fmt.Errorf("%s:%d:%d: while condition must be bool, numeric, or pointer, got %s", s.Tok.File, s.Tok.Line, s.Tok.Col, s.Cond.GetType().String())
		}
		c.loopDepth++
		err := c.checkBlock(s.Body, sc)
		c.loopDepth--
		return err
	case *ForStmt:
		loopScope := newScope(sc)
		if s.Init != nil {
			if err := c.checkStmt(s.Init, loopScope); err != nil {
				return err
			}
		}
		if s.Cond != nil {
			if err := c.checkExpr(s.Cond, loopScope, &TypeRef{Kind: TypeBool}); err != nil {
				return err
			}
			if !isConditionType(s.Cond.GetType()) {
				return fmt.Errorf("%s:%d:%d: for condition must be bool, numeric, or pointer, got %s", s.Tok.File, s.Tok.Line, s.Tok.Col, s.Cond.GetType().String())
			}
		}
		if s.Post != nil {
			if err := c.checkExpr(s.Post, loopScope, nil); err != nil {
				return err
			}
		}
		c.loopDepth++
		err := c.checkBlock(s.Body, loopScope)
		c.loopDepth--
		return err
	case *ForeachStmt:
		if err := c.checkExpr(s.Iter, sc, nil); err != nil {
			return err
		}
		it := s.Iter.GetType()
		var elemTy *TypeRef
		if it.Kind == TypeSlice || it.Kind == TypeArray {
			elemTy = it.Elem
		} else if it.Kind == TypeStr {
			elemTy = &TypeRef{Kind: TypeU8, Name: "u8"}
		} else {
			return fmt.Errorf("%s:%d:%d: foreach requires slice, array, or str, got %s", s.Tok.File, s.Tok.Line, s.Tok.Col, it.String())
		}
		if s.VarType.Kind == TypeVar {
			s.VarType = elemTy
		} else if !isAssignable(s.VarType, elemTy, nil) {
			return fmt.Errorf("%s:%d:%d: foreach variable type %s incompatible with element type %s", s.Tok.File, s.Tok.Line, s.Tok.Col, s.VarType.String(), elemTy.String())
		}
		loopScope := newScope(sc)
		loopScope.define(s.VarName, s.VarType)
		c.loopDepth++
		err := c.checkBlock(s.Body, loopScope)
		c.loopDepth--
		return err
	case *ReturnStmt:
		exp := c.curFunc.RetType
		if c.curFunc.IsAsync && exp.Kind == TypeTask {
			exp = exp.Elem
		}
		if s.Value != nil {
			if exp.Kind == TypeVoid {
				return fmt.Errorf("%s:%d:%d: void function %q cannot return a value", s.Tok.File, s.Tok.Line, s.Tok.Col, c.curFunc.Name)
			}
			if err := c.checkExpr(s.Value, sc, exp); err != nil {
				return err
			}
			if !isAssignable(exp, s.Value.GetType(), s.Value) {
				return fmt.Errorf("%s:%d:%d: cannot return %s from function returning %s", s.Tok.File, s.Tok.Line, s.Tok.Col, s.Value.GetType().String(), exp.String())
			}
			return nil
		}
		if exp.Kind != TypeVoid {
			return fmt.Errorf("%s:%d:%d: non-void function %q must return a value of type %s", s.Tok.File, s.Tok.Line, s.Tok.Col, c.curFunc.Name, exp.String())
		}
		return nil
	case *TryStmt:
		if err := c.checkBlock(s.TryBlock, sc); err != nil {
			return err
		}
		if s.CatchBlock != nil {
			catchScope := newScope(sc)
			if s.CatchVar != "" {
				errTy := &TypeRef{Kind: TypeError, Name: "Error"}
				if s.CatchVarType != nil && s.CatchVarType.Kind != TypeVar && s.CatchVarType.Kind != TypeError {
					return fmt.Errorf("%s:%d:%d: catch variable type must be Error or var", s.Tok.File, s.Tok.Line, s.Tok.Col)
				}
				s.CatchVarType = errTy
				catchScope.define(s.CatchVar, errTy)
			}
			if err := c.checkBlock(s.CatchBlock, catchScope); err != nil {
				return err
			}
		}
		if s.FinallyBlock != nil {
			if err := c.checkBlock(s.FinallyBlock, sc); err != nil {
				return err
			}
		}
		return nil
	case *ThrowStmt:
		if err := c.checkExpr(s.Value, sc, nil); err != nil {
			return err
		}
		vt := s.Value.GetType()
		if vt.Kind != TypeError && vt.Kind != TypeStr && !vt.IsInteger() {
			return fmt.Errorf("%s:%d:%d: throw requires Error, str, or integer code, got %s", s.Tok.File, s.Tok.Line, s.Tok.Col, vt.String())
		}
		return nil
	case *DeferStmt:
		return c.checkStmt(s.Body, sc)
	case *BreakStmt:
		if c.loopDepth <= 0 {
			return fmt.Errorf("%s:%d:%d: 'break' outside of loop", s.Tok.File, s.Tok.Line, s.Tok.Col)
		}
		return nil
	case *ContinueStmt:
		if c.loopDepth <= 0 {
			return fmt.Errorf("%s:%d:%d: 'continue' outside of loop", s.Tok.File, s.Tok.Line, s.Tok.Col)
		}
		return nil
	case *ExprStmt:
		return c.checkExpr(s.Expr, sc, nil)
	}
	return nil
}

func (c *Checker) checkExpr(expr Expr, sc *Scope, expected *TypeRef) error {
	switch e := expr.(type) {
	case *LiteralExpr:
		switch e.Kind {
		case TokInt:
			if expected != nil && (expected.IsInteger() || expected.IsFloat()) {
				e.SetType(expected)
			} else if strings.HasSuffix(strings.ToLower(e.Value), "u") {
				e.SetType(&TypeRef{Kind: TypeU32, Name: "u32"})
			} else if strings.HasSuffix(strings.ToLower(e.Value), "l") {
				e.SetType(&TypeRef{Kind: TypeI64, Name: "i64"})
			} else {
				e.SetType(&TypeRef{Kind: TypeI32, Name: "i32"})
			}
		case TokFloat:
			if expected != nil && expected.IsFloat() {
				e.SetType(expected)
			} else if strings.HasSuffix(strings.ToLower(e.Value), "f") {
				e.SetType(&TypeRef{Kind: TypeF32, Name: "f32"})
			} else {
				e.SetType(&TypeRef{Kind: TypeF64, Name: "f64"})
			}
		case TokString:
			e.SetType(&TypeRef{Kind: TypeStr, Name: "str"})
		case TokChar:
			e.SetType(&TypeRef{Kind: TypeChar, Name: "char"})
		case TokTrue, TokFalse:
			e.SetType(&TypeRef{Kind: TypeBool, Name: "bool"})
		case TokNull:
			if expected != nil && (expected.Kind == TypePtr || expected.Kind == TypeFunc) {
				e.SetType(expected)
			} else {
				e.SetType(&TypeRef{Kind: TypePtr, Elem: &TypeRef{Kind: TypeVoid, Name: "void"}})
			}
		}
		return nil

	case *IdentExpr:
		ty := sc.lookup(e.Name)
		if ty == nil {
			if fn, ok := c.funcs[e.Name]; ok {
				if fn.IsAsync || fn.Name == "Main" {
					return fmt.Errorf("%s:%d:%d: %q cannot be used as a callback (expected a synchronous function other than Main)", e.Tok.File, e.Tok.Line, e.Tok.Col, e.Name)
				}
				ty = callbackType(fn.Params, fn.RetType)
			} else if ext, ok := c.externs[e.Name]; ok {
				if ext.IsVariadic {
					return fmt.Errorf("%s:%d:%d: variadic extern %q cannot be used as a callback", e.Tok.File, e.Tok.Line, e.Tok.Col, e.Name)
				}
				ty = callbackType(ext.Params, ext.RetType)
			} else {
				return fmt.Errorf("%s:%d:%d: undefined identifier %q", e.Tok.File, e.Tok.Line, e.Tok.Col, e.Name)
			}
			if err := c.validateType(ty, e.Tok); err != nil {
				return err
			}
		}
		e.SetType(ty)
		return nil

	case *ArrayLitExpr:
		var elemExp *TypeRef
		if expected != nil && (expected.Kind == TypeArray || expected.Kind == TypeSlice) {
			elemExp = expected.Elem
		}
		var elemTy *TypeRef
		for _, el := range e.Elems {
			if err := c.checkExpr(el, sc, elemExp); err != nil {
				return err
			}
			if elemTy == nil {
				elemTy = el.GetType()
			} else if (elemTy.Kind == TypeFunc || el.GetType().Kind == TypeFunc) && !elemTy.Equals(el.GetType()) {
				return fmt.Errorf("%s:%d:%d: array element expects %s, got %s", e.Tok.File, e.Tok.Line, e.Tok.Col, elemTy, el.GetType())
			}
		}
		if elemTy == nil {
			if elemExp != nil {
				elemTy = elemExp
			} else {
				elemTy = &TypeRef{Kind: TypeI32, Name: "i32"}
			}
		}
		if expected != nil && expected.Kind == TypeSlice {
			e.SetType(&TypeRef{Kind: TypeSlice, Elem: elemTy})
		} else {
			e.SetType(&TypeRef{Kind: TypeArray, Elem: elemTy, ArrayLen: int64(len(e.Elems))})
		}
		return nil

	case *StructLitExpr:
		if e.StructName == "Error" {
			for _, fi := range e.Fields {
				if fi.Name == "message" {
					if err := c.checkExpr(fi.Value, sc, &TypeRef{Kind: TypeStr, Name: "str"}); err != nil {
						return err
					}
				} else if fi.Name == "code" {
					if err := c.checkExpr(fi.Value, sc, &TypeRef{Kind: TypeI32, Name: "i32"}); err != nil {
						return err
					}
				} else {
					return fmt.Errorf("%s:%d:%d: Error has no field %q", e.Tok.File, e.Tok.Line, e.Tok.Col, fi.Name)
				}
			}
			e.SetType(&TypeRef{Kind: TypeError, Name: "Error"})
			return nil
		}
		st, ok := c.structs[e.StructName]
		if !ok {
			return fmt.Errorf("%s:%d:%d: unknown struct %q", e.Tok.File, e.Tok.Line, e.Tok.Col, e.StructName)
		}
		for _, fi := range e.Fields {
			var fty *TypeRef
			for _, f := range st.Fields {
				if f.Name == fi.Name {
					fty = f.Type
					break
				}
			}
			if fty == nil {
				return fmt.Errorf("%s:%d:%d: struct %s has no field %q", e.Tok.File, e.Tok.Line, e.Tok.Col, st.Name, fi.Name)
			}
			if err := c.checkExpr(fi.Value, sc, fty); err != nil {
				return err
			}
			if !isAssignable(fty, fi.Value.GetType(), fi.Value) {
				return fmt.Errorf("%s:%d:%d: field %s.%s expects %s, got %s", e.Tok.File, e.Tok.Line, e.Tok.Col, st.Name, fi.Name, fty.String(), fi.Value.GetType().String())
			}
		}
		e.SetType(&TypeRef{Kind: TypeStruct, Name: st.Name})
		return nil

	case *AwaitExpr:
		if err := c.checkExpr(e.Operand, sc, nil); err != nil {
			return err
		}
		ot := e.Operand.GetType()
		if ot.Kind != TypeTask {
			return fmt.Errorf("%s:%d:%d: await requires Task<T>, got %s", e.Tok.File, e.Tok.Line, e.Tok.Col, ot.String())
		}
		e.SetType(ot.Elem)
		return nil
	case *CastExpr:
		if err := c.validateType(e.TargetType, e.Tok); err != nil {
			return err
		}
		var exp *TypeRef
		if e.TargetType.Kind == TypeFunc {
			exp = e.TargetType
		}
		if err := c.checkExpr(e.Value, sc, exp); err != nil {
			return err
		}
		if src := e.Value.GetType(); (src.Kind == TypeFunc || e.TargetType.Kind == TypeFunc) && !e.TargetType.Equals(src) {
			return fmt.Errorf("%s:%d:%d: cannot cast %s to %s", e.Tok.File, e.Tok.Line, e.Tok.Col, src, e.TargetType)
		}
		e.SetType(e.TargetType)
		return nil

	case *SizeofExpr:
		if err := c.validateType(e.TargetType, e.Tok); err != nil {
			return err
		}
		e.SetType(&TypeRef{Kind: TypeUSize, Name: "usize"})
		return nil

	case *UnaryExpr:
		if err := c.checkExpr(e.Operand, sc, expected); err != nil {
			return err
		}
		ot := e.Operand.GetType()
		switch e.Op {
		case TokAmp:
			if !isLValue(e.Operand, sc) {
				return fmt.Errorf("%s:%d:%d: cannot take address of non-lvalue", e.Tok.File, e.Tok.Line, e.Tok.Col)
			}
			e.SetType(&TypeRef{Kind: TypePtr, Elem: ot})
		case TokStar:
			if ot.Kind != TypePtr {
				return fmt.Errorf("%s:%d:%d: cannot dereference non-pointer type %s", e.Tok.File, e.Tok.Line, e.Tok.Col, ot.String())
			}
			e.SetType(ot.Elem)
		case TokBang:
			if !isConditionType(ot) {
				return fmt.Errorf("%s:%d:%d: operator '!' cannot be applied to type %s", e.Tok.File, e.Tok.Line, e.Tok.Col, ot.String())
			}
			e.SetType(&TypeRef{Kind: TypeBool, Name: "bool"})
		case TokPlusPlus, TokMinusMinus:
			if !isLValue(e.Operand, sc) || (!ot.IsNumeric() && ot.Kind != TypePtr) {
				return fmt.Errorf("%s:%d:%d: operator %q requires numeric or pointer lvalue, got %s", e.Tok.File, e.Tok.Line, e.Tok.Col, e.Tok.Lexeme, ot.String())
			}
			e.SetType(ot)
		default:
			if !ot.IsNumeric() {
				return fmt.Errorf("%s:%d:%d: unary operator %q requires numeric operand, got %s", e.Tok.File, e.Tok.Line, e.Tok.Col, e.Tok.Lexeme, ot.String())
			}
			e.SetType(ot)
		}
		return nil

	case *BinaryExpr:
		if err := c.checkExpr(e.Left, sc, nil); err != nil {
			return err
		}
		if err := c.checkExpr(e.Right, sc, e.Left.GetType()); err != nil {
			return err
		}
		lt := e.Left.GetType()
		rt := e.Right.GetType()
		switch e.Op {
		case TokEq, TokNeq:
			if (lt.Kind == TypeFunc || rt.Kind == TypeFunc) && !isAssignable(lt, rt, e.Right) && !isAssignable(rt, lt, e.Left) {
				return fmt.Errorf("%s:%d:%d: cannot compare %s and %s", e.Tok.File, e.Tok.Line, e.Tok.Col, lt, rt)
			}
			if lt.Kind == TypeStruct || lt.Kind == TypeSlice || lt.Kind == TypeArray {
				return fmt.Errorf("%s:%d:%d: operator %q not supported on type %s", e.Tok.File, e.Tok.Line, e.Tok.Col, e.Tok.Lexeme, lt.String())
			}
			e.SetType(&TypeRef{Kind: TypeBool, Name: "bool"})
		case TokLt, TokLte, TokGt, TokGte:
			if !lt.IsNumeric() && lt.Kind != TypePtr {
				return fmt.Errorf("%s:%d:%d: operator %q not supported on type %s", e.Tok.File, e.Tok.Line, e.Tok.Col, e.Tok.Lexeme, lt.String())
			}
			e.SetType(&TypeRef{Kind: TypeBool, Name: "bool"})
		case TokAnd, TokOr:
			e.SetType(&TypeRef{Kind: TypeBool, Name: "bool"})
		case TokPlus, TokMinus:
			if lt.Kind == TypePtr && rt.IsInteger() {
				e.SetType(lt)
			} else if rt.Kind == TypePtr && lt.IsInteger() && e.Op == TokPlus {
				e.SetType(rt)
			} else if lt.IsNumeric() && rt.IsNumeric() {
				e.SetType(promoteNumeric(lt, rt))
			} else {
				return fmt.Errorf("%s:%d:%d: operator %q not supported on %s and %s", e.Tok.File, e.Tok.Line, e.Tok.Col, e.Tok.Lexeme, lt.String(), rt.String())
			}
		default:
			if !lt.IsNumeric() || !rt.IsNumeric() {
				return fmt.Errorf("%s:%d:%d: operator %q requires numeric operands, got %s and %s", e.Tok.File, e.Tok.Line, e.Tok.Col, e.Tok.Lexeme, lt.String(), rt.String())
			}
			e.SetType(promoteNumeric(lt, rt))
		}
		return nil

	case *AssignExpr:
		if err := c.checkExpr(e.Left, sc, nil); err != nil {
			return err
		}
		if !isLValue(e.Left, sc) {
			return fmt.Errorf("%s:%d:%d: left-hand side of assignment is not an lvalue", e.Tok.File, e.Tok.Line, e.Tok.Col)
		}
		if idx, ok := e.Left.(*IndexExpr); ok && idx.Target.GetType() != nil && idx.Target.GetType().Kind == TypeStr {
			return fmt.Errorf("%s:%d:%d: cannot assign to index of immutable str", e.Tok.File, e.Tok.Line, e.Tok.Col)
		}
		if err := c.checkExpr(e.Right, sc, e.Left.GetType()); err != nil {
			return err
		}
		if e.Op == TokAssign {
			if !isAssignable(e.Left.GetType(), e.Right.GetType(), e.Right) {
				return fmt.Errorf("%s:%d:%d: cannot assign %s to %s", e.Tok.File, e.Tok.Line, e.Tok.Col, e.Right.GetType().String(), e.Left.GetType().String())
			}
		} else {
			lt := e.Left.GetType()
			rt := e.Right.GetType()
			if !lt.IsNumeric() && !(lt.Kind == TypePtr && rt.IsInteger() && (e.Op == TokPlusEq || e.Op == TokMinusEq)) {
				return fmt.Errorf("%s:%d:%d: compound assignment %q not supported for %s and %s", e.Tok.File, e.Tok.Line, e.Tok.Col, e.Tok.Lexeme, lt.String(), rt.String())
			}
		}
		e.SetType(e.Left.GetType())
		return nil

	case *TernaryExpr:
		if err := c.checkExpr(e.Cond, sc, &TypeRef{Kind: TypeBool}); err != nil {
			return err
		}
		if err := c.checkExpr(e.Then, sc, expected); err != nil {
			return err
		}
		if err := c.checkExpr(e.Else, sc, e.Then.GetType()); err != nil {
			return err
		}
		if thenType, elseType := e.Then.GetType(), e.Else.GetType(); thenType.Kind == TypeFunc || elseType.Kind == TypeFunc {
			if isAssignable(thenType, elseType, e.Else) {
				e.SetType(thenType)
			} else if isAssignable(elseType, thenType, e.Then) {
				e.SetType(elseType)
			} else {
				return fmt.Errorf("%s:%d:%d: incompatible callback branches %s and %s", e.Tok.File, e.Tok.Line, e.Tok.Col, thenType, elseType)
			}
			return nil
		}
		e.SetType(e.Then.GetType())
		return nil

	case *MemberExpr:
		if err := c.checkExpr(e.Target, sc, nil); err != nil {
			return err
		}
		tt := e.Target.GetType()
		if tt.Kind == TypeError {
			if e.Member == "message" {
				e.SetType(&TypeRef{Kind: TypeStr, Name: "str"})
				return nil
			}
			if e.Member == "code" {
				e.SetType(&TypeRef{Kind: TypeI32, Name: "i32"})
				return nil
			}
		}
		if tt.Kind == TypeSlice || tt.Kind == TypeArray || tt.Kind == TypeStr {
			if e.Member == "len" {
				e.SetType(&TypeRef{Kind: TypeUSize, Name: "usize"})
				return nil
			}
			if e.Member == "ptr" {
				if tt.Kind == TypeStr {
					e.SetType(&TypeRef{Kind: TypePtr, Elem: &TypeRef{Kind: TypeU8, Name: "u8"}})
				} else {
					e.SetType(&TypeRef{Kind: TypePtr, Elem: tt.Elem})
				}
				return nil
			}
		}
		baseTy := tt
		if baseTy.Kind == TypePtr {
			baseTy = baseTy.Elem
		}
		if baseTy.Kind == TypeStruct {
			st := c.structs[baseTy.Name]
			if st != nil {
				for _, f := range st.Fields {
					if f.Name == e.Member {
						e.SetType(f.Type)
						return nil
					}
				}
				for _, m := range st.Methods {
					if m.Name == e.Member {
						e.SetType(m.RetType)
						return nil
					}
				}
			}
		}
		return fmt.Errorf("%s:%d:%d: type %s has no member %q", e.Tok.File, e.Tok.Line, e.Tok.Col, tt.String(), e.Member)

	case *IndexExpr:
		if err := c.checkExpr(e.Target, sc, nil); err != nil {
			return err
		}
		if err := c.checkExpr(e.Index, sc, &TypeRef{Kind: TypeUSize, Name: "usize"}); err != nil {
			return err
		}
		if !e.Index.GetType().IsInteger() {
			return fmt.Errorf("%s:%d:%d: array/slice index must be integer, got %s", e.Tok.File, e.Tok.Line, e.Tok.Col, e.Index.GetType().String())
		}
		tt := e.Target.GetType()
		switch tt.Kind {
		case TypePtr, TypeSlice, TypeArray:
			e.SetType(tt.Elem)
		case TypeStr:
			e.SetType(&TypeRef{Kind: TypeU8, Name: "u8"})
		default:
			return fmt.Errorf("%s:%d:%d: cannot index type %s", e.Tok.File, e.Tok.Line, e.Tok.Col, tt.String())
		}
		return nil

	case *SliceExpr:
		if err := c.checkExpr(e.Target, sc, nil); err != nil {
			return err
		}
		if e.Start != nil {
			if err := c.checkExpr(e.Start, sc, &TypeRef{Kind: TypeUSize, Name: "usize"}); err != nil {
				return err
			}
			if !e.Start.GetType().IsInteger() {
				return fmt.Errorf("%s:%d:%d: slice start must be integer, got %s", e.Tok.File, e.Tok.Line, e.Tok.Col, e.Start.GetType().String())
			}
		}
		if e.End != nil {
			if err := c.checkExpr(e.End, sc, &TypeRef{Kind: TypeUSize, Name: "usize"}); err != nil {
				return err
			}
			if !e.End.GetType().IsInteger() {
				return fmt.Errorf("%s:%d:%d: slice end must be integer, got %s", e.Tok.File, e.Tok.Line, e.Tok.Col, e.End.GetType().String())
			}
		}
		tt := e.Target.GetType()
		switch tt.Kind {
		case TypeSlice, TypeArray, TypePtr:
			e.SetType(&TypeRef{Kind: TypeSlice, Elem: tt.Elem})
		case TypeStr:
			e.SetType(&TypeRef{Kind: TypeStr, Name: "str"})
		default:
			return fmt.Errorf("%s:%d:%d: cannot slice type %s", e.Tok.File, e.Tok.Line, e.Tok.Col, tt.String())
		}
		return nil

	case *CallExpr:
		if mem, ok := e.Callee.(*MemberExpr); ok {
			if err := c.checkExpr(mem.Target, sc, nil); err != nil {
				return err
			}
			tt := mem.Target.GetType()
			baseTy := tt
			if baseTy.Kind == TypePtr {
				baseTy = baseTy.Elem
			}
			if baseTy.Kind != TypeStruct {
				return fmt.Errorf("%s:%d:%d: cannot call method %q on type %s", e.Tok.File, e.Tok.Line, e.Tok.Col, mem.Member, tt.String())
			}
			st := c.structs[baseTy.Name]
			var method *FuncDecl
			for _, m := range st.Methods {
				if m.Name == mem.Member {
					method = m
					break
				}
			}
			if method == nil {
				return fmt.Errorf("%s:%d:%d: struct %s has no method %q", e.Tok.File, e.Tok.Line, e.Tok.Col, st.Name, mem.Member)
			}
			if len(e.Args) != len(method.Params) {
				return fmt.Errorf("%s:%d:%d: method %s.%s expects %d args, got %d", e.Tok.File, e.Tok.Line, e.Tok.Col, st.Name, method.Name, len(method.Params), len(e.Args))
			}
			for i, arg := range e.Args {
				if err := c.checkExpr(arg, sc, method.Params[i].Type); err != nil {
					return err
				}
				if !isAssignable(method.Params[i].Type, arg.GetType(), arg) {
					return fmt.Errorf("%s:%d:%d: method %s.%s arg %d expects %s, got %s", e.Tok.File, e.Tok.Line, e.Tok.Col, st.Name, method.Name, i+1, method.Params[i].Type.String(), arg.GetType().String())
				}
			}
			e.SetType(method.RetType)
			return nil
		}

		if id, ok := e.Callee.(*IdentExpr); ok {
			if ty := sc.lookup(id.Name); ty != nil {
				if ty.Kind != TypeFunc {
					return fmt.Errorf("%s:%d:%d: %q is not callable (type %s)", e.Tok.File, e.Tok.Line, e.Tok.Col, id.Name, ty)
				}
				if len(e.Args) != len(ty.FnParams) {
					return fmt.Errorf("%s:%d:%d: callback %s expects %d args, got %d", e.Tok.File, e.Tok.Line, e.Tok.Col, id.Name, len(ty.FnParams), len(e.Args))
				}
				for i, arg := range e.Args {
					param := ty.FnParams[i]
					if err := c.checkExpr(arg, sc, param); err != nil {
						return err
					}
					if !isAssignable(param, arg.GetType(), arg) {
						return fmt.Errorf("%s:%d:%d: callback %s arg %d expects %s, got %s", e.Tok.File, e.Tok.Line, e.Tok.Col, id.Name, i+1, param, arg.GetType())
					}
				}
				id.SetType(ty)
				e.SetType(ty.FnReturn)
				return nil
			}
			if fn, ok := c.funcs[id.Name]; ok {
				if len(e.Args) != len(fn.Params) {
					return fmt.Errorf("%s:%d:%d: function %s expects %d args, got %d", e.Tok.File, e.Tok.Line, e.Tok.Col, fn.Name, len(fn.Params), len(e.Args))
				}
				for i, arg := range e.Args {
					if err := c.checkExpr(arg, sc, fn.Params[i].Type); err != nil {
						return err
					}
					if !isAssignable(fn.Params[i].Type, arg.GetType(), arg) {
						return fmt.Errorf("%s:%d:%d: function %s arg %d expects %s, got %s", e.Tok.File, e.Tok.Line, e.Tok.Col, fn.Name, i+1, fn.Params[i].Type.String(), arg.GetType().String())
					}
				}
				e.SetType(fn.RetType)
				return nil
			}
			if ext, ok := c.externs[id.Name]; ok {
				if !ext.IsVariadic && len(e.Args) != len(ext.Params) {
					return fmt.Errorf("%s:%d:%d: extern %s expects %d args, got %d", e.Tok.File, e.Tok.Line, e.Tok.Col, ext.Name, len(ext.Params), len(e.Args))
				}
				for i, arg := range e.Args {
					var exp *TypeRef
					if i < len(ext.Params) {
						exp = ext.Params[i].Type
					}
					if err := c.checkExpr(arg, sc, exp); err != nil {
						return err
					}
					if exp != nil && !isAssignable(exp, arg.GetType(), arg) {
						return fmt.Errorf("%s:%d:%d: extern %s arg %d expects %s, got %s", e.Tok.File, e.Tok.Line, e.Tok.Col, ext.Name, i+1, exp.String(), arg.GetType().String())
					}
				}
				e.SetType(ext.RetType)
				return nil
			}
			if generic := c.genericFuncs[id.Name]; generic != nil {
				return genericError(e.Tok, "generic function %q requires explicit type arguments (use ::<...>)", generic.Tok.Lexeme)
			}
			return fmt.Errorf("%s:%d:%d: undefined function %q", e.Tok.File, e.Tok.Line, e.Tok.Col, id.Name)
		}

		return fmt.Errorf("%s:%d:%d: invalid call target", e.Tok.File, e.Tok.Line, e.Tok.Col)
	}
	return nil
}

func promoteNumeric(a, b *TypeRef) *TypeRef {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	if a.Kind == TypeF64 || b.Kind == TypeF64 {
		return &TypeRef{Kind: TypeF64, Name: "f64"}
	}
	if a.Kind == TypeF32 || b.Kind == TypeF32 {
		return &TypeRef{Kind: TypeF32, Name: "f32"}
	}
	if a.Kind == TypeI64 || b.Kind == TypeI64 {
		return &TypeRef{Kind: TypeI64, Name: "i64"}
	}
	if a.Kind == TypeU64 || b.Kind == TypeU64 {
		return &TypeRef{Kind: TypeU64, Name: "u64"}
	}
	if a.Kind == TypeUSize || b.Kind == TypeUSize {
		return &TypeRef{Kind: TypeUSize, Name: "usize"}
	}
	if a.Kind == TypeISize || b.Kind == TypeISize {
		return &TypeRef{Kind: TypeISize, Name: "isize"}
	}
	return a
}

func (c *Checker) validateType(t *TypeRef, tok Token) error {
	if t == nil {
		return nil
	}
	switch t.Kind {
	case TypeStruct:
		if _, ok := c.structs[t.Name]; !ok {
			return fmt.Errorf("%s:%d:%d: unknown type %q", tok.File, tok.Line, tok.Col, t.Name)
		}
	case TypePtr, TypeSlice, TypeArray, TypeTask:
		return c.validateType(t.Elem, tok)
	case TypeFunc:
		for _, param := range t.FnParams {
			if param.Kind == TypeVoid {
				return fmt.Errorf("%s:%d:%d: callback parameters cannot be void; use fn() for zero parameters", tok.File, tok.Line, tok.Col)
			}
			if err := c.validateCallbackComponent(param, tok); err != nil {
				return err
			}
		}
		return c.validateCallbackComponent(t.FnReturn, tok)
	}
	return nil
}

func callbackType(params []Param, ret *TypeRef) *TypeRef {
	types := make([]*TypeRef, len(params))
	for i, param := range params {
		types[i] = param.Type
	}
	return &TypeRef{Kind: TypeFunc, FnParams: types, FnReturn: ret}
}

func (c *Checker) validateCallbackComponent(t *TypeRef, tok Token) error {
	switch t.Kind {
	case TypeVar, TypeArray, TypeSlice, TypeTask:
		return fmt.Errorf("%s:%d:%d: %s is not supported in a C callback signature", tok.File, tok.Line, tok.Col, t)
	case TypePtr:
		return c.validateCallbackComponent(t.Elem, tok)
	default:
		return c.validateType(t, tok)
	}
}

func (c *Checker) validateCallbackTypes(t *TypeRef, tok Token) error {
	switch t.Kind {
	case TypePtr, TypeArray, TypeSlice, TypeTask:
		return c.validateCallbackTypes(t.Elem, tok)
	case TypeFunc:
		return c.validateType(t, tok)
	}
	return nil
}

func isAssignable(dst, src *TypeRef, srcExpr Expr) bool {
	if dst == nil || src == nil {
		return false
	}
	if dst.Equals(src) {
		return true
	}
	if dst.Kind == TypeFunc {
		lit, ok := srcExpr.(*LiteralExpr)
		return ok && lit.Kind == TokNull
	}
	if dst.Kind == TypeSlice && src.Kind == TypeArray && dst.Elem.Equals(src.Elem) {
		return true
	}
	if dst.Kind == TypePtr && src.Kind == TypePtr {
		if dst.Elem.Kind == TypeVoid || src.Elem.Kind == TypeVoid {
			return true
		}
	}
	if dst.Kind == TypePtr && src.Kind == TypeStr {
		if lit, ok := srcExpr.(*LiteralExpr); ok && lit.Kind == TokString {
			if dst.Elem.Kind == TypeU8 || dst.Elem.Kind == TypeI8 || dst.Elem.Kind == TypeChar {
				return true
			}
		}
	}
	if dst.IsNumeric() && src.IsNumeric() {
		return true
	}
	return false
}

func isConditionType(t *TypeRef) bool {
	if t == nil {
		return false
	}
	return t.Kind == TypeBool || t.IsNumeric() || t.Kind == TypePtr || t.Kind == TypeFunc
}

func isLValue(e Expr, sc *Scope) bool {
	switch ex := e.(type) {
	case *IdentExpr:
		return sc.lookup(ex.Name) != nil
	case *MemberExpr, *IndexExpr:
		return true
	case *UnaryExpr:
		return ex.Op == TokStar
	}
	return false
}
