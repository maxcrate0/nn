package compiler

import (
	"fmt"
	"strconv"
)

type Parser struct {
	tokens            []Token
	pos               int
	genericTypeParams map[string]bool
	importAliases     map[string]bool
}

func NewParser(tokens []Token) *Parser {
	p := &Parser{tokens: tokens, importAliases: make(map[string]bool)}
	for i := 0; i+3 < len(tokens); i++ {
		if tokens[i].Kind == TokImport && tokens[i+1].Kind == TokString &&
			tokens[i+2].Kind == TokIdent && tokens[i+2].Lexeme == "as" && tokens[i+3].Kind == TokIdent {
			p.importAliases[tokens[i+3].Lexeme] = true
		}
	}
	return p
}

func (p *Parser) peek() Token {
	if p.pos >= len(p.tokens) {
		return p.tokens[len(p.tokens)-1]
	}
	return p.tokens[p.pos]
}

func (p *Parser) peekAt(offset int) Token {
	idx := p.pos + offset
	if idx >= len(p.tokens) {
		return p.tokens[len(p.tokens)-1]
	}
	return p.tokens[idx]
}

func (p *Parser) advance() Token {
	tok := p.peek()
	if p.pos < len(p.tokens)-1 {
		p.pos++
	}
	return tok
}

func (p *Parser) match(kinds ...TokenKind) bool {
	cur := p.peek().Kind
	for _, k := range kinds {
		if cur == k {
			p.advance()
			return true
		}
	}
	return false
}

func (p *Parser) expect(kind TokenKind, msg string) (Token, error) {
	tok := p.peek()
	if tok.Kind != kind {
		return Token{}, fmt.Errorf("%s:%d:%d: expected %s, got %q", tok.File, tok.Line, tok.Col, msg, tok.Lexeme)
	}
	p.advance()
	return tok, nil
}

func (p *Parser) errAt(tok Token, msg string) error {
	return fmt.Errorf("%s:%d:%d: %s (got %q)", tok.File, tok.Line, tok.Col, msg, tok.Lexeme)
}

func (p *Parser) ParseProgram() (*Program, error) {
	prog := &Program{}
	if p.peek().Kind == TokIdent && p.peek().Lexeme == "module" && p.peekAt(2).Kind == TokSemi {
		p.advance()
		name, err := p.expect(TokIdent, "module name")
		if err != nil {
			return nil, err
		}
		p.advance() // ;
		prog.Module = name.Lexeme
	}
	for p.peek().Kind != TokEOF {
		if p.peek().Kind == TokIdent && p.peek().Lexeme == "module" && p.peekAt(2).Kind == TokSemi {
			return nil, p.errAt(p.peek(), "module declaration must be the first directive")
		}
		// Optional namespace/using directives (C# style)
		if p.match(TokNamespace) {
			for p.peek().Kind != TokSemi && p.peek().Kind != TokEOF {
				p.advance()
			}
			p.match(TokSemi)
			continue
		}
		if p.match(TokUsing) {
			for p.peek().Kind != TokSemi && p.peek().Kind != TokEOF {
				p.advance()
			}
			p.match(TokSemi)
			continue
		}
		if p.match(TokImport) {
			strTok, err := p.expect(TokString, "import path string")
			if err != nil {
				return nil, err
			}
			imp := sourceImport{path: strTok.Lexeme[1 : len(strTok.Lexeme)-1], tok: strTok}
			if p.peek().Kind == TokIdent && p.peek().Lexeme == "as" {
				p.advance()
				imp.alias, err = p.expect(TokIdent, "import alias")
				if err != nil {
					return nil, err
				}
			}
			if _, err := p.expect(TokSemi, "';'"); err != nil {
				return nil, err
			}
			prog.Imports = append(prog.Imports, imp.path)
			prog.imports = append(prog.imports, imp)
			continue
		}
		if p.match(TokLink) {
			strTok, err := p.expect(TokString, "link library name string")
			if err != nil {
				return nil, err
			}
			if _, err := p.expect(TokSemi, "';'"); err != nil {
				return nil, err
			}
			lib := strTok.Lexeme[1 : len(strTok.Lexeme)-1]
			prog.Links = append(prog.Links, lib)
			continue
		}
		if p.match(TokCFile) {
			strTok, err := p.expect(TokString, "cfile path string")
			if err != nil {
				return nil, err
			}
			if _, err := p.expect(TokSemi, "';'"); err != nil {
				return nil, err
			}
			cpath := strTok.Lexeme[1 : len(strTok.Lexeme)-1]
			prog.CFiles = append(prog.CFiles, cpath)
			continue
		}

		// Optional visibility/static/async modifiers
		isStatic := false
		isAsync := false
		isPublic := false
		for p.peek().Kind == TokPublic || p.peek().Kind == TokPrivate || p.peek().Kind == TokStatic || p.peek().Kind == TokAsync {
			if p.peek().Kind == TokStatic {
				isStatic = true
			}
			if p.peek().Kind == TokAsync {
				isAsync = true
			}
			if p.peek().Kind == TokPublic || p.peek().Kind == TokPrivate {
				isPublic = p.peek().Kind == TokPublic
			}
			p.advance()
		}

		switch p.peek().Kind {
		case TokExtern:
			ext, err := p.parseExtern()
			if err != nil {
				return nil, err
			}
			ext.Public = isPublic
			prog.Externs = append(prog.Externs, ext)
		case TokConst:
			c, err := p.parseConst()
			if err != nil {
				return nil, err
			}
			c.Public = isPublic
			prog.Consts = append(prog.Consts, c)
		case TokStruct:
			st, err := p.parseStruct()
			if err != nil {
				return nil, err
			}
			st.Public = isPublic
			prog.Structs = append(prog.Structs, st)
		default:
			fn, err := p.parseFunc("", isStatic, isAsync)
			if err != nil {
				return nil, err
			}
			fn.Public = isPublic
			prog.Funcs = append(prog.Funcs, fn)
		}
	}
	return prog, nil
}

