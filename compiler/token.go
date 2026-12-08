package compiler

type TokenKind int

const (
	TokEOF TokenKind = iota
	TokIdent
	TokInt
	TokFloat
	TokString
	TokChar

	// Keywords
	TokStruct
	TokExtern
	TokConst
	TokVar
	TokIf
	TokElse
	TokWhile
	TokFor
	TokForeach
	TokIn
	TokReturn
	TokDefer
	TokBreak
	TokContinue
	TokPublic
	TokPrivate
	TokStatic
	TokNew
	TokThis
	TokTrue
	TokFalse
	TokNull
	TokSizeof
	TokCast
	TokImport
	TokNamespace
	TokUsing
	TokTry
	TokCatch
	TokFinally
	TokThrow
	TokAsync
	TokAwait
	TokLink
	TokCFile

	// Operators & Punctuation
	TokPlus      // +
	TokMinus     // -
	TokStar      // *
	TokSlash     // /
	TokPercent   // %
	TokAmp       // &
	TokPipe      // |
	TokCaret     // ^
	TokTilde     // ~
	TokBang      // !
	TokAssign    // =
	TokLt        // <
	TokGt        // >
	TokEq        // ==
	TokNeq       // !=
	TokLte       // <=
	TokGte       // >=
	TokAnd       // &&
	TokOr        // ||
	TokShl       // <<
	TokShr       // >>
	TokPlusEq    // +=
	TokMinusEq   // -=
	TokStarEq    // *=
	TokSlashEq   // /=
	TokPercentEq // %=
	TokAmpEq     // &=
	TokPipeEq    // |=
	TokCaretEq   // ^=
	TokPlusPlus  // ++
	TokMinusMinus // --
	TokArrow     // ->
	TokDotDot    // ..
	TokEllipsis  // ...
	TokDot       // .
	TokComma     // ,
	TokSemi      // ;
	TokColon     // :
	TokQuestion  // ?
	TokLParen    // (
	TokRParen    // )
	TokLBracket  // [
	TokRBracket  // ]
	TokLBrace    // {
	TokRBrace    // }
)

var keywords = map[string]TokenKind{
	"struct":    TokStruct,
	"extern":    TokExtern,
	"const":     TokConst,
	"var":       TokVar,
	"if":        TokIf,
	"else":      TokElse,
	"while":     TokWhile,
	"for":       TokFor,
	"foreach":   TokForeach,
	"in":        TokIn,
	"return":    TokReturn,
	"defer":     TokDefer,
	"break":     TokBreak,
	"continue":  TokContinue,
	"public":    TokPublic,
	"private":   TokPrivate,
	"static":    TokStatic,
	"new":       TokNew,
	"this":      TokThis,
	"true":      TokTrue,
	"false":     TokFalse,
	"null":      TokNull,
	"sizeof":    TokSizeof,
	"cast":      TokCast,
	"import":    TokImport,
	"namespace": TokNamespace,
	"using":     TokUsing,
	"try":       TokTry,
	"catch":     TokCatch,
	"finally":   TokFinally,
	"throw":     TokThrow,
	"async":     TokAsync,
	"await":     TokAwait,
	"link":      TokLink,
	"cfile":     TokCFile,
}

type Token struct {
	Kind   TokenKind
	Lexeme string
	File   string
	Line   int
	Col    int
}
