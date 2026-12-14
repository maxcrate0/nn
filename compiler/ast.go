package compiler

import "strings"

type TypeKind int

const (
	TypeUnknown TypeKind = iota
	TypeVoid
	TypeBool
	TypeChar
	TypeI8
	TypeI16
	TypeI32
	TypeI64
	TypeU8
	TypeU16
	TypeU32
	TypeU64
	TypeISize
	TypeUSize
	TypeF32
	TypeF64
	TypeStr
	TypeError
	TypeTask
	TypeStruct
	TypePtr
	TypeSlice
	TypeArray
	TypeVar
	TypeParam
	TypeFunc
)

type TypeRef struct {
	Kind     TypeKind
	Name     string
	Elem     *TypeRef
	ArrayLen int64
	nameTok  Token
	FnParams []*TypeRef
	FnReturn *TypeRef
}

func (t *TypeRef) IsInteger() bool {
	if t == nil {
		return false
	}
	switch t.Kind {
	case TypeI8, TypeI16, TypeI32, TypeI64, TypeU8, TypeU16, TypeU32, TypeU64, TypeISize, TypeUSize, TypeChar:
		return true
	}
	return false
}

func (t *TypeRef) IsFloat() bool {
	if t == nil {
		return false
	}
	return t.Kind == TypeF32 || t.Kind == TypeF64
}

func (t *TypeRef) IsNumeric() bool {
	return t.IsInteger() || t.IsFloat()
}

func (t *TypeRef) Equals(other *TypeRef) bool {
	if t == nil || other == nil {
		return t == other
	}
	if t.Kind != other.Kind {
		return false
	}
	switch t.Kind {
	case TypeStruct, TypeParam:
		return t.Name == other.Name
	case TypePtr, TypeSlice, TypeTask:
		return t.Elem.Equals(other.Elem)
	case TypeArray:
		return t.ArrayLen == other.ArrayLen && t.Elem.Equals(other.Elem)
	case TypeFunc:
		if len(t.FnParams) != len(other.FnParams) || !t.FnReturn.Equals(other.FnReturn) {
			return false
		}
		for i, param := range t.FnParams {
			if !param.Equals(other.FnParams[i]) {
				return false
			}
		}
	}
	return true
}

func (t *TypeRef) String() string {
	if t == nil {
		return "<nil>"
	}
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
		return "Error"
	case TypeTask:
		return "Task<" + t.Elem.String() + ">"
	case TypeStruct, TypeParam:
		return t.Name
	case TypePtr:
		return t.Elem.String() + "*"
	case TypeSlice:
		return t.Elem.String() + "[]"
	case TypeArray:
		return t.Elem.String() + "[]"
	case TypeVar:
		return "var"
	case TypeFunc:
		params := make([]string, len(t.FnParams))
		for i, param := range t.FnParams {
			params[i] = param.String()
		}
		return "fn(" + strings.Join(params, ", ") + ") -> " + t.FnReturn.String()
	}
	return "unknown"
}

type Program struct {
	Imports []string
	Module  string
	imports []sourceImport
	Links   []string
	CFiles  []string
	Externs []*ExternDecl
	Consts  []*ConstDecl
	Structs []*StructDecl
	Funcs   []*FuncDecl
}

type sourceImport struct {
	path  string
	alias Token
	tok   Token
}

type Param struct {
	Name string
	Type *TypeRef
	Tok  Token
}

type ExternDecl struct {
	Name       string
	LinkName   string // original C symbol for a scoped extern
	Public     bool
	RetType    *TypeRef
	Params     []Param
	IsVariadic bool
	Tok        Token
}

type ConstDecl struct {
	Public bool
	Name   string
	Type   *TypeRef
	Value  Expr
	Tok    Token
}

type FieldDecl struct {
	Name string
	Type *TypeRef
	Tok  Token
}

type StructDecl struct {
	Public  bool
	Name    string
	Fields  []FieldDecl
	Methods []*FuncDecl
	Tok     Token
}

type FuncDecl struct {
	Public     bool
	Name       string
	TypeParams []string
	Owner      string // non-empty if method on struct
	IsStatic   bool
	IsAsync    bool
	RetType    *TypeRef
	Params     []Param
	Body       *BlockStmt
	Tok        Token
}

type Stmt interface {
	stmtNode()
}

type BlockStmt struct {
	Stmts []Stmt
	Tok   Token
}

