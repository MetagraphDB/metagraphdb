package metadb

import (
	"testing"

	"google.golang.org/grpc/codes"
)

const nestedEdges = `WRITE {
 CREATE NODE AS a;
 CREATE NODE AS b;
 CREATE EDGE FROM a TO b IN a AS p;
 CREATE EDGE FROM b TO a IN p AS r;
 CREATE NODE IN r AS x SET name='event';
}`

func TestNestingPermissions(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			_, a := secured(t, layout, true)
			a.run(nestedEdges)
			a.run("CREATE ROLE viewer")
			a.run("CREATE SERVICE ACCOUNT worker TOKEN '" + testKey + "'")
			a.run("GRANT viewer TO worker")
			a.run("GRANT USAGE ON DOMAIN public TO viewer")
			a.run("GRANT READ, EXPAND, REFERENCES, INCLUDE, EXCLUDE ON OWNED NODE TO viewer")
			b := a
			b.name = "worker"
			const down = "FROM NODE('node-1:1') AS a MATCH (a) >>{3} (x) RETURN x._id"
			const up = "FROM NODE('node-3:1') AS x MATCH (x) <<{3} (a) RETURN a._id"
			const add = "WRITE { LET p=EDGE('edge-1:1'); LET x=NODE('node-3:1'); ADD IF NOT EXISTS [p] >> (x); }"
			const remove = "WRITE { LET p=EDGE('edge-1:1'); LET x=NODE('node-3:1'); REMOVE IF EXISTS (x) << [p]; }"
			b.count(0, down)
			b.count(0, up)
			a.run("GRANT READ, INCLUDE ON OWNED EDGE TO viewer")
			b.count(0, down)
			b.count(0, up)
			b.call(add, codes.PermissionDenied)
			a.run("GRANT EXPAND ON OWNED EDGE TO viewer")
			b.count(1, down)
			b.count(1, up)
			b.count(1, "FROM EDGE('edge-1:1') AS p MATCH [p] >> [r] << [p] RETURN r._id")
			b.run(add)
			b.run(add)
			b.call(remove, codes.PermissionDenied)
			a.run("GRANT EXCLUDE ON OWNED EDGE TO viewer")
			b.run(remove)
			const create = "WRITE { LET b=NODE('node-2:1'); LET x=NODE('node-3:1'); ADD (b) >> (x); }"
			b.call(create, codes.PermissionDenied)
			a.run("GRANT ALTER STRUCTURE ON OWNED NODE TO viewer")
			b.run(create)
			b.count(1, "FROM NODE('node-2:1') AS b MATCH (b) >> (x) RETURN x._id")
			a.count(1, "WRITE { LET p=EDGE('edge-1:1'); CREATE NODE IN p AS n SET name='new'; MATCH [p] >> (x {name:'new'}) UPDATE x SET hits=1; RETURN x._id }")
		})
	}
}

func TestNestingReplication(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			mc, sc := replicationFixture(t, layout)
			m, s := matrixDB(t, mc), matrixDB(t, sc)
			master := newQueryTestClient(t, &MetaDBService{Mdb: m})
			reader := newQueryTestClient(t, &MetaDBService{Mdb: s})
			matrixQuery(t, master, nestedEdges, nil, codes.OK)
			deliverPosition(t, m.Replication(), s.Replication())
			check := func(q string, want int) {
				t.Helper()
				if rows := matrixQuery(t, reader, q, nil, codes.OK); len(rows) != want {
					t.Fatalf("%s: %v", q, rows)
				}
			}
			const chain = "FROM NODE('node-1:1') AS a MATCH (a) >> [p] >> [r] >> (x) RETURN x.name"
			const down = "FROM NODE('node-1:1') AS a MATCH (a) >>{3} (x) RETURN x.name"
			const moved = "FROM NODE('node-2:1') AS b MATCH (b) >>{2} (x) RETURN x.name"
			check(chain, 1)
			check(down, 1)
			check(moved, 0)
			const prefix = "WRITE { LET p=EDGE('edge-1:1'); LET r=EDGE('edge-2:1'); LET b=NODE('node-2:1'); "
			matrixQuery(t, master, prefix+"MOVE [p] >> [r] TO (b); ADD (b) >> [r]; }", nil, codes.FailedPrecondition)
			matrixQuery(t, master, prefix+"MOVE [r] << [p] TO (b); }", nil, codes.OK)
			check(chain, 1)
			check(down, 1)
			check(moved, 0)
			deliverPosition(t, m.Replication(), s.Replication())
			check(chain, 0)
			check(down, 0)
			check(moved, 1)
			check("FROM NODE('node-3:1') AS x MATCH (x) << [r] << (b) WHERE b._id='node-2:1' RETURN b._id", 1)
			check("FROM EDGE('edge-2:1') AS r MATCH [r] << [p] RETURN p._id", 0)
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			s = matrixDB(t, sc)
			reader = newQueryTestClient(t, &MetaDBService{Mdb: s})
			check(down, 0)
			check(moved, 1)
			check("FROM NODE('node-2:1') AS b MATCH (b) >> [r] >> (x) RETURN x._id", 1)
		})
	}
}

func TestNestingBatchMerge(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			mc, _ := replicationFixture(t, layout)
			c := newQueryTestClient(t, &MetaDBService{Mdb: matrixDB(t, mc)})
			matrixQuery(t, c, nestedEdges, nil, codes.OK)
			matrixQuery(t, c, codeRule, nil, codes.OK)
			for i := 0; i < 2; i++ {
				matrixQuery(t, c, "WRITE FOR r IN $rows { LET p=EDGE('edge-1:1'); MERGE NODE KEY code=r.keyval AS n; ADD IF NOT EXISTS [p] >> (n); }", mergeKeys(8), codes.OK)
			}
			matrixQuery(t, c, "WRITE { CREATE NODE IN EDGE('edge-1:1') AS n SET code=1; }", nil, codes.FailedPrecondition)
			if rows := matrixQuery(t, c, "FROM EDGE('edge-1:1') AS p MATCH [p] >> (n) RETURN n.code", nil, codes.OK); len(rows) != 8 {
				t.Fatal(rows)
			}
		})
	}
}
