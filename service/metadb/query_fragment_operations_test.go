package metadb

import (
	"slices"
	"testing"

	"metagraph-db/lib/config"
	"metagraph-db/service/metadb/pb"
)

func TestQueryFragmentOperations(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db := openQueryContractDatabase(t, &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: layout, MachineID: 1}})
			client := newQueryTestClient(t, &MetaDBService{Mdb: db})
			run := func(q string) []*pb.QueryRow {
				t.Helper()
				return scalarQuery(t, client, q, nil)
			}
			run(`WRITE {
				CREATE NODE AS root;
				CREATE NODE AS a;
				CREATE NODE AS b;
				CREATE NODE AS c;
				CREATE NODE AS outside;
				CREATE EDGE FROM a TO c AS ac;
				CREATE EDGE FROM outside TO b AS ob;
				CREATE EDGE FROM a TO b AS ab;
				CREATE FRAGMENT FOR root AS f;
				CREATE FRAGMENT FOR a AS g;
				CREATE FRAGMENT FOR b AS h;
				CREATE FRAGMENT FOR c AS leaf;
				ADD a TO f;
				ADD b TO f;
				ADD ac TO f;
				ADD c TO g;
				ADD c TO h;
				ADD ob TO g;
				ADD outside TO leaf;
				RETURN f
			}`)
			const root = "FROM FRAGMENT('fragment-1:1') AS f "
			const pair = "(FRAGMENT('fragment-2:1'), FRAGMENT('fragment-3:1')) AS x RETURN x._id"
			const scope = "FROM NODE('node-2:1') AS a IN FRAGMENT('fragment-1:1') "
			const step = "{ MATCH (a)-->(b) } RETURN b._id"
			const reverse = "FROM NODE('node-5:1') AS x MATCH FRAGMENT f CONTAINING x TRANSITIVELY "
			for _, tc := range []struct {
				text string
				want []string
			}{
				{"FROM FRAGMENT AS f RETURN f._id", []string{"fragment-1:1", "fragment-2:1", "fragment-3:1", "fragment-4:1"}},
				{root + "MATCH MEMBER NODE n IN FRAGMENT f RETURN n._id", []string{"node-2:1", "node-3:1"}},
				{root + "UNWIND SUBGRAPH(f) AS m WHERE TYPEOF(m) = 'EDGE' RETURN m._id", []string{"edge-1:1"}},
				{root + "WITH SUBGRAPH(f) AS part UNWIND part AS m WHERE TYPEOF(m) = 'EDGE' RETURN m._id", []string{"edge-1:1"}},
				{root + "MATCH MEMBER EDGE e IN FRAGMENT f RETURN e._to", []string{"node-4:1"}},
				{root + "MATCH MEMBER m IN FRAGMENT f WHERE TYPEOF(m) = 'EDGE' RETURN m._id", []string{"edge-1:1"}},
				{root + "MATCH MEMBER NODE n IN FRAGMENT f MATCH (n)-->(m) RETURN m._id", []string{"node-3:1", "node-4:1"}},
				{root + "MATCH FRAGMENT n NESTED IN f MAX DEPTH 2 RETURN n._id", []string{"fragment-2:1", "fragment-3:1"}},
				{scope + step, nil},
				{scope + "TRANSITIVELY MAX DEPTH 1 " + step, nil},
				{scope + "TRANSITIVELY MAX DEPTH 2 " + step, []string{"node-4:1"}},
				{reverse + "MAX DEPTH 2 RETURN f._id", []string{"fragment-2:1", "fragment-3:1", "fragment-4:1"}},
				{"FROM MEMBER_UNION" + pair, []string{"edge-2:1", "node-4:1"}},
				{"FROM MEMBER_INTERSECTION" + pair, []string{"node-4:1"}},
				{"FROM MEMBER_DIFFERENCE" + pair, []string{"edge-2:1"}},
				{"FROM MEMBER_SYMMETRIC_DIFFERENCE" + pair, []string{"edge-2:1"}},
				{"FROM COMMON_ANCESTORS" + pair, []string{"fragment-1:1"}},
				{"FROM BOUNDARY_EDGES(FRAGMENT('fragment-1:1')) AS e RETURN e._id", []string{"edge-1:1", "edge-2:1"}},
				{"FROM OUTGOING_EDGES(FRAGMENT('fragment-1:1')) AS e RETURN e._id", []string{"edge-1:1"}},
				{"FROM INCOMING_EDGES(FRAGMENT('fragment-1:1')) AS e RETURN e._id", []string{"edge-2:1"}},
			} {
				t.Run(tc.text, func(t *testing.T) {
					var got []string
					for _, row := range scalarQuery(t, client, tc.text, nil) {
						got = append(got, row.Values[0].GetGraphIdText())
					}
					slices.Sort(got)
					if !slices.Equal(got, tc.want) {
						t.Errorf("got %v, want %v", got, tc.want)
					}
				})
			}
			x := run(root + "RETURN TYPEOF(f) AS kind, HAS_FRAGMENT_CYCLE(f) AS cycle, COUNT { MATCH MEMBER NODE n IN FRAGMENT f } AS nodes, SUBGRAPH(f) AS sub")[0].Values
			if x[0].GetStringValue() != "FRAGMENT" || x[1].GetBoolValue() || x[2].GetInteger() != 2 {
				t.Fatal(x)
			}
			var objects []string
			for _, v := range x[3].GetList().GetValues() {
				if v.GetEdge() != nil {
					objects = append(objects, v.GetEdge().GetId())
				} else {
					objects = append(objects, v.GetNode().GetId())
				}
			}
			slices.Sort(objects)
			if !slices.Equal(objects, []string{"edge-1:1", "node-2:1", "node-3:1", "node-4:1"}) {
				t.Fatal(objects)
			}
			rel := run("FROM FRAGMENT('fragment-3:1') AS h RETURN IS_SUBSET(h,FRAGMENT('fragment-2:1')) AS sub, SAME_MEMBERS(h,FRAGMENT('fragment-2:1')) AS eq, OVERLAPS(h,FRAGMENT('fragment-2:1')) AS shared")[0].Values
			if !rel[0].GetBoolValue() || rel[1].GetBoolValue() || !rel[2].GetBoolValue() {
				t.Fatal(rel)
			}
			const hierarchy = root + "MATCH OCCURRENCE v IN HIERARCHY OF f "
			if rows := run(hierarchy + "MAX DEPTH 2 WITH DEPTH AS d RETURN d"); len(rows) != 3 {
				t.Fatal(rows)
			}
			chains := run(hierarchy + "WITH DEPTH AS d WHERE d=3 RETURN FRAGMENT_CHAIN(v) AS chain")
			nestedChain := run(root + "CALL { FROM FRAGMENT('fragment-1:1') AS innerRoot MATCH OCCURRENCE v IN HIERARCHY OF innerRoot WITH DEPTH AS d WHERE d=3 RETURN v } RETURN FRAGMENT_CHAIN(v) AS chain")
			if len(nestedChain) != 2 || len(nestedChain[0].Values[0].GetList().GetValues()) != 3 {
				t.Fatal(nestedChain)
			}
			var via []string
			for _, row := range chains {
				ids := row.Values[0].GetList().GetValues()
				if len(ids) != 3 || ids[0].GetGraphIdText() != "fragment-1:1" || ids[2].GetGraphIdText() != "fragment-4:1" {
					t.Fatal(row)
				}
				via = append(via, ids[1].GetGraphIdText())
			}
			slices.Sort(via)
			if !slices.Equal(via, []string{"fragment-2:1", "fragment-3:1"}) {
				t.Fatal(via)
			}
			run("WRITE { LET f=FRAGMENT('fragment-4:1'); ADD NODE('node-1:1') TO f; RETURN f._id }")
			if !run(root + "RETURN HAS_FRAGMENT_CYCLE(f) AS cycle")[0].Values[0].GetBoolValue() {
				t.Fatal("cycle not detected")
			}
			witness := run(root + "RETURN FRAGMENT_CYCLE(f) AS cycle")[0].Values[0].GetList().GetValues()
			if len(witness) != 4 || witness[0].GetGraphIdText() != witness[3].GetGraphIdText() {
				t.Fatal(witness)
			}
			if rows := run(scope + "TRANSITIVELY " + step); len(rows) != 1 {
				t.Fatal(rows)
			}
		})
	}
}
