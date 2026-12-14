package compiler

import (
	"fmt"
	"strings"
)

type moduleSymbol struct {
	name     string
	linkName string
	public   bool
}

type moduleName struct {
	name   string
	isType bool
}

func (l *sourceLoader) resolveModules(entry *sourceFile) error {
	hasModules := false
	for _, file := range l.order {
		if file.program.Module != "" {
			hasModules = true
			break
		}
	}
	if !hasModules {
		return nil
	}

	// Files reachable from a legacy entry by plain imports retain the shared
	// legacy namespace. Imports behind module boundaries get private names.
	globalFiles := make(map[*sourceFile]bool)
	if entry.program.Module == "" {
		walkLegacy(entry, globalFiles, func(*sourceFile) {})
	}
	legacyNames := make(map[moduleName]bool)
	globalNames := make(map[moduleName]moduleSymbol)
	prefix := l.modulePrefix()
	symbolCount := 0
	for _, file := range l.order {
		file.names = make(map[moduleName]moduleSymbol)
		global := globalFiles[file] && file.program.Module == ""
		add := func(name *string, linkName *string, public, isType, isEntry bool, tok Token) error {
			original := *name
			key := moduleName{original, isType}
			if file.program.Module == "" {
				legacyNames[key] = true
			}
			if global {
				symbol := moduleSymbol{name: original}
				file.names[key] = symbol
				globalNames[key] = symbol
				return nil
			}
			if existing, exists := file.names[key]; exists {
				if file.program.Module == "" && linkName != nil && existing.linkName == original {
					// Legacy sources can repeat declarations of the same C symbol.
					*name, *linkName = existing.name, original
					return nil
				}
				return moduleError(tok, "duplicate scoped declaration %q", original)
			}
			if _, otherKind := file.names[moduleName{original, !isType}]; otherKind && file.program.Module != "" {
				return moduleError(tok, "duplicate scoped declaration %q", original)
			}
			if !isEntry {
				symbolCount++
				*name = fmt.Sprintf("%s%d_%s", prefix, symbolCount, original)
			}
			symbol := moduleSymbol{name: *name, public: public}
			if linkName != nil {
				*linkName = original
				symbol.linkName = original
			}
			if isEntry {
				// Main retains the entry spelling expected by codegen, but is
				// never visible by its bare spelling in another source file.
				legacyNames[key] = true
			}
			file.names[key] = symbol
			return nil
		}
		for _, ext := range file.program.Externs {
			if err := add(&ext.Name, &ext.LinkName, ext.Public, false, false, ext.Tok); err != nil {
				return err
			}
		}
		for _, constant := range file.program.Consts {
			if err := add(&constant.Name, nil, constant.Public, false, false, constant.Tok); err != nil {
				return err
			}
		}
		for _, st := range file.program.Structs {
			if err := add(&st.Name, nil, st.Public, true, false, st.Tok); err != nil {
				return err
			}
			for _, method := range st.Methods {
				method.Owner = st.Name
			}
		}
		for _, fn := range file.program.Funcs {
			if err := add(&fn.Name, nil, fn.Public, false, file == entry && fn.Name == "Main", fn.Tok); err != nil {
				return err
			}
		}
	}

	for _, file := range l.order {
		resolver := moduleResolver{
			file: file, legacyNames: legacyNames,
		}
		if globalFiles[file] && file.program.Module == "" {
			resolver.visibleLegacy = globalNames
		} else {
			resolver.collectLegacy()
		}
		resolver.resolve()
		if resolver.err != nil {
			return resolver.err
		}
	}
	return nil
}

func walkLegacy(file *sourceFile, seen map[*sourceFile]bool, visit func(*sourceFile)) {
	if seen[file] {
		return
	}
	seen[file] = true
	visit(file)
	for _, target := range file.legacy {
		walkLegacy(target, seen, visit)
	}
}

// Choose an internal prefix that cannot occur in user identifiers or C names
// assembled from a legacy struct and method name.
func (l *sourceLoader) modulePrefix() string {
	for i := 0; ; i++ {
		prefix := fmt.Sprintf("nnmod%d_", i)
		collision := false
		for ident := range l.identifiers {
			if strings.HasPrefix(ident, prefix) || strings.HasPrefix(prefix, ident+"_") {
				collision = true
				break
			}
		}
		if !collision {
			return prefix
		}
	}
}

type moduleResolver struct {
	file            *sourceFile
	legacyNames     map[moduleName]bool
	visibleLegacy   map[moduleName]moduleSymbol
	ambiguousLegacy map[moduleName]bool
	err             error
}

