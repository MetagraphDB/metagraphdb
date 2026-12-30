package metadb

import (
	"context"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"
	"metagraph-db/lib/config"
	"metagraph-db/service/metadb/pb"
)

const repeatedMerge = "WRITE FOR r IN $rows { MERGE NODE KEY code=r.keyval AS n; }"

func mergeKeys(n int) *pb.QueryRowBatch {
	b := &pb.QueryRowBatch{Columns: []*pb.QueryInputColumn{{Name: "keyval", Type: pb.QueryInputType_QUERY_INPUT_TYPE_INT64}}}
	for i := 1; i <= n; i++ {
		b.Rows = append(b.Rows, &pb.QueryInputRow{Values: []*pb.QueryInputValue{{Value: &pb.QueryInputValue_IntegerValue{IntegerValue: int64(i)}}}})
	}
	return b
}

func TestMergeLookupBatch(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			n := 1024
			if layout == "blocks" {
				n = 4096
			}
			mc, sc := replicationFixture(t, layout)
			mc.Query.WorkBudget = 1_000_000
			master, slave := matrixDB(t, mc), matrixDB(t, sc)
			c := newQueryTestClient(t, &MetaDBService{Mdb: master})
			b := mergeKeys(n)
			matrixQuery(t, c, repeatedMerge, b, codes.OK)
			deliverPosition(t, master.Replication(), slave.Replication())
			matrixQuery(t, c, repeatedMerge, b, codes.OK)
			matrixQuery(t, c, "WRITE { MERGE NODE KEY code=1 AS a; MERGE NODE KEY code=1 AS b SET flag=true; RETURN a._id AS x,b._id AS y }", nil, codes.OK)
			deliverPosition(t, master.Replication(), slave.Replication())
			for _, db := range []*MetaDBService{{Mdb: master}, {Mdb: slave}} {
				client := newQueryTestClient(t, db)
				rows := matrixQuery(t, client, "FROM NODE AS n RETURN COUNT(*) AS total,COUNT(DISTINCT n.code) AS keys,COUNT(n.flag) AS flags", nil, codes.OK)
				if len(rows) != 1 || rows[0].Values[0].GetInteger() != int64(n) || rows[0].Values[1].GetInteger() != int64(n) || rows[0].Values[2].GetInteger() != 1 {
					t.Fatalf("batch result %v", rows)
				}
			}
		})
	}
}

func TestMergeLookupSemantics(t *testing.T) {
	for _, limit := range []int{1, 1 << 20} {
		db := matrixDB(t, &config.Config{System: config.SystemConfig{MachineID: 1, PebbleDir: t.TempDir(), PebbleLayout: "keys"}, Query: config.QueryLimits{SortMaxBytes: limit}})
		c := newQueryTestClient(t, &MetaDBService{Mdb: db})
		run := func(q string) []*pb.QueryRow { t.Helper(); return matrixQuery(t, c, q, nil, codes.OK) }
		rows := run("WRITE { MERGE NODE KEY code=1 AS a; MERGE NODE KEY code='1' AS b; MERGE NODE KEY code=1 AS again; RETURN a._id AS x,b._id AS y,again._id AS z }")
		ids := rows[0].Values
		if ids[0].GetGraphIdText() != ids[2].GetGraphIdText() || ids[0].GetGraphIdText() == ids[1].GetGraphIdText() {
			t.Fatalf("wrong typed ids %v", ids)
		}
		run("WRITE { LET a=NODE('node-1:1'); LET b=NODE('node-2:1'); MERGE EDGE FROM a TO b KEY label='k' AS f; MERGE EDGE FROM a TO b KEY label='k' AS g; MERGE EDGE FROM b TO a KEY label='k' AS h; }")
		if edges := run("FROM EDGE AS e RETURN e._id"); len(edges) != 2 {
			t.Fatalf("edge endpoints %v", edges)
		}
		run("WRITE { CREATE NODE AS d SET code=1; }")
		matrixQuery(t, c, "WRITE { MERGE NODE KEY code=3 AS x; MERGE NODE KEY code=1 AS y; }", nil, codes.FailedPrecondition)
		if rows := run("FROM NODE AS n WHERE n.code=3 RETURN n._id"); len(rows) != 0 {
			t.Fatalf("ambiguous match left a partial write %v", rows)
		}
		// Updating the key in a separate step invalidates the homogeneity proof.
		run("WRITE { MERGE NODE KEY code=5 AS x; UPDATE x SET code=6; MERGE NODE KEY code=5 AS y; }")
		if rows := run("FROM NODE AS n WHERE n.code=5 RETURN n._id"); len(rows) != 1 {
			t.Fatalf("key mutation %v", rows)
		}
	}
}

func TestMergeLookupConcurrent(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	c := newQueryTestClient(t, &MetaDBService{Mdb: db})
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b := mergeKeys(64)
			<-start
			_, err := c.Query(context.Background(), &pb.QueryRequest{Text: repeatedMerge, TypedParameters: map[string]*pb.QueryParameter{"rows": {Value: &pb.QueryParameter_RowBatch{RowBatch: b}}}})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	close(start)
	wg.Wait()
	if rows := matrixQuery(t, c, "FROM NODE AS n RETURN n._id", nil, codes.OK); len(rows) != 64 {
		t.Fatalf("concurrent duplicate, got %d rows", len(rows))
	}
}