func (p *Parser) parseExtern() (*ExternDecl, error) {
	tok := p.advance() // extern
	retType, err := p.parseType()
	if err != nil {
		return nil, err
	}
	nameTok, err := p.expect(TokIdent, "extern function name")
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(TokLParen, "'('"); err != nil {
		return nil, err
	}
	var params []Param
	isVariadic := false
	for p.peek().Kind != TokRParen && p.peek().Kind != TokEOF {
		if p.match(TokEllipsis) {
			isVariadic = true
			break
		}
		pt, err := p.parseType()
		if err != nil {
			return nil, err
		}
		pname := ""
		ptok := p.peek()
		if p.peek().Kind == TokIdent {
			pname = p.advance().Lexeme
		}
		params = append(params, Param{Name: pname, Type: pt, Tok: ptok})
		if !p.match(TokComma) {
			break
		}
	}
	if _, err := p.expect(TokRParen, "')'"); err != nil {
		return nil, err
	}
	if _, err := p.expect(TokSemi, "';'"); err != nil {
		return nil, err
	}
	return &ExternDecl{Name: nameTok.Lexeme, RetType: retType, Params: params, IsVariadic: isVariadic, Tok: tok}, nil
}

func (p *Parser) parseConst() (*ConstDecl, error) {
	tok := p.advance() // const
	ty, err := p.parseType()
	if err != nil {
		return nil, err
	}
	nameTok, err := p.expect(TokIdent, "const name")
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(TokAssign, "'='"); err != nil {
		return nil, err
	}
	val, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(TokSemi, "';'"); err != nil {
		return nil, err
	}
	return &ConstDecl{Name: nameTok.Lexeme, Type: ty, Value: val, Tok: tok}, nil
}

