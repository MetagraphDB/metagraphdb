package queryexec

import "metagraph-db/lib/query"

func (e *execution) collection(expr *query.Expr, binding bindings) (value, error) {
	out := value{Cell: Cell{Type: expr.Type()}}
	keys := expr.Keys()
	if expr.Type() == query.TYPE_PROPERTIES {
		out.Properties = &Properties{Values: make(map[string]Cell, len(keys))}
	} else {
		out.List = make([]Cell, 0, expr.ArgCount())
	}
	used := 0
	for i := 0; i < expr.ArgCount(); i++ {
		arg := expr.Arg(i)
		if err := e.charge(); err != nil {
			return value{}, err
		}
		c, err := e.projectCell(&query.Plan{}, arg, binding)
		if err != nil {
			return value{}, err
		}
		size := 4 + c.payloadBytes()
		if c.Path != nil {
			size += 10 * (len(c.Path.Nodes) + len(c.Path.Edges))
		}
		if out.Properties != nil {
			size += len(keys[i])
		}
		if size > e.resultLimit()-used {
			return value{}, &BudgetError{Reason: "response_projection_bytes", Operator: "collection", Limit: e.resultLimit(), Used: used, Requested: size, Work: e.work}
		}
		used += size
		if out.Properties != nil {
			out.Properties.Values[keys[i]] = keepCell(c)
			out.Properties.bytes = used
		} else {
			out.List = append(out.List, keepCell(c))
		}
	}
	return out, nil
}
