package queryexec

import "metagraph-db/lib/query"

// DELETE retains earlier slots for _id. Like a projected object, a type
// operand evaluates to NULL if that object has since been deleted.
func (e *execution) missingTypeOperand(v value) (bool, error) {
	if v.Null || e.writePlan == nil {
		return v.Null, nil
	}
	current, err := e.seek(v.GraphID, writeBinding(v.GraphID).Type)
	return current.Null, err
}

func (e *execution) entityTypeNames(expr *query.Expr, input value) (value, error) {
	if missing, err := e.missingTypeOperand(input); missing || err != nil {
		return value{Cell: Cell{Type: query.TYPE_LIST, Null: true}}, err
	}
	out := value{Cell: Cell{Type: query.TYPE_LIST}}
	used := 0
	for i := 0; i < expr.EntityTypeCount(); i++ {
		typ := expr.EntityType(i)
		ok, err := e.hasEntityType(input.GraphID, typ)
		if err != nil {
			return value{}, err
		}
		if ok {
			size := 4 + len(typ.Name)
			if size > e.resultLimit()-used {
				return value{}, &BudgetError{Reason: "response_projection_bytes", Operator: "types", Limit: e.resultLimit(), Used: used, Requested: size, Work: e.work}
			}
			used += size
			out.List = append(out.List, Cell{Type: query.TYPE_STRING, String: typ.Name})
		}
	}
	return out, nil
}