func (p *Parser) parseStruct() (*StructDecl, error) {
	tok := p.advance() // struct
	nameTok, err := p.expect(TokIdent, "struct name")
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(TokLBrace, "'{'"); err != nil {
		return nil, err
	}
	st := &StructDecl{Name: nameTok.Lexeme, Tok: tok}
	for p.peek().Kind != TokRBrace && p.peek().Kind != TokEOF {
		isStatic := false
		for p.peek().Kind == TokPublic || p.peek().Kind == TokPrivate || p.peek().Kind == TokStatic {
			if p.peek().Kind == TokStatic {
				isStatic = true
			}
			p.advance()
		}
		ty, err := p.parseType()
		if err != nil {
			return nil, err
		}
		memTok, err := p.expect(TokIdent, "member name")
		if err != nil {
			return nil, err
		}
		if p.peek().Kind == TokLParen {
			fn, err := p.parseFuncRest(nameTok.Lexeme, isStatic, false, ty, memTok)
			if err != nil {
				return nil, err
			}
			st.Methods = append(st.Methods, fn)
		} else {
			if _, err := p.expect(TokSemi, "';'"); err != nil {
				return nil, err
			}
			st.Fields = append(st.Fields, FieldDecl{Name: memTok.Lexeme, Type: ty, Tok: memTok})
		}
	}
	if _, err := p.expect(TokRBrace, "'}'"); err != nil {
		return nil, err
	}
	return st, nil
}

func (p *Parser) parseFunc(owner string, isStatic, isAsync bool) (*FuncDecl, error) {
	retPos := p.pos
	retType, err := p.parseType()
	if err != nil {
		return nil, err
	}
	nameTok, err := p.expect(TokIdent, "function name")
	if err != nil {
		return nil, err
	}
	if p.peek().Kind != TokLt {
		return p.parseFuncRest(owner, isStatic, isAsync, retType, nameTok)
	}
	if owner != "" || isAsync || nameTok.Lexeme == "Main" {
		return nil, p.errAt(nameTok, "generic functions must be non-async top-level functions other than Main")
	}
	return p.parseGenericFunc(retPos, owner, isStatic, isAsync, nameTok)
}

func (p *Parser) parseFuncRest(owner string, isStatic, isAsync bool, retType *TypeRef, nameTok Token) (*FuncDecl, error) {
	if isAsync && retType.Kind != TypeTask {
		retType = &TypeRef{Kind: TypeTask, Elem: retType}
	}
	if _, err := p.expect(TokLParen, "'('"); err != nil {
		return nil, err
	}
	var params []Param
	for p.peek().Kind != TokRParen && p.peek().Kind != TokEOF {
		pt, err := p.parseType()
		if err != nil {
			return nil, err
		}
		pnTok, err := p.expect(TokIdent, "parameter name")
		if err != nil {
			return nil, err
		}
		params = append(params, Param{Name: pnTok.Lexeme, Type: pt, Tok: pnTok})
		if !p.match(TokComma) {
			break
		}
	}
	if _, err := p.expect(TokRParen, "')'"); err != nil {
		return nil, err
	}
	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	return &FuncDecl{
		Name:     nameTok.Lexeme,
		Owner:    owner,
		IsStatic: isStatic,
		IsAsync:  isAsync,
		RetType:  retType,
		Params:   params,
		Body:     body,
		Tok:      nameTok,
	}, nil
}

var builtinTypeNames = map[string]TypeKind{
	"void":   TypeVoid,
	"bool":   TypeBool,
	"char":   TypeChar,
	"i8":     TypeI8,
	"sbyte":  TypeI8,
	"i16":    TypeI16,
	"short":  TypeI16,
	"i32":    TypeI32,
	"int":    TypeI32,
	"i64":    TypeI64,
	"long":   TypeI64,
	"u8":     TypeU8,
	"byte":   TypeU8,
	"u16":    TypeU16,
	"ushort": TypeU16,
	"u32":    TypeU32,
	"uint":   TypeU32,
	"u64":    TypeU64,
	"ulong":  TypeU64,
	"isize":  TypeISize,
	"nint":   TypeISize,
	"usize":  TypeUSize,
	"nuint":  TypeUSize,
	"f32":    TypeF32,
	"float":  TypeF32,
	"f64":    TypeF64,
	"double": TypeF64,
	"str":    TypeStr,
	"string": TypeStr,
	"Error":  TypeError,
}

func (p *Parser) qualifiedName(tok Token) (string, error) {
	if !p.match(TokDot) {
		return tok.Lexeme, nil
	}
	member, err := p.expect(TokIdent, "qualified name member")
	if err != nil {
		return "", err
	}
	return tok.Lexeme + "." + member.Lexeme, nil
}

