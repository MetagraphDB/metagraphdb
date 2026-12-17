package metadb

import (
	"context"
	"slices"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"metagraph-db/lib/config"
	"metagraph-db/service/metadb/pb"
)

func TestQueryFragmentPattern(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db := openQueryContractDatabase(t, &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: layout, MachineID: 1}})
			client := newQueryTestClient(t, &MetaDBService{Mdb: db})
			scalarQuery(t, client, `WRITE {
              CREATE NODE AS a SET kind='API';
              CREATE NODE AS b SET kind='DB';
              CREATE NODE AS root;
              CREATE NODE AS pairOwner;
              CREATE NODE AS partial;
              CREATE NODE AS outside;
              CREATE NODE AS emptyOwner;
              CREATE EDGE FROM a TO b AS e SET active=true;
              CREATE EDGE FROM outside TO b AS other;
              CREATE FRAGMENT FOR root AS f;
              CREATE FRAGMENT FOR pairOwner AS g;
              CREATE FRAGMENT FOR a AS h;
              CREATE FRAGMENT FOR partial AS j;
              CREATE FRAGMENT FOR outside AS k;
              CREATE FRAGMENT FOR emptyOwner AS v;
              ADD a TO f; ADD b TO f; ADD e TO f; ADD other TO f;
              ADD a TO g; ADD b TO g;
              ADD e TO h; ADD pairOwner TO h;
              ADD a TO j; ADD e TO j;
              ADD b TO k; ADD e TO k;
              RETURN f
            }`, nil)
			const (
				all     = "FROM FRAGMENT AS f WHERE "
				body    = "(a {kind:'API'})-[e {active:true}]->(b {kind:'DB'})"
				q       = "f CONTAINS PATTERN { " + body + " }"
				project = " RETURN f._id ORDER BY f._id"
				one     = "fragment-1:1"
				two     = "fragment-2:1"
				three   = "fragment-3:1"
				four    = "fragment-4:1"
				five    = "fragment-5:1"
				six     = "fragment-6:1"
			)
			for _, tc := range []struct {
				query string
				want  []string
			}{
				{all + q + project, []string{one}},
				{all + "f CONTAINS PATTERN { (a)-->(b) WHERE b._id IN (FROM NODE AS n WHERE n.kind='DB' RETURN n._id) }" + project, []string{one}},
				{all + "EXISTS { FROM NODE AS n WHERE n.kind='API' AND f CONTAINS PATTERN { (n)-->(x) } RETURN n._id }" + project, []string{one}},
				{"FROM NODE AS n CALL { FROM FRAGMENT AS f WHERE f CONTAINS PATTERN { (x)-->(y) WHERE x._id=n._id } RETURN f._id AS fid } RETURN n._id", []string{"node-1:1"}},
				{all + "f CONTAINS PATTERN { (a) WHERE COUNT { MATCH (a)-->(b) } > 0 }" + project, []string{one}},
				{all + "EXISTS { IN FRAGMENT f { MATCH " + body + " } }" + project, []string{one}},
				{all + "f NOT CONTAINS PATTERN { (a)-->(b) }" + project, []string{two, three, four, five, six}},
				{all + "f CONTAINS PATTERN { MATCH (b)<-[e]-(a) WHERE a.kind='API' AND e.active=true }" + project, []string{one}},
				{all + "f CONTAINS PATTERN { (a {kind:'DB'}) }" + project, []string{one, two, five}},
				{all + "f CONTAINS PATTERN { (a)-->(b), (b)<-[e]-(a) WHERE a._id<>b._id }" + project, []string{one}},
				{all + "f CONTAINS PATTERN { (a)-->(b) WHERE b.kind='API' }" + project, nil},
				{all + "f TRANSITIVELY MAX DEPTH 1 CONTAINS PATTERN { " + body + " }" + project, []string{one}},
				{all + "EXISTS { IN FRAGMENT f TRANSITIVELY MAX DEPTH 2 { MATCH " + body + " } }" + project, []string{one, two, three}},
				{all + "f TRANSITIVELY CONTAINS PATTERN { " + body + " }" + project, []string{one, two, three, four}},
				{all + "f TRANSITIVELY CONTAINS PATTERN { (a)-->(b)-->(c) }" + project, nil},
				{"FROM NODE AS a WHERE EXISTS { IN FRAGMENT('fragment-1:1') { MATCH (a)-->(b) } } RETURN a._id", []string{"node-1:1"}},
				{"FROM NODE('node-6:1') AS c WHERE FRAGMENT('fragment-1:1') CONTAINS PATTERN { (a)-->(b), (c)-->(b) } RETURN c._id", nil},
				{"FROM NODE AS a WHERE FRAGMENT('fragment-1:1') CONTAINS PATTERN { (a) WHERE a.kind='API' } RETURN a._id", []string{"node-1:1"}},
				{"FROM FRAGMENT AS f MATCH MEMBER NODE a IN FRAGMENT f WHERE f CONTAINS PATTERN { (a)-->(b) WHERE EXISTS { MATCH MEMBER NODE m IN FRAGMENT f WHERE m._id=b._id } } RETURN f._id", []string{one}},
				{"FROM FRAGMENT('fragment-1:1') AS f WHERE NOT EXISTS { IN FRAGMENT('fragment-99:1') { MATCH (a) } } RETURN f._id", []string{one}},
				{"FROM FRAGMENT('fragment-1:1') AS f WHERE NOT FRAGMENT('fragment-99:1') CONTAINS PATTERN { (a) } RETURN f._id", nil},
			} {
				rows := scalarQuery(t, client, tc.query, nil)
				var got []string
				for _, r := range rows {
					got = append(got, r.Values[0].GetGraphIdText())
				}
				if !slices.Equal(got, tc.want) {
					t.Errorf("%s: got %v, want %v", tc.query, got, tc.want)
				}
			}
			for _, bad := range []string{
				all + "f CONTAINS PATTERN { (f)-->(b) }" + project,
				all + "f CONTAINS PATTERN { (a)-->(b) } RETURN a._id",
				all + "f CONTAINS PATTERN { (a {kind:'x',kind:'y'}) }" + project,
				all + "f TRANSITIVELY MAX DEPTH 0 CONTAINS PATTERN { (n) }" + project,
				all + "f CONTAINS PATTERN { (a)-->(b), (c)-->(b) }" + project,
				all + "EXISTS { IN FRAGMENT f { (a) } }" + project,
				all + "COUNT { IN FRAGMENT f { MATCH (a) } } > 0" + project,
				"FROM NODE AS n WHERE n CONTAINS PATTERN { (a)-->(b) } RETURN n",
			} {
				if _, err := client.Query(context.Background(), &pb.QueryRequest{Text: bad}); status.Code(err) != codes.InvalidArgument {
					t.Errorf("%s: %v", bad, err)
				}
			}
			db.Config.Query.SortMaxBytes = 1
			_, err := client.Query(context.Background(), &pb.QueryRequest{Text: all + "f TRANSITIVELY CONTAINS PATTERN { " + body + " } RETURN f._id"})
			if status.Code(err) != codes.ResourceExhausted {
				t.Errorf("transitive memory limit: %v", err)
			}
			db.Config.Query.SortMaxBytes = 0
			db.Config.Query.WorkBudget = 2
			_, err = client.Query(context.Background(), &pb.QueryRequest{Text: all + q + " RETURN f._id"})
			if status.Code(err) != codes.ResourceExhausted {
				t.Errorf("work budget: %v", err)
			}
		})
	}
}