func (r *moduleResolver) fail(tok Token, format string, args ...any) {
	if r.err == nil {
		r.err = moduleError(tok, format, args...)
	}
}

func (r *moduleResolver) collectLegacy() {
	r.visibleLegacy = make(map[moduleName]moduleSymbol)
	r.ambiguousLegacy = make(map[moduleName]bool)
	walkLegacy(r.file, make(map[*sourceFile]bool), func(file *sourceFile) {
		if file == r.file {
			return
		}
		for name, symbol := range file.names {
			if first, found := r.visibleLegacy[name]; found {
				if first.name != symbol.name && (first.linkName == "" || first.linkName != symbol.linkName) {
					r.ambiguousLegacy[name] = true
				}
			} else {
				r.visibleLegacy[name] = symbol
			}
		}
	})
}

func (r *moduleResolver) qualified(alias, name string, isType bool, tok Token) moduleSymbol {
	target := r.file.aliases[alias]
	if target == nil {
		r.fail(tok, "unknown import alias %q", alias)
		return moduleSymbol{name: name}
	}
	symbol, found := target.names[moduleName{name, isType}]
	if !found {
		other, exists := target.names[moduleName{name, !isType}]
		switch {
		case !exists:
			r.fail(tok, "module %q has no declaration %q", target.program.Module, name)
		case !other.public:
			r.fail(tok, "%s.%s is private", alias, name)
		case isType:
			r.fail(tok, "%s.%s is not a type", alias, name)
		default:
			r.fail(tok, "%s.%s is a type, not a value", alias, name)
		}
	} else if !symbol.public {
		r.fail(tok, "%s.%s is private", alias, name)
	}
	return symbol
}

func (r *moduleResolver) unqualified(name string, isType bool, tok Token) moduleSymbol {
	key := moduleName{name, isType}
	if symbol, found := r.file.names[key]; found {
		return symbol
	}
	if r.ambiguousLegacy[key] {
		r.fail(tok, "%q is ambiguous across legacy imports", name)
	}
	if symbol, found := r.visibleLegacy[key]; found {
		return symbol
	}
	if r.legacyNames[key] {
		if r.file.program.Module != "" {
			r.fail(tok, "%q is not visible in module %q", name, r.file.program.Module)
		} else {
			r.fail(tok, "%q is not visible in this legacy source", name)
		}
	}
	return moduleSymbol{name: name}
}

func (r *moduleResolver) typeName(name string, tok Token) string {
	if alias, member, found := strings.Cut(name, "."); found {
		return r.qualified(alias, member, true, tok).name
	}
	return r.unqualified(name, true, tok).name
}

func (r *moduleResolver) typ(ty *TypeRef, fallback Token) {
	if ty == nil || r.err != nil {
		return
	}
	switch ty.Kind {
	case TypeStruct:
		tok := ty.nameTok
		if tok.File == "" {
			tok = fallback
		}
		ty.Name = r.typeName(ty.Name, tok)
	case TypeFunc:
		for _, param := range ty.FnParams {
			r.typ(param, fallback)
		}
		r.typ(ty.FnReturn, fallback)
	case TypePtr, TypeSlice, TypeArray, TypeTask:
		r.typ(ty.Elem, fallback)
	}
}

func (r *moduleResolver) signature(ret *TypeRef, params []Param, tok Token) {
	r.typ(ret, tok)
	for _, param := range params {
		r.typ(param.Type, param.Tok)
	}
}

func (r *moduleResolver) function(fn *FuncDecl) {
	r.signature(fn.RetType, fn.Params, fn.Tok)
	locals := &moduleLocals{names: make(map[string]bool)}
	if fn.Owner != "" && !fn.IsStatic {
		locals.names["this"] = true
	}
	for _, param := range fn.Params {
		locals.names[param.Name] = true
	}
	r.block(fn.Body, locals)
}

func (r *moduleResolver) resolve() {
	program := r.file.program
	for _, ext := range program.Externs {
		r.signature(ext.RetType, ext.Params, ext.Tok)
	}
	for _, constant := range program.Consts {
		r.typ(constant.Type, constant.Tok)
		r.expr(&constant.Value, nil)
	}
	for _, st := range program.Structs {
		for _, field := range st.Fields {
			r.typ(field.Type, field.Tok)
		}
		for _, method := range st.Methods {
			r.function(method)
		}
	}
	for _, fn := range program.Funcs {
		r.function(fn)
	}
}