func (p *Parser) parseType() (*TypeRef, error) {
	tok := p.peek()
	if tok.Kind == TokVar {
		p.advance()
		return &TypeRef{Kind: TypeVar, Name: "var"}, nil
	}
	if tok.Kind != TokIdent {
		return nil, p.errAt(tok, "expected type name")
	}
	p.advance()

	if tok.Lexeme == "fn" && p.match(TokLParen) {
		var params []*TypeRef
		if p.peek().Kind != TokRParen {
			for {
				param, err := p.parseType()
				if err != nil {
					return nil, err
				}
				params = append(params, param)
				if !p.match(TokComma) {
					break
				}
			}
		}
		if _, err := p.expect(TokRParen, "')'"); err != nil {
			return nil, err
		}
		if _, err := p.expect(TokArrow, "'->'"); err != nil {
			return nil, err
		}
		ret, err := p.parseType()
		if err != nil {
			return nil, err
		}
		return &TypeRef{Kind: TypeFunc, FnParams: params, FnReturn: ret}, nil
	}

	name, err := p.qualifiedName(tok)
	if err != nil {
		return nil, err
	}
	var base *TypeRef
	if (name == "Span" || name == "Task") && p.peek().Kind == TokLt {
		p.advance() // <
		elem, err := p.parseType()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(TokGt, "'>'"); err != nil {
			return nil, err
		}
		if tok.Lexeme == "Task" {
			base = &TypeRef{Kind: TypeTask, Elem: elem}
		} else {
			base = &TypeRef{Kind: TypeSlice, Elem: elem}
		}
	} else if p.genericTypeParams[name] {
		base = &TypeRef{Kind: TypeParam, Name: name}
	} else if kind, ok := builtinTypeNames[name]; ok {
		base = &TypeRef{Kind: kind, Name: name}
	} else {
		base = &TypeRef{Kind: TypeStruct, Name: name, nameTok: tok}
	}

	for {
		if p.match(TokStar) {
			base = &TypeRef{Kind: TypePtr, Elem: base}
		} else if p.peek().Kind == TokLBracket {
			p.advance() // [
			if p.match(TokRBracket) {
				base = &TypeRef{Kind: TypeSlice, Elem: base}
			} else {
				lenTok, err := p.expect(TokInt, "array length")
				if err != nil {
					return nil, err
				}
				n, err := strconv.ParseInt(lenTok.Lexeme, 0, 64)
				if err != nil || n <= 0 {
					return nil, p.errAt(lenTok, "invalid array length")
				}
				if _, err := p.expect(TokRBracket, "']'"); err != nil {
					return nil, err
				}
				base = &TypeRef{Kind: TypeArray, Elem: base, ArrayLen: n}
			}
		} else {
			break
		}
	}
	return base, nil
}

func (p *Parser) parseBlock() (*BlockStmt, error) {
	tok, err := p.expect(TokLBrace, "'{'")
	if err != nil {
		return nil, err
	}
	var stmts []Stmt
	for p.peek().Kind != TokRBrace && p.peek().Kind != TokEOF {
		st, err := p.parseStmt()
		if err != nil {
			return nil, err
		}
		stmts = append(stmts, st)
	}
	if _, err := p.expect(TokRBrace, "'}'"); err != nil {
		return nil, err
	}
	return &BlockStmt{Stmts: stmts, Tok: tok}, nil
}

