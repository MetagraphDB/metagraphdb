package query

import "metagraph-db/lib/db/graphid"

func (p *compiler) parameter(tok token) (*Expr, error) {
	packed, hasPacked := p.params[tok.text]
	text, hasText := p.textIDs[tok.text]
	if hasPacked && hasText {
		return nil, problem(tok, "параметр задан в двух форматах")
	}
	var id graphid.GraphID
	var err error
	switch {
	case hasText:
		id, err = graphid.Parse(text)
	case hasPacked:
		id, err = graphid.Unmarshall(packed)
		if err == nil && (id.Marshall() != packed || graphid.EntityTypeToString[id.EntityType] == "") {
			err = graphid.ErrGIDParsing_IncorrectEntityType
		}
	default:
		return nil, problem(tok, "не задан параметр")
	}
	if err != nil {
		return nil, problem(tok, "параметр должен содержать канонический GraphID")
	}
	return &Expr{kind: OP_PARAMETER, typ: TYPE_GRAPH_ID, id: id, name: tok.text, pos: tok.pos}, nil
}

func requireIDType(name token, arg *Expr, entityType graphid.EntityType, valueType ValueType, message string) error {
	switch arg.kind {
	case OP_PARAMETER, OP_ID_LITERAL:
		if arg.id.EntityType != entityType {
			return problem(token{pos: arg.pos}, message)
		}
	case OP_FIELD_ID:
		if arg.input.typ != valueType {
			return problem(name, message)
		}
	}
	return nil
}
