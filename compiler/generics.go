package compiler

import (
	"fmt"
	"reflect"
	"strings"
)

func (p *Parser) parseGenericFunc(retPos int, owner string, isStatic, isAsync bool, name Token) (*FuncDecl, error) {
	p.advance() // <
	params := make(map[string]bool)
	var names []string
	for {
		param, err := p.expect(TokIdent, "type parameter name")
		if err != nil {
			return nil, err
		}
		if _, builtin := builtinTypeNames[param.Lexeme]; builtin || param.Lexeme == "Span" || param.Lexeme == "Task" || param.Lexeme == "fn" {
			return nil, p.errAt(param, "reserved type parameter name")
		}
		if params[param.Lexeme] {
			return nil, p.errAt(param, "duplicate type parameter")
		}
		params[param.Lexeme] = true
		names = append(names, param.Lexeme)
		if !p.match(TokComma) {
			break
		}
	}
	if _, err := p.expect(TokGt, "'>'"); err != nil {
		return nil, err
	}

	// The parameters are declared after the return type, but scope over it.
	savedParams, signaturePos := p.genericTypeParams, p.pos
	p.genericTypeParams = params
	defer func() { p.genericTypeParams = savedParams }()
	p.pos = retPos
	ret, err := p.parseType()
	if err != nil {
		return nil, err
	}
	p.pos = signaturePos
	fn, err := p.parseFuncRest(owner, isStatic, isAsync, ret, name)
	if err != nil {
		return nil, err
	}
	fn.TypeParams = names
	return fn, nil
}

func (p *Parser) parseGenericCallTypes() ([]*TypeRef, error) {
	var args []*TypeRef
	for {
		arg, err := p.parseType()
		if err != nil {
			return nil, err
		}
		args = append(args, arg)
		if !p.match(TokComma) {
			break
		}
	}
	if _, err := p.expect(TokGt, "'>'"); err != nil {
		return nil, err
	}
	return args, nil
}

const maxSpecializationsPerRoot = 256

type genericInstance struct {
	template *FuncDecl
	name     string
	bindings map[string]*TypeRef
	budget   *int
}

type genericSpecializer struct {
	templates    map[string]*FuncDecl
	instances    map[string]string
	symbols      map[string]bool
	structs      map[string]bool
	pending      []genericInstance
	nextID       int
	reserveNames bool
	budget       *int
	err          error
}

func genericError(tok Token, format string, args ...any) error {
	return fmt.Errorf("%s:%d:%d: %s", tok.File, tok.Line, tok.Col, fmt.Sprintf(format, args...))
}

func specializeGenericFunctions(prog *Program) (map[string]*FuncDecl, error) {
	s := genericSpecializer{
		templates: make(map[string]*FuncDecl),
		instances: make(map[string]string),
		symbols:   make(map[string]bool),
		structs:   make(map[string]bool),
	}
	var funcs []*FuncDecl
	for _, ext := range prog.Externs {
		s.symbols[ext.Name] = true
	}
	for _, c := range prog.Consts {
		s.symbols[c.Name] = true
	}
	for _, st := range prog.Structs {
		s.structs[st.Name] = true
		s.symbols[st.Name] = true
		for _, m := range st.Methods {
			s.symbols[st.Name+"_"+m.Name] = true
		}
	}
	for _, fn := range prog.Funcs {
		if len(fn.TypeParams) == 0 {
			if s.templates[fn.Name] != nil {
				return nil, genericError(fn.Tok, "duplicate function %q", fn.Tok.Lexeme)
			}
			funcs = append(funcs, fn)
		} else {
			if s.symbols[fn.Name] {
				return nil, genericError(fn.Tok, "duplicate function %q", fn.Tok.Lexeme)
			}
			s.templates[fn.Name] = fn
		}
		s.symbols[fn.Name] = true
	}

	if len(s.templates) != 0 {
		// Generated names must not collide with a local or capture a user name
		// that should otherwise be reported as undefined.
		s.reserveNames = true
		s.rewrite(reflect.ValueOf(prog), nil)
		s.reserveNames = false
	}

	// Expand concrete roots first, then drain the discovered specializations.
	// A specialization is interned before processing its body, so ordinary
	// recursion reuses it and type-expanding recursion hits a finite limit.
	concrete := *prog
	concrete.Funcs = funcs
	expanded := s.rewrite(reflect.ValueOf(&concrete), nil).Interface().(*Program)
	for i := 0; s.err == nil && i < len(s.pending); i++ {
		instance := s.pending[i]
		s.budget = instance.budget
		fn := *instance.template
		fn.Name = instance.name
		fn.TypeParams = nil
		specialized := s.rewrite(reflect.ValueOf(&fn), instance.bindings).Interface().(*FuncDecl)
		expanded.Funcs = append(expanded.Funcs, specialized)
	}
	if s.err != nil {
		return nil, s.err
	}
	*prog = *expanded
	return s.templates, nil
}