func (p *Parser) looksLikeVarDecl() bool {
	tok := p.peek()
	if tok.Kind == TokVar {
		return true
	}
	if tok.Kind != TokIdent {
		return false
	}
	if _, ok := builtinTypeNames[tok.Lexeme]; ok && p.peekAt(1).Kind != TokDot {
		return true
	}
	if tok.Lexeme == "fn" && p.peekAt(1).Kind == TokLParen {
		next := *p
		_, err := next.parseType()
		return err == nil && next.peek().Kind == TokIdent
	}
	if (tok.Lexeme == "Span" || tok.Lexeme == "Task") && p.peekAt(1).Kind == TokLt {
		return true
	}
	// Custom struct type: Ident (* | [N?] )* Ident
	i := 1
	if p.peekAt(1).Kind == TokDot && p.peekAt(2).Kind == TokIdent {
		i += 2
		if p.peekAt(i).Kind == TokStar && !p.importAliases[tok.Lexeme] {
			return false
		}
	}
	for {
		t := p.peekAt(i)
		if t.Kind == TokStar {
			i++
			continue
		}
		if t.Kind == TokLBracket {
			if p.peekAt(i+1).Kind == TokRBracket {
				i += 2
				continue
			}
			if p.peekAt(i+1).Kind == TokInt && p.peekAt(i+2).Kind == TokRBracket {
				i += 3
				continue
			}
			return false
		}
		break
	}
	return p.peekAt(i).Kind == TokIdent
}

func (p *Parser) parseStmt() (Stmt, error) {
	tok := p.peek()
	switch tok.Kind {
	case TokLBrace:
		return p.parseBlock()
	case TokIf:
		return p.parseIf()
	case TokWhile:
		return p.parseWhile()
	case TokFor:
		return p.parseFor()
	case TokForeach:
		return p.parseForeach()
	case TokReturn:
		p.advance()
		var val Expr
		if p.peek().Kind != TokSemi {
			var err error
			val, err = p.parseExpr()
			if err != nil {
				return nil, err
			}
		}
		if _, err := p.expect(TokSemi, "';'"); err != nil {
			return nil, err
		}
		return &ReturnStmt{Value: val, Tok: tok}, nil
	case TokDefer:
		p.advance()
		var body Stmt
		var err error
		if p.peek().Kind == TokLBrace {
			body, err = p.parseBlock()
		} else {
			var e Expr
			e, err = p.parseExpr()
			if err == nil {
				_, err = p.expect(TokSemi, "';'")
			}
			body = &ExprStmt{Expr: e, Tok: tok}
		}
		if err != nil {
			return nil, err
		}
		return &DeferStmt{Body: body, Tok: tok}, nil
	case TokTry:
		return p.parseTry()
	case TokThrow:
		p.advance()
		val, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(TokSemi, "';'"); err != nil {
			return nil, err
		}
		return &ThrowStmt{Value: val, Tok: tok}, nil
	case TokBreak:
		p.advance()
		if _, err := p.expect(TokSemi, "';'"); err != nil {
			return nil, err
		}
		return &BreakStmt{Tok: tok}, nil
	case TokContinue:
		p.advance()
		if _, err := p.expect(TokSemi, "';'"); err != nil {
			return nil, err
		}
		return &ContinueStmt{Tok: tok}, nil
	}

	if p.looksLikeVarDecl() {
		v, err := p.parseVarStmt(true)
		if err != nil {
			return nil, err
		}
		return v, nil
	}

	e, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(TokSemi, "';'"); err != nil {
		return nil, err
	}
	return &ExprStmt{Expr: e, Tok: tok}, nil
}

func (p *Parser) parseVarStmt(expectSemi bool) (*VarStmt, error) {
	tok := p.peek()
	ty, err := p.parseType()
	if err != nil {
		return nil, err
	}
	nameTok, err := p.expect(TokIdent, "variable name")
	if err != nil {
		return nil, err
	}
	var initExpr Expr
	if p.match(TokAssign) {
		initExpr, err = p.parseExpr()
		if err != nil {
			return nil, err
		}
	}
	if expectSemi {
		if _, err := p.expect(TokSemi, "';'"); err != nil {
			return nil, err
		}
	}
	return &VarStmt{Name: nameTok.Lexeme, Type: ty, Init: initExpr, Tok: tok}, nil
}