type moduleLocals struct {
	parent *moduleLocals
	names  map[string]bool
}

func (s *moduleLocals) contains(name string) bool {
	for ; s != nil; s = s.parent {
		if s.names[name] {
			return true
		}
	}
	return false
}

func (s *moduleLocals) child() *moduleLocals {
	return &moduleLocals{parent: s, names: make(map[string]bool)}
}

func (r *moduleResolver) block(b *BlockStmt, scope *moduleLocals) {
	if b == nil || r.err != nil {
		return
	}
	scope = scope.child()
	for _, stmt := range b.Stmts {
		r.stmt(stmt, scope)
	}
}

func (r *moduleResolver) stmt(stmt Stmt, scope *moduleLocals) {
	switch s := stmt.(type) {
	case *BlockStmt:
		r.block(s, scope)
	case *VarStmt:
		r.typ(s.Type, s.Tok)
		r.expr(&s.Init, scope)
		scope.names[s.Name] = true
	case *IfStmt:
		r.expr(&s.Cond, scope)
		r.block(s.Then, scope)
		r.stmt(s.Else, scope)
	case *WhileStmt:
		r.expr(&s.Cond, scope)
		r.block(s.Body, scope)
	case *ForStmt:
		loop := scope.child()
		r.stmt(s.Init, loop)
		r.expr(&s.Cond, loop)
		r.expr(&s.Post, loop)
		r.block(s.Body, loop)
	case *ForeachStmt:
		r.typ(s.VarType, s.Tok)
		r.expr(&s.Iter, scope)
		loop := scope.child()
		loop.names[s.VarName] = true
		r.block(s.Body, loop)
	case *ReturnStmt:
		r.expr(&s.Value, scope)
	case *DeferStmt:
		r.stmt(s.Body, scope)
	case *ExprStmt:
		r.expr(&s.Expr, scope)
	case *TryStmt:
		r.block(s.TryBlock, scope)
		r.typ(s.CatchVarType, s.Tok)
		catch := scope.child()
		catch.names[s.CatchVar] = true
		r.block(s.CatchBlock, catch)
		r.block(s.FinallyBlock, scope)
	case *ThrowStmt:
		r.expr(&s.Value, scope)
	}
}

func (r *moduleResolver) expr(expr *Expr, scope *moduleLocals) {
	if r.err != nil {
		return
	}
	switch e := (*expr).(type) {
	case *IdentExpr:
		if !scope.contains(e.Name) {
			symbol := r.unqualified(e.Name, false, e.Tok)
			e.Name = symbol.name
		}
	case *MemberExpr:
		id, isIdent := e.Target.(*IdentExpr)
		if !e.IsArrow && isIdent && !scope.contains(id.Name) && r.file.aliases[id.Name] != nil {
			symbol := r.qualified(id.Name, e.Member, false, e.Tok)
			*expr = &IdentExpr{Name: symbol.name, Tok: e.Tok}
		} else {
			r.expr(&e.Target, scope)
		}
	case *AssignExpr:
		r.expr(&e.Left, scope)
		r.expr(&e.Right, scope)
	case *BinaryExpr:
		r.expr(&e.Left, scope)
		r.expr(&e.Right, scope)
	case *UnaryExpr:
		r.expr(&e.Operand, scope)
	case *TernaryExpr:
		r.expr(&e.Cond, scope)
		r.expr(&e.Then, scope)
		r.expr(&e.Else, scope)
	case *CallExpr:
		for _, ty := range e.TypeArgs {
			r.typ(ty, e.Tok)
		}
		r.expr(&e.Callee, scope)
		for i := range e.Args {
			r.expr(&e.Args[i], scope)
		}
	case *IndexExpr:
		r.expr(&e.Target, scope)
		r.expr(&e.Index, scope)
	case *SliceExpr:
		r.expr(&e.Target, scope)
		r.expr(&e.Start, scope)
		r.expr(&e.End, scope)
	case *CastExpr:
		r.typ(e.TargetType, e.Tok)
		r.expr(&e.Value, scope)
	case *SizeofExpr:
		r.typ(e.TargetType, e.Tok)
	case *ArrayLitExpr:
		for i := range e.Elems {
			r.expr(&e.Elems[i], scope)
		}
	case *StructLitExpr:
		e.StructName = r.typeName(e.StructName, e.Tok)
		for i := range e.Fields {
			r.expr(&e.Fields[i].Value, scope)
		}
	case *AwaitExpr:
		r.expr(&e.Operand, scope)
	}
}
