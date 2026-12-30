package query

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

type tokenKind uint8

const (
	tokenEOF tokenKind = iota
	tokenWord
	tokenParameter
	tokenString
	tokenOpen
	tokenClose
	tokenDot
	tokenComma
	tokenSemicolon
	tokenArrow
	tokenIncomingArrow
	tokenLeftArrow
	tokenDown
	tokenUp
	tokenBraceOpen
	tokenBraceClose
	tokenInteger
	tokenEqual
	tokenNotEqual
	tokenLess
	tokenLessEqual
	tokenGreater
	tokenGreaterEqual
	tokenPlus
	tokenStar
	tokenSlash
	tokenPercent
	tokenPipe
	tokenDash
	tokenRightArrow
	tokenBracketOpen
	tokenBracketClose
	tokenColon
	tokenInvalid
)

type token struct {
	kind tokenKind
	text string
	pos  int
}

type lexer struct {
	text string
	pos  int
}

func (l *lexer) next() token {
	for l.pos < len(l.text) {
		ch := l.text[l.pos]
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			l.pos++
			continue
		}
		if strings.HasPrefix(l.text[l.pos:], "//") {
			n := strings.IndexAny(l.text[l.pos:], "\r\n")
			if n < 0 {
				l.pos = len(l.text)
				break
			}
			l.pos += n
			continue
		}
		break
	}

	start := l.pos
	if start == len(l.text) {
		return token{kind: tokenEOF, pos: start}
	}
	ch := l.text[l.pos]
	l.pos++
	switch ch {
	case '(':
		return token{kind: tokenOpen, pos: start}
	case ')':
		return token{kind: tokenClose, pos: start}
	case '{':
		return token{kind: tokenBraceOpen, pos: start}
	case '}':
		return token{kind: tokenBraceClose, pos: start}
	case '=':
		return token{kind: tokenEqual, pos: start}
	case '<':
		if strings.HasPrefix(l.text[l.pos:], "<") {
			l.pos++
			return token{kind: tokenUp, pos: start}
		}
		if strings.HasPrefix(l.text[l.pos:], "--") {
			l.pos += 2
			return token{kind: tokenIncomingArrow, pos: start}
		}
		if strings.HasPrefix(l.text[l.pos:], "-") {
			l.pos++
			return token{kind: tokenLeftArrow, pos: start}
		}
		if strings.HasPrefix(l.text[l.pos:], ">") {
			l.pos++
			return token{kind: tokenNotEqual, pos: start}
		}
		if strings.HasPrefix(l.text[l.pos:], "=") {
			l.pos++
			return token{kind: tokenLessEqual, pos: start}
		}
		return token{kind: tokenLess, pos: start}
	case '>':
		if strings.HasPrefix(l.text[l.pos:], ">") {
			l.pos++
			return token{kind: tokenDown, pos: start}
		}
		if strings.HasPrefix(l.text[l.pos:], "=") {
			l.pos++
			return token{kind: tokenGreaterEqual, pos: start}
		}
		return token{kind: tokenGreater, pos: start}
	case '!':
		if strings.HasPrefix(l.text[l.pos:], "=") {
			l.pos++
			return token{kind: tokenNotEqual, pos: start}
		}
	case '[':
		return token{kind: tokenBracketOpen, pos: start}
	case ']':
		return token{kind: tokenBracketClose, pos: start}
	case ':':
		return token{kind: tokenColon, pos: start}
	case '+':
		return token{kind: tokenPlus, pos: start}
	case '*':
		return token{kind: tokenStar, pos: start}
	case '/':
		return token{kind: tokenSlash, pos: start}
	case '|':
		return token{kind: tokenPipe, pos: start}
	case '%':
		return token{kind: tokenPercent, pos: start}
	case '-':
		if strings.HasPrefix(l.text[l.pos:], "->") {
			l.pos += 2
			return token{kind: tokenArrow, pos: start}
		}
		if strings.HasPrefix(l.text[l.pos:], ">") {
			l.pos++
			return token{kind: tokenRightArrow, pos: start}
		}
		return token{kind: tokenDash, pos: start}
	case '.':
		return token{kind: tokenDot, pos: start}
	case ',':
		return token{kind: tokenComma, pos: start}
	case ';':
		return token{kind: tokenSemicolon, pos: start}
	case '\'':
		return l.quoted(start)
	case '$':
		if l.pos == len(l.text) || !isLetter(l.text[l.pos]) {
			return token{tokenInvalid, "ожидается имя параметра после $", start}
		}
		return token{tokenParameter, l.name(), start}
	}
	if isLetter(ch) {
		l.pos = start
		return token{tokenWord, l.name(), start}
	}
	if isDigit(ch) {
		for l.pos < len(l.text) && isDigit(l.text[l.pos]) {
			l.pos++
		}
		return token{tokenInteger, l.text[start:l.pos], start}
	}
	return token{tokenInvalid, "неподдерживаемый символ", start}
}

func isDigit(ch byte) bool { return ch >= '0' && ch <= '9' }

func isLetter(ch byte) bool {
	return ch == '_' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z'
}

func (l *lexer) name() string {
	start := l.pos
	for l.pos < len(l.text) {
		ch := l.text[l.pos]
		if !isLetter(ch) && !isDigit(ch) {
			break
		}
		l.pos++
	}
	return l.text[start:l.pos]
}

func (l *lexer) quoted(start int) token {
	var out strings.Builder
	for l.pos < len(l.text) {
		pos := l.pos
		ch := l.text[l.pos]
		l.pos++
		switch {
		case ch == '\'':
			return token{tokenString, out.String(), start}
		case ch == '\\':
			r, ok := l.escape()
			if !ok {
				return token{tokenInvalid, "недопустимая последовательность в строке", pos}
			}
			out.WriteRune(r)
		case ch < ' ':
			return token{tokenInvalid, "недопустимый символ в строке", pos}
		default:
			out.WriteByte(ch)
		}
	}
	return token{tokenInvalid, "незакрытая строка", start}
}

func (l *lexer) escape() (rune, bool) {
	if l.pos == len(l.text) {
		return 0, false
	}
	ch := l.text[l.pos]
	l.pos++
	switch ch {
	case '\'', '\\':
		return rune(ch), true
	case 'n':
		return '\n', true
	case 'r':
		return '\r', true
	case 't':
		return '\t', true
	case 'u':
		if len(l.text)-l.pos < 4 {
			return 0, false
		}
		value, err := strconv.ParseUint(l.text[l.pos:l.pos+4], 16, 16)
		l.pos += 4
		return rune(value), err == nil && utf8.ValidRune(rune(value))
	default:
		return 0, false
	}
}