func (p *Parser) parseTry() (*TryStmt, error) {
	tok := p.advance() // try
	tryBlk, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	st := &TryStmt{TryBlock: tryBlk, Tok: tok}
	if p.match(TokCatch) {
		if p.match(TokLParen) {
			ty, err := p.parseType()
			if err != nil {
				return nil, err
			}
			vTok, err := p.expect(TokIdent, "catch variable name")
			if err != nil {
				return nil, err
			}
			if _, err := p.expect(TokRParen, "')'"); err != nil {
				return nil, err
			}
			st.CatchVarType = ty
			st.CatchVar = vTok.Lexeme
		}
		catchBlk, err := p.parseBlock()
		if err != nil {
			return nil, err
		}
		st.CatchBlock = catchBlk
	}
	if p.match(TokFinally) {
		finBlk, err := p.parseBlock()
		if err != nil {
			return nil, err
		}
		st.FinallyBlock = finBlk
	}
	if st.CatchBlock == nil && st.FinallyBlock == nil {
		return nil, p.errAt(tok, "try statement requires catch or finally block")
	}
	return st, nil
}

func (p *Parser) parseIf() (*IfStmt, error) {
	tok := p.advance() // if
	if _, err := p.expect(TokLParen, "'('"); err != nil {
		return nil, err
	}
	cond, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(TokRParen, "')'"); err != nil {
		return nil, err
	}
	thenBlk, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	var elseStmt Stmt
	if p.match(TokElse) {
		if p.peek().Kind == TokIf {
			elseStmt, err = p.parseIf()
		} else {
			elseStmt, err = p.parseBlock()
		}
		if err != nil {
			return nil, err
		}
	}
	return &IfStmt{Cond: cond, Then: thenBlk, Else: elseStmt, Tok: tok}, nil
}

func (p *Parser) parseWhile() (*WhileStmt, error) {
	tok := p.advance() // while
	if _, err := p.expect(TokLParen, "'('"); err != nil {
		return nil, err
	}
	cond, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(TokRParen, "')'"); err != nil {
		return nil, err
	}
	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	return &WhileStmt{Cond: cond, Body: body, Tok: tok}, nil
}

func (p *Parser) parseFor() (*ForStmt, error) {
	tok := p.advance() // for
	if _, err := p.expect(TokLParen, "'('"); err != nil {
		return nil, err
	}
	var initStmt Stmt
	var err error
	if !p.match(TokSemi) {
		if p.looksLikeVarDecl() {
			initStmt, err = p.parseVarStmt(true)
		} else {
			var e Expr
			e, err = p.parseExpr()
			if err == nil {
				_, err = p.expect(TokSemi, "';'")
			}
			initStmt = &ExprStmt{Expr: e, Tok: p.peek()}
		}
		if err != nil {
			return nil, err
		}
	}
	var cond Expr
	if !p.match(TokSemi) {
		cond, err = p.parseExpr()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(TokSemi, "';'"); err != nil {
			return nil, err
		}
	}
	var post Expr
	if p.peek().Kind != TokRParen {
		post, err = p.parseExpr()
		if err != nil {
			return nil, err
		}
	}
	if _, err := p.expect(TokRParen, "')'"); err != nil {
		return nil, err
	}
	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	return &ForStmt{Init: initStmt, Cond: cond, Post: post, Body: body, Tok: tok}, nil
}

func (p *Parser) parseForeach() (*ForeachStmt, error) {
	tok := p.advance() // foreach
	if _, err := p.expect(TokLParen, "'('"); err != nil {
		return nil, err
	}
	ty, err := p.parseType()
	if err != nil {
		return nil, err
	}
	varTok, err := p.expect(TokIdent, "loop variable name")
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(TokIn, "'in'"); err != nil {
		return nil, err
	}
	iter, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(TokRParen, "')'"); err != nil {
		return nil, err
	}
	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	return &ForeachStmt{VarName: varTok.Lexeme, VarType: ty, Iter: iter, Body: body, Tok: tok}, nil
}

// --- Expressions ---

func (p *Parser) parseExpr() (Expr, error) {
	return p.parseAssign()
}

func (p *Parser) parseAssign() (Expr, error) {
	left, err := p.parseTernary()
	if err != nil {
		return nil, err
	}
	tok := p.peek()
	switch tok.Kind {
	case TokAssign, TokPlusEq, TokMinusEq, TokStarEq, TokSlashEq, TokPercentEq, TokAmpEq, TokPipeEq, TokCaretEq:
		p.advance()
		right, err := p.parseAssign()
		if err != nil {
			return nil, err
		}
		return &AssignExpr{Op: tok.Kind, Left: left, Right: right, Tok: tok}, nil
	}
	return left, nil
}