func TestQueryFragmentPatternWrite(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db := openQueryContractDatabase(t, &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: layout, MachineID: 1}})
			client := newQueryTestClient(t, &MetaDBService{Mdb: db})
			rows := scalarQuery(t, client, `WRITE {
              CREATE NODE AS a SET kind='API';
              CREATE NODE AS b SET kind='DB';
              CREATE NODE AS root;
              CREATE EDGE FROM a TO b AS e;
              CREATE FRAGMENT FOR root AS f;
              ADD a TO f; ADD b TO f;
              UPDATE root SET before=CASE WHEN f CONTAINS PATTERN { (a)-->(b) } THEN 1 ELSE 0 END;
              ADD e TO f;
              UPDATE root SET after=CASE WHEN EXISTS { IN FRAGMENT f { MATCH (x {kind:'API'})-->(y) } } THEN 1 ELSE 0 END;
              UPDATE root SET internal=CASE WHEN EXISTS { FROM NODE AS x IN FRAGMENT f { MATCH (x)-->(y) } RETURN x._id } THEN 1 ELSE 0 END;
              UPDATE root SET initialBoundary=CASE WHEN EXISTS { FROM BOUNDARY_EDGES(f) AS x RETURN x._id } THEN 1 ELSE 0 END;
              REMOVE b FROM f;
              UPDATE root SET finalBoundary=CASE WHEN EXISTS { FROM BOUNDARY_EDGES(f) AS x RETURN x._id } THEN 1 ELSE 0 END;
              UPDATE root SET removed=CASE WHEN f CONTAINS PATTERN { (x)-->(y) } THEN 1 ELSE 0 END;
              RETURN root.before,root.after,root.removed,root.internal,root.initialBoundary,root.finalBoundary
            }`, nil)
			if len(rows) != 1 {
				t.Fatal(rows)
			}
			for i, want := range []int64{0, 1, 0, 1, 0, 1} {
				if got, ok := rows[0].Values[i].Value.(*pb.QueryValue_Integer); !ok || got.Integer != want {
					t.Fatalf("column %d: %v, want %d", i, rows[0].Values[i], want)
				}
			}
		})
	}
}