// rewrite performs a copy-on-write walk over AST fields. Each specialization
// copies its entire subtree because the checker annotates expressions in place.
// This also walks nested type fields, including callback signatures.
func (s *genericSpecializer) rewrite(v reflect.Value, bindings map[string]*TypeRef) reflect.Value {
	if s.err != nil {
		return v
	}
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return v
		}
		if !s.reserveNames {
			if node, ok := v.Interface().(*TypeRef); ok && node.Kind == TypeParam {
				return reflect.ValueOf(bindings[node.Name])
			}
		}
		elem := s.rewrite(v.Elem(), bindings)
		if elem == v.Elem() && bindings == nil {
			return v
		}
		result := reflect.New(v.Type().Elem())
		result.Elem().Set(elem)
		return result
	case reflect.Interface:
		if !v.IsNil() {
			elem := v.Elem()
			if updated := s.rewrite(elem, bindings); updated != elem {
				return updated
			}
		}
	case reflect.Struct:
		var result reflect.Value
		for i := 0; i < v.NumField(); i++ {
			field := v.Field(i)
			if !field.CanInterface() {
				continue
			}
			updated := s.rewrite(field, bindings)
			if updated != field {
				if !result.IsValid() {
					result = reflect.New(v.Type()).Elem()
					result.Set(v)
				}
				result.Field(i).Set(updated)
			}
		}
		if !result.IsValid() {
			result = v
		}
		if !s.reserveNames && s.err == nil && v.Type() == reflect.TypeFor[CallExpr]() {
			call := result.Interface().(CallExpr)
			if s.resolveCall(&call) {
				return reflect.ValueOf(call)
			}
		}
		return result
	case reflect.Slice:
		var result reflect.Value
		for i := 0; i < v.Len(); i++ {
			elem := v.Index(i)
			updated := s.rewrite(elem, bindings)
			if updated != elem {
				if !result.IsValid() {
					result = reflect.MakeSlice(v.Type(), v.Len(), v.Len())
					reflect.Copy(result, v)
				}
				result.Index(i).Set(updated)
			}
		}
		if result.IsValid() {
			return result
		}
	case reflect.String:
		if s.reserveNames && strings.HasPrefix(v.String(), "_nn_generic_") {
			s.symbols[v.String()] = true
		}
	}
	return v
}

func (s *genericSpecializer) resolveCall(call *CallExpr) bool {
	ident, direct := call.Callee.(*IdentExpr)
	if !direct {
		if len(call.TypeArgs) != 0 {
			s.err = genericError(call.Tok, "explicit type arguments require a named generic function")
		}
		return false
	}
	template := s.templates[ident.Name]
	if len(call.TypeArgs) == 0 {
		return false
	}
	if template == nil {
		s.err = genericError(call.Tok, "%q is not a generic function", ident.Tok.Lexeme)
		return false
	}
	if len(call.TypeArgs) != len(template.TypeParams) {
		s.err = genericError(call.Tok, "generic function %q expects %d type arguments, got %d", ident.Tok.Lexeme, len(template.TypeParams), len(call.TypeArgs))
		return false
	}

	bindings := make(map[string]*TypeRef, len(call.TypeArgs))
	keyParts := []string{template.Name}
	for i, arg := range call.TypeArgs {
		if !s.supportedArg(arg, false) {
			s.err = genericError(call.Tok, "unsupported generic type argument %s", arg)
			return false
		}
		keyParts = append(keyParts, arg.String())
		bindings[template.TypeParams[i]] = arg
	}
	key := strings.Join(keyParts, "\x00")
	name, exists := s.instances[key]
	if !exists {
		budget := s.budget
		if budget == nil {
			budget = new(int)
		}
		if *budget >= maxSpecializationsPerRoot {
			s.err = genericError(call.Tok, "generic specialization limit (%d per concrete root) exceeded", maxSpecializationsPerRoot)
			return false
		}
		*budget = *budget + 1
		for {
			name = fmt.Sprintf("_nn_generic_%d", s.nextID)
			s.nextID++
			if !s.symbols[name] {
				break
			}
		}
		s.instances[key] = name
		s.pending = append(s.pending, genericInstance{template, name, bindings, budget})
	}
	callee := *ident
	callee.Name = name
	call.Callee = &callee
	call.TypeArgs = nil
	return true
}

func (s *genericSpecializer) supportedArg(t *TypeRef, allowVoid bool) bool {
	switch t.Kind {
	case TypeVoid:
		return allowVoid
	case TypeBool, TypeChar, TypeI8, TypeI16, TypeI32, TypeI64,
		TypeU8, TypeU16, TypeU32, TypeU64, TypeISize, TypeUSize,
		TypeF32, TypeF64, TypeStr, TypeError:
		return true
	case TypeStruct:
		return s.structs[t.Name]
	case TypePtr:
		return s.supportedArg(t.Elem, true)
	default:
		return false
	}
}