func (p *Parser) parseTernary() (Expr, error) {
	cond, err := p.parseBinary(1)
	if err != nil {
		return nil, err
	}
	if p.match(TokQuestion) {
		tok := p.peek()
		thenExpr, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(TokColon, "':'"); err != nil {
			return nil, err
		}
		elseExpr, err := p.parseTernary()
		if err != nil {
			return nil, err
		}
		return &TernaryExpr{Cond: cond, Then: thenExpr, Else: elseExpr, Tok: tok}, nil
	}
	return cond, nil
}

func binPrec(k TokenKind) int {
	switch k {
	case TokOr:
		return 1
	case TokAnd:
		return 2
	case TokPipe:
		return 3
	case TokCaret:
		return 4
	case TokAmp:
		return 5
	case TokEq, TokNeq:
		return 6
	case TokLt, TokLte, TokGt, TokGte:
		return 7
	case TokShl, TokShr:
		return 8
	case TokPlus, TokMinus:
		return 9
	case TokStar, TokSlash, TokPercent:
		return 10
	}
	return 0
}

func (p *Parser) parseBinary(minPrec int) (Expr, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for {
		tok := p.peek()
		prec := binPrec(tok.Kind)
		if prec < minPrec {
			break
		}
		p.advance()
		right, err := p.parseBinary(prec + 1)
		if err != nil {
			return nil, err
		}
		left = &BinaryExpr{Op: tok.Kind, Left: left, Right: right, Tok: tok}
	}
	return left, nil
}

func (p *Parser) parseUnary() (Expr, error) {
	tok := p.peek()
	switch tok.Kind {
	case TokBang, TokTilde, TokMinus, TokPlus, TokAmp, TokStar, TokPlusPlus, TokMinusMinus:
		p.advance()
		operand, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return &UnaryExpr{Op: tok.Kind, Operand: operand, Tok: tok}, nil
	case TokAwait:
		p.advance()
		operand, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return &AwaitExpr{Operand: operand, Tok: tok}, nil
	case TokCast:
		p.advance()
		if _, err := p.expect(TokLt, "'<'"); err != nil {
			return nil, err
		}
		ty, err := p.parseType()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(TokGt, "'>'"); err != nil {
			return nil, err
		}
		if _, err := p.expect(TokLParen, "'('"); err != nil {
			return nil, err
		}
		val, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(TokRParen, "')'"); err != nil {
			return nil, err
		}
		return &CastExpr{TargetType: ty, Value: val, Tok: tok}, nil
	case TokSizeof:
		p.advance()
		if _, err := p.expect(TokLParen, "'('"); err != nil {
			return nil, err
		}
		ty, err := p.parseType()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(TokRParen, "')'"); err != nil {
			return nil, err
		}
		return &SizeofExpr{TargetType: ty, Tok: tok}, nil
	case TokNew:
		p.advance()
		nameTok, err := p.expect(TokIdent, "struct name")
		if err != nil {
			return nil, err
		}
		name, err := p.qualifiedName(nameTok)
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(TokLBrace, "'{'"); err != nil {
			return nil, err
		}
		var fields []FieldInit
		for p.peek().Kind != TokRBrace && p.peek().Kind != TokEOF {
			fnTok, err := p.expect(TokIdent, "field name")
			if err != nil {
				return nil, err
			}
			if _, err := p.expect(TokAssign, "'='"); err != nil {
				return nil, err
			}
			val, err := p.parseExpr()
			if err != nil {
				return nil, err
			}
			fields = append(fields, FieldInit{Name: fnTok.Lexeme, Value: val})
			if !p.match(TokComma) {
				break
			}
		}
		if _, err := p.expect(TokRBrace, "'}'"); err != nil {
			return nil, err
		}
		return &StructLitExpr{StructName: name, Fields: fields, Tok: tok}, nil
	}
	return p.parsePostfix()
}