func (*BlockStmt) stmtNode() {}

type VarStmt struct {
	Name string
	Type *TypeRef
	Init Expr // optional
	Tok  Token
}

func (*VarStmt) stmtNode() {}

type IfStmt struct {
	Cond Expr
	Then *BlockStmt
	Else Stmt // *BlockStmt or *IfStmt or nil
	Tok  Token
}

func (*IfStmt) stmtNode() {}

type WhileStmt struct {
	Cond Expr
	Body *BlockStmt
	Tok  Token
}

func (*WhileStmt) stmtNode() {}

type ForStmt struct {
	Init Stmt
	Cond Expr
	Post Expr
	Body *BlockStmt
	Tok  Token
}

func (*ForStmt) stmtNode() {}

type ForeachStmt struct {
	VarName string
	VarType *TypeRef
	Iter    Expr
	Body    *BlockStmt
	Tok     Token
}

func (*ForeachStmt) stmtNode() {}

type ReturnStmt struct {
	Value Expr // optional
	Tok   Token
}

func (*ReturnStmt) stmtNode() {}

type DeferStmt struct {
	Body Stmt // *ExprStmt or *BlockStmt
	Tok  Token
}

func (*DeferStmt) stmtNode() {}

type BreakStmt struct {
	Tok Token
}

func (*BreakStmt) stmtNode() {}

type ContinueStmt struct {
	Tok Token
}

func (*ContinueStmt) stmtNode() {}

type ExprStmt struct {
	Expr Expr
	Tok  Token
}

func (*ExprStmt) stmtNode() {}

type TryStmt struct {
	TryBlock     *BlockStmt
	CatchVar     string // optional
	CatchVarType *TypeRef
	CatchBlock   *BlockStmt // optional
	FinallyBlock *BlockStmt // optional
	Tok          Token
}

func (*TryStmt) stmtNode() {}

type ThrowStmt struct {
	Value Expr
	Tok   Token
}

func (*ThrowStmt) stmtNode() {}

type Expr interface {
	exprNode()
	GetType() *TypeRef
	SetType(*TypeRef)
}

type BaseExpr struct {
	InferredType *TypeRef
}

func (b *BaseExpr) GetType() *TypeRef  { return b.InferredType }
func (b *BaseExpr) SetType(t *TypeRef) { b.InferredType = t }
func (*BaseExpr) exprNode()            {}

type AssignExpr struct {
	BaseExpr
	Op    TokenKind
	Left  Expr
	Right Expr
	Tok   Token
}

type BinaryExpr struct {
	BaseExpr
	Op    TokenKind
	Left  Expr
	Right Expr
	Tok   Token
}

type UnaryExpr struct {
	BaseExpr
	Op      TokenKind
	Operand Expr
	IsPost  bool
	Tok     Token
}

type TernaryExpr struct {
	BaseExpr
	Cond Expr
	Then Expr
	Else Expr
	Tok  Token
}

type CallExpr struct {
	BaseExpr
	Callee   Expr
	TypeArgs []*TypeRef
	Args     []Expr
	Tok      Token
}

type IndexExpr struct {
	BaseExpr
	Target Expr
	Index  Expr
	Tok    Token
}

type SliceExpr struct {
	BaseExpr
	Target Expr
	Start  Expr // optional
	End    Expr // optional
	Tok    Token
}

type MemberExpr struct {
	BaseExpr
	Target  Expr
	Member  string
	IsArrow bool
	Tok     Token
}

type CastExpr struct {
	BaseExpr
	TargetType *TypeRef
	Value      Expr
	Tok        Token
}

type SizeofExpr struct {
	BaseExpr
	TargetType *TypeRef
	Tok        Token
}

type IdentExpr struct {
	BaseExpr
	Name string
	Tok  Token
}

type LiteralExpr struct {
	BaseExpr
	Kind  TokenKind // TokInt, TokFloat, TokString, TokChar, TokTrue, TokFalse, TokNull
	Value string
	Tok   Token
}

type ArrayLitExpr struct {
	BaseExpr
	Elems []Expr
	Tok   Token
}

type FieldInit struct {
	Name  string
	Value Expr
}

type StructLitExpr struct {
	BaseExpr
	StructName string
	Fields     []FieldInit
	Tok        Token
}

type AwaitExpr struct {
	BaseExpr
	Operand Expr
	Tok     Token
}
