package compiler

import (
	"fmt"
	"strings"
	"unicode"
)

type Lexer struct {
	src  string
	file string
	pos  int
	line int
	col  int
}

func NewLexer(file, src string) *Lexer {
	return &Lexer{src: src, file: file, line: 1, col: 1}
}

func (l *Lexer) peek() byte {
	if l.pos >= len(l.src) {
		return 0
	}
	return l.src[l.pos]
}

func (l *Lexer) peekAt(offset int) byte {
	if l.pos+offset >= len(l.src) {
		return 0
	}
	return l.src[l.pos+offset]
}

func (l *Lexer) advance() byte {
	if l.pos >= len(l.src) {
		return 0
	}
	ch := l.src[l.pos]
	l.pos++
	if ch == '\n' {
		l.line++
		l.col = 1
	} else {
		l.col++
	}
	return ch
}

func (l *Lexer) skipWhitespaceAndComments() {
	for l.pos < len(l.src) {
		ch := l.peek()
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			l.advance()
			continue
		}
		if ch == '/' && l.peekAt(1) == '/' {
			for l.pos < len(l.src) && l.peek() != '\n' {
				l.advance()
			}
			continue
		}
		if ch == '/' && l.peekAt(1) == '*' {
			l.advance()
			l.advance()
			for l.pos < len(l.src) {
				if l.peek() == '*' && l.peekAt(1) == '/' {
					l.advance()
					l.advance()
					break
				}
				l.advance()
			}
			continue
		}
		break
	}
}

func (l *Lexer) Tokenize() ([]Token, error) {
	var tokens []Token
	for {
		l.skipWhitespaceAndComments()
		if l.pos >= len(l.src) {
			tokens = append(tokens, Token{Kind: TokEOF, File: l.file, Line: l.line, Col: l.col})
			return tokens, nil
		}

		startLine, startCol := l.line, l.col
		ch := l.peek()

		if isIdentStart(ch) {
			start := l.pos
			for l.pos < len(l.src) && isIdentPart(l.peek()) {
				l.advance()
			}
			lex := l.src[start:l.pos]
			kind := TokIdent
			if kw, ok := keywords[lex]; ok {
				kind = kw
			}
			tokens = append(tokens, Token{Kind: kind, Lexeme: lex, File: l.file, Line: startLine, Col: startCol})
			continue
		}

		if ch >= '0' && ch <= '9' {
			tok := l.readNumber(startLine, startCol)
			tokens = append(tokens, tok)
			continue
		}

		if ch == '"' {
			tok, err := l.readString(startLine, startCol)
			if err != nil {
				return nil, err
			}
			tokens = append(tokens, tok)
			continue
		}

		if ch == '\'' {
			tok, err := l.readChar(startLine, startCol)
			if err != nil {
				return nil, err
			}
			tokens = append(tokens, tok)
			continue
		}

		tok, err := l.readOp(startLine, startCol)
		if err != nil {
			return nil, err
		}
		tokens = append(tokens, tok)
	}
}

func (l *Lexer) readNumber(line, col int) Token {
	start := l.pos
	isFloat := false
	if l.peek() == '0' && (l.peekAt(1) == 'x' || l.peekAt(1) == 'X' || l.peekAt(1) == 'b' || l.peekAt(1) == 'B') {
		l.advance()
		l.advance()
		for l.pos < len(l.src) {
			c := l.peek()
			if (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') || c == '_' {
				l.advance()
			} else {
				break
			}
		}
	} else {
		for l.pos < len(l.src) {
			c := l.peek()
			if (c >= '0' && c <= '9') || c == '_' {
				l.advance()
			} else if c == '.' && l.peekAt(1) >= '0' && l.peekAt(1) <= '9' && !isFloat {
				isFloat = true
				l.advance()
			} else {
				break
			}
		}
		if l.peek() == 'e' || l.peek() == 'E' {
			isFloat = true
			l.advance()
			if l.peek() == '+' || l.peek() == '-' {
				l.advance()
			}
			for l.pos < len(l.src) && l.peek() >= '0' && l.peek() <= '9' {
				l.advance()
			}
		}
		if l.peek() == 'f' || l.peek() == 'F' {
			isFloat = true
			l.advance()
		} else if l.peek() == 'u' || l.peek() == 'U' || l.peek() == 'l' || l.peek() == 'L' {
			l.advance()
			if l.peek() == 'l' || l.peek() == 'L' || l.peek() == 'u' || l.peek() == 'U' {
				l.advance()
			}
		}
	}
	lex := strings.ReplaceAll(l.src[start:l.pos], "_", "")
	kind := TokInt
	if isFloat {
		kind = TokFloat
	}
	return Token{Kind: kind, Lexeme: lex, File: l.file, Line: line, Col: col}
}

func (l *Lexer) readString(line, col int) (Token, error) {
	start := l.pos
	l.advance() // "
	for l.pos < len(l.src) {
		c := l.advance()
		if c == '\\' {
			if l.pos >= len(l.src) {
				return Token{}, fmt.Errorf("%s:%d:%d: unterminated string", l.file, line, col)
			}
			l.advance()
			continue
		}
		if c == '"' {
			return Token{Kind: TokString, Lexeme: l.src[start:l.pos], File: l.file, Line: line, Col: col}, nil
		}
		if c == '\n' {
			return Token{}, fmt.Errorf("%s:%d:%d: newline in string literal", l.file, line, col)
		}
	}
	return Token{}, fmt.Errorf("%s:%d:%d: unterminated string", l.file, line, col)
}