func (p *Parser) parsePostfix() (Expr, error) {
	expr, err := p.parsePrimary()
	if err != nil {
		return nil, err
	}
	for {
		tok := p.peek()
		var typeArgs []*TypeRef
		if tok.Kind == TokColon && p.peekAt(1).Kind == TokColon && p.peekAt(2).Kind == TokLt {
			p.advance()
			p.advance()
			p.advance()
			typeArgs, err = p.parseGenericCallTypes()
			if err != nil {
				return nil, err
			}
			tok = p.peek()
			if tok.Kind != TokLParen {
				return nil, p.errAt(tok, "expected '(' after explicit type arguments")
			}
		}
		switch tok.Kind {
		case TokLParen:
			p.advance()
			var args []Expr
			for p.peek().Kind != TokRParen && p.peek().Kind != TokEOF {
				arg, err := p.parseExpr()
				if err != nil {
					return nil, err
				}
				args = append(args, arg)
				if !p.match(TokComma) {
					break
				}
			}
			if _, err := p.expect(TokRParen, "')'"); err != nil {
				return nil, err
			}
			expr = &CallExpr{Callee: expr, Args: args, TypeArgs: typeArgs, Tok: tok}
		case TokLBracket:
			p.advance()
			if p.match(TokDotDot) {
				var endExpr Expr
				if p.peek().Kind != TokRBracket {
					endExpr, err = p.parseExpr()
					if err != nil {
						return nil, err
					}
				}
				if _, err := p.expect(TokRBracket, "']'"); err != nil {
					return nil, err
				}
				expr = &SliceExpr{Target: expr, Start: nil, End: endExpr, Tok: tok}
			} else {
				first, err := p.parseExpr()
				if err != nil {
					return nil, err
				}
				if p.match(TokDotDot) {
					var endExpr Expr
					if p.peek().Kind != TokRBracket {
						endExpr, err = p.parseExpr()
						if err != nil {
							return nil, err
						}
					}
					if _, err := p.expect(TokRBracket, "']'"); err != nil {
						return nil, err
					}
					expr = &SliceExpr{Target: expr, Start: first, End: endExpr, Tok: tok}
				} else {
					if _, err := p.expect(TokRBracket, "']'"); err != nil {
						return nil, err
					}
					expr = &IndexExpr{Target: expr, Index: first, Tok: tok}
				}
			}
		case TokDot, TokArrow:
			isArrow := tok.Kind == TokArrow
			p.advance()
			memTok, err := p.expect(TokIdent, "member name")
			if err != nil {
				return nil, err
			}
			expr = &MemberExpr{Target: expr, Member: memTok.Lexeme, IsArrow: isArrow, Tok: tok}
		case TokPlusPlus, TokMinusMinus:
			p.advance()
			expr = &UnaryExpr{Op: tok.Kind, Operand: expr, IsPost: true, Tok: tok}
		default:
			return expr, nil
		}
	}
}

func (p *Parser) parsePrimary() (Expr, error) {
	tok := p.peek()
	switch tok.Kind {
	case TokInt, TokFloat, TokString, TokChar, TokTrue, TokFalse, TokNull:
		p.advance()
		return &LiteralExpr{Kind: tok.Kind, Value: tok.Lexeme, Tok: tok}, nil
	case TokThis:
		p.advance()
		return &IdentExpr{Name: "this", Tok: tok}, nil
	case TokIdent:
		p.advance()
		return &IdentExpr{Name: tok.Lexeme, Tok: tok}, nil
	case TokLParen:
		p.advance()
		e, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(TokRParen, "')'"); err != nil {
			return nil, err
		}
		return e, nil
	case TokLBrace:
		p.advance()
		var elems []Expr
		for p.peek().Kind != TokRBrace && p.peek().Kind != TokEOF {
			el, err := p.parseExpr()
			if err != nil {
				return nil, err
			}
			elems = append(elems, el)
			if !p.match(TokComma) {
				break
			}
		}
		if _, err := p.expect(TokRBrace, "'}'"); err != nil {
			return nil, err
		}
		return &ArrayLitExpr{Elems: elems, Tok: tok}, nil
	}
	return nil, p.errAt(tok, "expected expression")
}
