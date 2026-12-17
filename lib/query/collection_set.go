package query

import "strconv"

// Keep ordinary comparisons scalar. A fragment is shorthand for the
// GraphIDs of its members only in a set predicate.
func (p *compiler) setLeftAllowed(left *Expr) bool {
	if !setOperand(left.typ) {
		return false
	}
	look := *p
	if look.word("NOT") {
		look.advance()
	}
	return look.word("CONTAINS") || look.word("TRANSITIVELY") || look.word("INTERSECTS") || look.word("SUBSET")
}

// Preserve string comparisons such as n.title CONTAINS any.title or
// n.title CONTAINS any when a binding happens to be called any.
func (p *compiler) setQuantifier(left *Expr) bool {
	if !p.word("ALL") && !p.word("ANY") && !p.word("NONE") && !p.word("EXACTLY") {
		return false
	}
	if left.typ == TYPE_STRING || p.followedBy(tokenDot) {
		return false
	}
	if _, ok := p.fixedBindings[p.current.text]; ok && (left.typ == TYPE_ATTRIBUTE_VALUE || left.typ == TYPE_NULL) {
		look := *p
		look.advance()
		if look.current.kind != tokenParameter && look.current.kind != tokenBracketOpen &&
			look.current.kind != tokenOpen && (look.current.kind != tokenWord || reserved(look.current.text) && !look.word("FRAGMENT") && !look.word("NULL")) {
			return false
		}
	}
	return true
}

func setOperand(t ValueType) bool {
	switch t {
	case TYPE_FRAGMENT, TYPE_MEMBERS, TYPE_LIST, TYPE_ATTRIBUTE_VALUE, TYPE_NULL:
		return true
	}
	return false
}

func (p *compiler) collectionSet(left *Expr, depth int, op token, name string, bound int) (*Predicate, error) {
	if !setOperand(left.typ) {
		return nil, problem(op, "для операции над множествами нужен список или фрагмент")
	}
	right, err := p.binary(depth+1, 1, false, true)
	if err != nil {
		return nil, err
	}
	if !setOperand(right.typ) {
		return nil, problem(op, "справа ожидается список или фрагмент")
	}
	if left.typ == TYPE_FRAGMENT || left.typ == TYPE_MEMBERS {
		err = memberLiteralIDs(right, op)
	} else if right.typ == TYPE_FRAGMENT || right.typ == TYPE_MEMBERS {
		err = memberLiteralIDs(left, op)
	}
	if err != nil {
		return nil, err
	}
	return &Predicate{Op: PRED_COLLECTION_SET, Left: left, Right: right, SetOp: name, SetDepth: bound}, nil
}

// Only a literal list is contextually typed. A list parameter keeps its
// declared wire types. In particular, IDs in a list parameter use graph_id.
func memberLiteralIDs(list *Expr, op token) error {
	if list.kind != OP_COLLECTION || list.name != "" {
		return nil
	}
	for i, item := range list.args {
		id, err := graphIDComparisonValue(item, op)
		if err != nil {
			return err
		}
		switch id.typ {
		case TYPE_GRAPH_ID, TYPE_NODE, TYPE_EDGE, TYPE_MEMBER, TYPE_ENTITY, TYPE_NULL, TYPE_ATTRIBUTE_VALUE:
			list.args[i] = id
		default:
			return problem(op, "для сравнения с составом фрагмента требуются GraphID или участники")
		}
	}
	return nil
}

func (p *Predicate) describeCollectionSet(logical bool) string {
	mode := ""
	if p.SetDepth != 0 {
		mode = " TRANSITIVELY"
		if p.SetDepth > 0 {
			mode += " MAX DEPTH " + strconv.Itoa(p.SetDepth)
		}
	}
	return p.Left.describe(logical) + mode + " " + p.SetOp + " " + p.Right.describe(logical)
}
