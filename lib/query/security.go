package query

import (
	"errors"
	"strings"
)

// SecurityTokens uses the MDB lexer so comments and quoted values are
// interpreted identically in DCL and ordinary queries.
func SecurityTokens(text string) ([]string, bool, error) {
	l := lexer{text: text}
	a, b := l.next(), l.next()
	if a.kind != tokenWord {
		return nil, false, nil
	}
	first, second := strings.ToUpper(a.text), strings.ToUpper(b.text)
	switch first {
	case "SHOW":
		switch second {
		case "USERS", "ROLES", "GRANTS", "DOMAINS", "AVAILABLE", "EXPOSURES", "INCOMING", "CURRENT", "EFFECTIVE", "POLICIES":
		default:
			return nil, false, nil
		}
	case "CREATE", "ALTER", "DROP":
		switch second {
		case "USER", "SERVICE", "ROLE", "DOMAIN", "POLICY":
		default:
			return nil, false, nil
		}
	case "EXPLAIN":
		if second != "ACCESS" {
			return nil, false, nil
		}
	case "LOGIN", "LOGOUT", "GRANT", "REVOKE", "EXPOSE", "UNEXPOSE":
	default:
		return nil, false, nil
	}
	l.pos = 0
	var out []string
	bad := errors.New("invalid access control statement")
	for {
		t := l.next()
		switch t.kind {
		case tokenEOF:
			return out, true, nil
		case tokenSemicolon:
			if l.next().kind != tokenEOF {
				return nil, true, bad
			}
			return out, true, nil
		case tokenString:
			out = append(out, "'"+t.text)
		case tokenParameter:
			out = append(out, "$"+t.text)
		case tokenWord:
			out = append(out, t.text)
		case tokenComma, tokenDot, tokenOpen, tokenClose:
			out = append(out, text[t.pos:l.pos])
		default:
			return nil, true, bad
		}
	}
}