func (l *Lexer) readChar(line, col int) (Token, error) {
	start := l.pos
	l.advance() // '
	for l.pos < len(l.src) {
		c := l.advance()
		if c == '\\' {
			if l.pos < len(l.src) {
				l.advance()
			}
			continue
		}
		if c == '\'' {
			return Token{Kind: TokChar, Lexeme: l.src[start:l.pos], File: l.file, Line: line, Col: col}, nil
		}
	}
	return Token{}, fmt.Errorf("%s:%d:%d: unterminated char literal", l.file, line, col)
}

func (l *Lexer) readOp(line, col int) (Token, error) {
	c := l.advance()
	next := l.peek()

	makeTok := func(k TokenKind, lex string) Token {
		return Token{Kind: k, Lexeme: lex, File: l.file, Line: line, Col: col}
	}

	switch c {
	case '+':
		if next == '+' {
			l.advance()
			return makeTok(TokPlusPlus, "++"), nil
		}
		if next == '=' {
			l.advance()
			return makeTok(TokPlusEq, "+="), nil
		}
		return makeTok(TokPlus, "+"), nil
	case '-':
		if next == '-' {
			l.advance()
			return makeTok(TokMinusMinus, "--"), nil
		}
		if next == '=' {
			l.advance()
			return makeTok(TokMinusEq, "-="), nil
		}
		if next == '>' {
			l.advance()
			return makeTok(TokArrow, "->"), nil
		}
		return makeTok(TokMinus, "-"), nil
	case '*':
		if next == '=' {
			l.advance()
			return makeTok(TokStarEq, "*="), nil
		}
		return makeTok(TokStar, "*"), nil
	case '/':
		if next == '=' {
			l.advance()
			return makeTok(TokSlashEq, "/="), nil
		}
		return makeTok(TokSlash, "/"), nil
	case '%':
		if next == '=' {
			l.advance()
			return makeTok(TokPercentEq, "%="), nil
		}
		return makeTok(TokPercent, "%"), nil
	case '&':
		if next == '&' {
			l.advance()
			return makeTok(TokAnd, "&&"), nil
		}
		if next == '=' {
			l.advance()
			return makeTok(TokAmpEq, "&="), nil
		}
		return makeTok(TokAmp, "&"), nil
	case '|':
		if next == '|' {
			l.advance()
			return makeTok(TokOr, "||"), nil
		}
		if next == '=' {
			l.advance()
			return makeTok(TokPipeEq, "|="), nil
		}
		return makeTok(TokPipe, "|"), nil
	case '^':
		if next == '=' {
			l.advance()
			return makeTok(TokCaretEq, "^="), nil
		}
		return makeTok(TokCaret, "^"), nil
	case '~':
		return makeTok(TokTilde, "~"), nil
	case '!':
		if next == '=' {
			l.advance()
			return makeTok(TokNeq, "!="), nil
		}
		return makeTok(TokBang, "!"), nil
	case '=':
		if next == '=' {
			l.advance()
			return makeTok(TokEq, "=="), nil
		}
		return makeTok(TokAssign, "="), nil
	case '<':
		if next == '<' {
			l.advance()
			return makeTok(TokShl, "<<"), nil
		}
		if next == '=' {
			l.advance()
			return makeTok(TokLte, "<="), nil
		}
		return makeTok(TokLt, "<"), nil
	case '>':
		if next == '>' {
			l.advance()
			return makeTok(TokShr, ">>"), nil
		}
		if next == '=' {
			l.advance()
			return makeTok(TokGte, ">="), nil
		}
		return makeTok(TokGt, ">"), nil
	case '.':
		if next == '.' {
			l.advance()
			if l.peek() == '.' {
				l.advance()
				return makeTok(TokEllipsis, "..."), nil
			}
			return makeTok(TokDotDot, ".."), nil
		}
		return makeTok(TokDot, "."), nil
	case ',':
		return makeTok(TokComma, ","), nil
	case ';':
		return makeTok(TokSemi, ";"), nil
	case ':':
		return makeTok(TokColon, ":"), nil
	case '?':
		return makeTok(TokQuestion, "?"), nil
	case '(':
		return makeTok(TokLParen, "("), nil
	case ')':
		return makeTok(TokRParen, ")"), nil
	case '[':
		return makeTok(TokLBracket, "["), nil
	case ']':
		return makeTok(TokRBracket, "]"), nil
	case '{':
		return makeTok(TokLBrace, "{"), nil
	case '}':
		return makeTok(TokRBrace, "}"), nil
	}

	if unicode.IsPrint(rune(c)) {
		return Token{}, fmt.Errorf("%s:%d:%d: unexpected character %q", l.file, line, col, c)
	}
	return Token{}, fmt.Errorf("%s:%d:%d: unexpected byte 0x%02x", l.file, line, col, c)
}

func isIdentStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}
