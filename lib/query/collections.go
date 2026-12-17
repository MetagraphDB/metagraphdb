package query

import (
	"slices"
	"sort"
)

func (e *Expr) Keys() []string { return slices.Clone(e.keys) }
func (e *Expr) Args() []*Expr  { return slices.Clone(e.args) }

func (p *compiler) collection(depth int) (*Expr, error) {
	start := p.current
	end, typ := tokenBracketClose, TYPE_LIST
	if start.kind == tokenBraceOpen {
		end, typ = tokenBraceClose, TYPE_PROPERTIES
	}
	out := &Expr{kind: OP_COLLECTION, typ: typ, pos: start.pos}
	p.advance()
	seen := make(map[string]bool)
	if p.current.kind != end {
		for {
			if len(out.args) >= p.limits.ReadMaxIDs {
				return nil, writeLimit(start, "слишком много элементов коллекции")
			}
			if typ == TYPE_PROPERTIES {
				key := p.current
				if key.kind != tokenWord && key.kind != tokenString || seen[key.text] {
					return nil, problem(key, "ожидается уникальное имя поля словаря")
				}
				seen[key.text] = true
				out.keys = append(out.keys, key.text)
				p.advance()
				if err := p.require(tokenColon, "ожидается : после имени поля"); err != nil {
					return nil, err
				}
			}
			arg, err := p.binary(depth+1, 1, false, true)
			if err != nil {
				return nil, err
			}
			if arg.typ == TYPE_MEMBERS || arg.typ == TYPE_OCCURRENCES || arg.typ == TYPE_ENTITIES {
				return nil, problem(start, "поток нельзя поместить в коллекцию")
			}
			out.args = append(out.args, arg)
			if p.current.kind != tokenComma {
				break
			}
			p.advance()
		}
	}
	return out, p.require(end, "ожидается конец коллекции")
}

func (p *compiler) listParam(tok token) (*Expr, error) {
	p.advance()
	out := &Expr{kind: OP_COLLECTION, typ: TYPE_LIST, pos: tok.pos, name: tok.text}
	values := p.inputs.Lists[tok.text]
	if m := p.inputs.Maps[tok.text]; m != nil {
		out.typ = TYPE_PROPERTIES
		for k := range m {
			out.keys = append(out.keys, k)
		}
		sort.Strings(out.keys)
		values = make([]InputValue, len(m))
		for i, k := range out.keys {
			values[i] = m[k]
		}
	}
	if len(values) > p.limits.ReadMaxIDs {
		return nil, writeLimit(tok, "слишком много элементов коллекции")
	}
	for _, v := range values {
		if !validInput(v) {
			return nil, problem(tok, "некорректное значение в коллекции")
		}
		out.args = append(out.args, &Expr{kind: OP_SCALAR_VALUE, typ: v.Type, scalar: v, id: v.GraphID, pos: tok.pos})
	}
	return out, nil
}
