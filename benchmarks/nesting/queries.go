package main

import (
	"context"
	"fmt"

	"metagraph-db/lib/db/graphid"
	"metagraph-db/service/metadb"
	"metagraph-db/service/metadb/pb"
)

type request struct {
	q     *pb.QueryRequest
	check func([]*pb.QueryRow) bool
}

func (r request) run(s *metadb.MetaDBService) error {
	res, err := s.Query(context.Background(), r.q)
	if err != nil {
		return err
	}
	if r.check != nil && !r.check(res.GetRows().GetRows()) {
		panic(fmt.Sprintf("incorrect result for %q: %d rows", r.q.Text, len(res.GetRows().GetRows())))
	}
	return nil
}
func nodeID(n int) uint64        { return gid(graphid.ENTITY_TYPE_NODE, n).Marshall() }
func edgeID(n int) uint64        { return gid(graphid.ENTITY_TYPE_EDGE, n).Marshall() }
func id(row *pb.QueryRow) uint64 { return row.Values[0].GetGraphId() }

func readQuery(kind string, i, k int, modern bool) request {
	from := fmt.Sprintf("FROM NODE('node-%d:1') AS a ", root(i))
	f := "FRAGMENT_BY_ID(a._fragment)"
	var old, newer string
	var check func([]*pb.QueryRow) bool
	switch kind {
	case "first", "wide":
		old = "MATCH MEMBER NODE n IN FRAGMENT " + f + " RETURN n._id"
		newer = "MATCH (a) >> (n) RETURN n._id"
		count := width
		if kind == "first" {
			old += " LIMIT 1"
			newer += " LIMIT 1"
			count = 1
		}
		check = func(rows []*pb.QueryRow) bool {
			if len(rows) != count {
				return false
			}
			var seen [width / 64]uint64
			for _, r := range rows {
				raw := id(r)
				j := (raw - nodeID(root(i)+1)) >> 8
				if j >= width || raw != nodeID(root(i)+1+int(j)) {
					return false
				}
				bit := uint64(1) << (j % 64)
				if seen[j/64]&bit != 0 {
					return false
				}
				seen[j/64] |= bit
			}
			return true
		}
	case "edges":
		old = "MATCH MEMBER EDGE p IN FRAGMENT " + f + " MATCH MEMBER EDGE s IN FRAGMENT FRAGMENT_BY_ID(p._fragment) RETURN s._id"
		newer = "MATCH (a) >> [p] >> [s] RETURN s._id"
		check = func(rows []*pb.QueryRow) bool {
			if len(rows) != branches {
				return false
			}
			var seen uint64
			for _, r := range rows {
				j := (id(r) - edgeID(edge(i, 1))) >> 9
				if j >= branches || id(r) != edgeID(edge(i, 2*int(j)+1)) {
					return false
				}
				seen |= 1 << j
			}
			return seen == (1<<branches)-1
		}
	case "direct", "up":
		from = fmt.Sprintf("FROM NODE('node-%d:1') AS x ", leaf(i, k))
		if kind == "direct" {
			old = "MATCH FRAGMENT f CONTAINING x DIRECTLY RETURN f._owner"
			newer = "MATCH (x) << [p] RETURN p._id"
			check = func(rows []*pb.QueryRow) bool {
				return len(rows) == 1 && (id(rows[0]) == edgeID(edge(i, 1)) || id(rows[0]) == edgeID(edge(i, 3)))
			}
		} else {
			old = "MATCH FRAGMENT f CONTAINING x TRANSITIVELY MAX DEPTH 3 WITH DEPTH AS d WHERE d=3 RETURN f._owner"
			newer = "MATCH (x) <<{1,3} (a) RETURN a._id"
			check = func(rows []*pb.QueryRow) bool { return len(rows) == 1 && id(rows[0]) == nodeID(root(i)) }
		}
	case "tree":
		old = "MATCH OCCURRENCE v IN HIERARCHY OF " + f + " MAX DEPTH 3 MATCH MEMBER NODE n IN FRAGMENT v.fragment RETURN COUNT(*) AS total"
		newer = "MATCH (a) >>{1,3} (n) RETURN COUNT(*) AS total"
		check = func(rows []*pb.QueryRow) bool { return len(rows) == 1 && rows[0].Values[0].GetInteger() == 2*width }
	default:
		panic(kind)
	}
	if modern {
		old = newer
	}
	return request{&pb.QueryRequest{Text: from + old}, check}
}

// Every writer owns one leaf, alternating a strict MOVE between two stage edges.
func moveQuery(i, k int, modern, back bool) request {
	a, b := 1, 3
	if back {
		a, b = b, a
	}
	q := fmt.Sprintf("WRITE { LET x=NODE('node-%d:1'); ", leaf(i, k))
	if modern {
		q += fmt.Sprintf("LET a=EDGE('edge-%d:1'); LET b=EDGE('edge-%d:1'); MOVE [a] >> (x) TO [b]; }", edge(i, a), edge(i, b))
	} else {
		q += fmt.Sprintf("LET a=FRAGMENT('fragment-%d:1'); LET b=FRAGMENT('fragment-%d:1'); MOVE x FROM a TO b; }", fragment(i, a+1), fragment(i, b+1))
	}
	return request{q: &pb.QueryRequest{Text: q}}
}

func verify(s *metadb.MetaDBService, i, k int, back bool) {
	for _, modern := range []bool{false, true} {
		r := readQuery("direct", i, k, modern)
		j := 1
		if back {
			j = 3
		}
		r.check = func(rows []*pb.QueryRow) bool { return len(rows) == 1 && id(rows[0]) == edgeID(edge(i, j)) }
		must(r.run(s))
		for _, offset := range []int{1, 3} {
			q := fmt.Sprintf("FROM EDGE('edge-%d:1') AS p ", edge(i, offset))
			if modern {
				q += "MATCH [p] >> (n)"
			} else {
				q += "MATCH MEMBER NODE n IN FRAGMENT FRAGMENT_BY_ID(p._fragment)"
			}
			q += " RETURN n._id"
			must((request{&pb.QueryRequest{Text: q}, func(rows []*pb.QueryRow) bool {
				hits := 0
				for _, r := range rows {
					if id(r) == nodeID(leaf(i, k)) {
						hits++
					}
				}
				return hits == 0 && offset != j || hits == 1 && offset == j
			}}).run(s))
		}
	}
}

var kinds = []string{"first", "direct", "up", "edges", "wide", "tree"}
