package queryexec

import (
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
)

// EntityLinks contains only references established by the entity or the current
// match. Only the explicit METAGRAPH scan includes direct member IDs.
type EntityLinks struct {
	chain                           *fragmentChain
	MemberIDs                       []string
	memberBytes                     int
	From, To, Fragment, Owner       string
	MemberOf, MatchedMember, Parent string
	Depth                           int64
}

func (l *EntityLinks) minBytes() int {
	return 8 + l.memberBytes + len(l.From) + len(l.To) + len(l.Fragment) + len(l.Owner) + len(l.MemberOf) + len(l.MatchedMember) + len(l.Parent)
}

// projectCell is shared by read and write RETURN. Bindings remain lightweight
// identifiers during execution. Materialize only cells that leave the engine.
func (e *execution) projectCell(plan *query.Plan, expr *query.Expr, row bindings) (Cell, error) {
	if e.profile != nil {
		defer e.measure(profileProject)()
		e.profile[profileProject].rows++
	}
	v, err := e.scalar(expr, row)
	if err != nil || v.Null {
		return v.Cell, err
	}
	switch expr.Type() {
	case query.TYPE_NODE, query.TYPE_EDGE, query.TYPE_FRAGMENT, query.TYPE_MEMBER, query.TYPE_ENTITY, query.TYPE_OCCURRENCE:
		if plan.Write() != nil {
			// A previous DELETE (including a cascade) may have removed this
			// binding. Its _id remains usable, but the object is now NULL.
			v, err = e.seek(v.GraphID, expr.Type())
			if err != nil || v.Null {
				return v.Cell, err
			}
		}
		return e.projectEntity(plan, expr, row, v)
	default:
		return v.Cell, nil
	}
}

// Lower bound excluding cell framing and paths, which are charged by the caller.
func (c *Cell) payloadBytes() int {
	n := len(c.String)
	for i := range c.List {
		n += 4 + c.List[i].payloadBytes()
		if p := c.List[i].Path; p != nil {
			n += 10 * (len(p.Nodes) + len(p.Edges))
		}
	}
	if c.Entity != nil {
		n += c.Entity.minBytes()
	}
	if c.Properties != nil {
		n += c.Properties.bytes
	}
	return n
}

func (e *execution) projectionLink(id graphid.GraphID, name string) (string, error) {
	x, err := e.readEntityField(id, name)
	if err != nil || x.Null {
		return "", err
	}
	return x.GraphID.Text(), nil
}

// Use the same validation and work accounting as explicit field projections.
func (e *execution) projectEntity(plan *query.Plan, expr *query.Expr, row bindings, v value) (Cell, error) {
	id := v.GraphID
	// CALL, WITH and UNWIND may already carry the complete object from
	// this snapshot, including the direct membership of a subgraph item.
	if v.Entity != nil && plan.Write() == nil {
		return v.Cell, nil
	}
	if id.EntityType == graphid.ENTITY_TYPE_FRAGMENT {
		links := &EntityLinks{}
		cell := Cell{GraphID: id, Entity: links}
		var err error
		cell.Type = query.TYPE_FRAGMENT
		links.Owner, err = e.projectionLink(id, "_owner")
		if err != nil {
			return Cell{}, err
		}
		if source := plan.Source(); source != nil && source.Kind() == query.OP_SCAN_METAGRAPH && expr.Kind() == query.OP_BINDING && expr.BindingIndex() == 0 {
			limit := e.resultLimit()
			err = e.fragmentMemberBatches(id, func(kind graphid.EntityType, batch []uint64) error {
				return e.readMemberIDs(kind, batch, func(member graphid.GraphID) error {
					text := member.Text()
					size := len(text) + 2
					if size > limit-links.memberBytes {
						return &BudgetError{Reason: "response_projection_bytes", Operator: "fragment_members", Limit: limit, Used: links.memberBytes, Requested: size, Work: e.work}
					}
					links.MemberIDs = append(links.MemberIDs, text)
					links.memberBytes += size
					return nil
				})
			})
		}
		links.Depth = v.depth
		links.chain = v.chain
		if !v.parent.Undefined() {
			links.Parent = v.parent.Text()
		}
		if rows := plan.FragmentRows(); expr.Kind() == query.OP_BINDING && expr.BindingIndex() == 1 && rows != nil && rows.Kind() == query.OP_CONTAINING_DIRECT && !plan.HasStages() {
			member, err := e.scalar(rows.Input(), row)
			if err != nil {
				return Cell{}, err
			}
			links.MatchedMember = member.GraphID.Text()
		}
		return cell, err
	}
	memberOf := v.memberOf
	if memberOf.Undefined() && !plan.HasStages() && expr.Kind() == query.OP_BINDING {
		scope := plan.FragmentScope()
		if expr.Type() == query.TYPE_MEMBER {
			stream := plan.Source()
			if expr.BindingIndex() == 1 {
				stream = plan.FragmentRows()
			}
			if stream != nil && stream.Kind() == query.OP_MEMBERS {
				scope = stream.Input()
			}
		}
		if scope != nil && scope.FragmentDepth() == 0 {
			container, err := e.scalar(scope, row)
			if err != nil {
				return Cell{}, err
			}
			memberOf = container.GraphID
		}
	}
	return e.projectMemberEntity(id, memberOf)
}

func (e *execution) projectMemberEntity(id, memberOf graphid.GraphID) (Cell, error) {
	links := &EntityLinks{}
	if !memberOf.Undefined() {
		links.MemberOf = memberOf.Text()
	}
	cell := Cell{GraphID: id, Entity: links}
	var err error
	switch id.EntityType {
	case graphid.ENTITY_TYPE_EDGE:
		cell.Type = query.TYPE_EDGE
		if links.From, err = e.projectionLink(id, "_from"); err != nil {
			return Cell{}, err
		}
		if links.To, err = e.projectionLink(id, "_to"); err != nil {
			return Cell{}, err
		}
	case graphid.ENTITY_TYPE_NODE:
		cell.Type = query.TYPE_NODE
	default:
		return Cell{}, ErrData
	}
	if links.Fragment, err = e.projectionLink(id, "_fragment"); err != nil {
		return Cell{}, err
	}

	props, err := e.readProperties(id)
	cell.Properties = props.Properties
	return cell, err
}
