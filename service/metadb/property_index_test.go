package metadb

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/db/queryexec"
	"metagraph-db/lib/query"
	"metagraph-db/lib/storage"
	"metagraph-db/service/metadb/pb"
)

const codeRule = "CREATE CONSTRAINT prop ON NODE AS n REQUIRE n.code IS UNIQUE"

func TestPropertyIndexAtomicity(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		for _, ordered := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%t", layout, ordered), func(t *testing.T) {
				cfg := &config.Config{System: config.SystemConfig{PebbleLayout: layout, PebbleDir: t.TempDir(), MachineID: 1, PebbleEntityIDKeys: ordered}}
				db := matrixDB(t, cfg)
				c := newQueryTestClient(t, &MetaDBService{Mdb: db})
				ok := func(text string) []*pb.QueryRow { t.Helper(); return matrixQuery(t, c, text, nil, codes.OK) }
				fail := func(text string) { t.Helper(); matrixQuery(t, c, text, nil, codes.FailedPrecondition) }
				matrixQuery(t, c, repeatedMerge, mergeKeys(256), codes.OK)
				ok(codeRule)
				cfg.Query.WorkBudget = 120
				ok("WRITE { UPDATE NODE('node-2:1') SET hits=42; }")
				// Swaps are valid. Intermediate duplicates are visible to MERGE.
				fail("WRITE { UPDATE NODE('node-1:1') SET code=2; MERGE NODE KEY code=2 AS m; }")
				ok("WRITE { UPDATE NODE('node-1:1') SET code=2; UPDATE NODE('node-2:1') SET code=1; }")
				get := func(text string) string {
					t.Helper()
					rows := ok(text)
					if len(rows) != 1 {
						t.Fatalf("%s: %v", text, rows)
					}
					return rows[0].Values[0].GetGraphIdText()
				}
				const lookup = "FROM NODE AS n WHERE n.code=1 RETURN n._id"
				want := get("FROM NODE('node-2:1') AS n RETURN n._id")
				if want == "" || get(lookup) != want || get("WRITE { MERGE NODE KEY code=1 AS m; RETURN m._id }") != want {
					t.Fatal("wrong swapped owner")
				}
				if rows := ok("FROM NODE AS n WHERE n.code=1 RETURN n.hits, n.code"); len(rows) != 1 || rows[0].Values[0].GetInteger() != 42 {
					t.Fatal(rows)
				}
				if rows := ok("FROM NODE AS n WHERE n.code=1 RETURN COUNT(*) AS total"); len(rows) != 1 || rows[0].Values[0].GetInteger() != 1 {
					t.Fatal(rows)
				}
				fail("WRITE { CREATE NODE AS n SET code=2; }")
				if err := db.Close(); err != nil {
					t.Fatal(err)
				}
				db = matrixDB(t, cfg)
				c = newQueryTestClient(t, &MetaDBService{Mdb: db})
				if get(lookup) != want {
					t.Fatal("lost index on restart")
				}
				cfg.Query.WorkBudget = 0
				ok("WRITE { LET x=NODE('node-2:1'); REMOVE x.code; MERGE NODE KEY code=1 AS y; }")
				if get(lookup) == want {
					t.Fatal("stale reverse link after REMOVE")
				}
				ok("WRITE { CREATE EDGE FROM NODE('node-1:1') TO NODE('node-2:1') AS e SET code=9; }")
				ok("CREATE CONSTRAINT edgecode ON EDGE AS e REQUIRE e.code IS UNIQUE")
				ok("WRITE { LET x=NODE('node-1:1'); DELETE x; }")
				ok("WRITE { CREATE EDGE FROM NODE('node-2:1') TO NODE('node-3:1') AS e SET code=9; }")
				ok("DROP CONSTRAINT prop")
				ok("WRITE { CREATE NODE AS n SET code=1; }")
				fail(codeRule)
				if len(ok(lookup)) != 2 {
					t.Fatal("dropped index still used")
				}
			})
		}
	}
}

func TestPropertyIndexFilterAndRepair(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	c := newQueryTestClient(t, &MetaDBService{Mdb: db})
	run := func(text string, want codes.Code) { t.Helper(); matrixQuery(t, c, text, nil, want) }
	run("WRITE {CREATE NODE AS x SET code=1,active=true; CREATE NODE AS y SET code=1,active=false;}", codes.OK)
	run("CREATE CONSTRAINT activecode ON NODE AS n WHERE n.active=true REQUIRE n.code IS UNIQUE", codes.OK)
	run("WRITE {MERGE NODE KEY code=1 AS x;}", codes.FailedPrecondition)
	run("WRITE {UPDATE NODE('node-2:1') SET active=true;}", codes.FailedPrecondition)
	run("WRITE {UPDATE NODE('node-1:1') SET active=false; UPDATE NODE('node-2:1') SET active=true;}", codes.OK)
	run("WRITE {UPDATE NODE('node-1:1') SET code=2,active=true;}", codes.OK)
	for _, metered := range []bool{true, false} {
		ctx := context.Background()
		err := db.WithStorageRequest(ctx, true, func(tx *database.MetagraphDb) error {
			if metered {
				tx.GuardQueryWrite(func() error { return nil })
			}
			id := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, MachineId: 1, EntityId: 1}
			n, err := tx.Node_FetchById(id, ctx)
			if err != nil {
				return err
			}
			return tx.NewAttributeWriter(n).Set("code", entities.AttributeTypeInt, int64(1))
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.PropertyIndexStore().GetBytes([]byte(storage.PropertyIndexReady)); !errors.Is(err, storage.ErrKeyNotFound) {
			t.Fatal("stale index still marked ready", err)
		}
		run("WRITE {UPDATE NODE('node-2:1') SET hits=1;}", codes.FailedPrecondition)
		run("WRITE {UPDATE NODE('node-1:1') SET code=2;}", codes.OK)
		if _, err := db.PropertyIndexStore().GetBytes([]byte(storage.PropertyIndexReady)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPropertyIndexIndependentWrite(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	svc := &MetaDBService{Mdb: db}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	run := func(text string) error { _, err := svc.Query(ctx, &pb.QueryRequest{Text: text}); return err }
	for _, q := range []string{"WRITE { CREATE NODE AS a SET code=1,hits=0; CREATE NODE AS b SET code=2; CREATE EDGE FROM a TO b AS e; }", codeRule} {
		if err := run(q); err != nil {
			t.Fatal(err)
		}
	}
	plan, err := query.Compile("WRITE {UPDATE NODE('node-1:1') SET hits=42;}", nil)
	if err != nil {
		t.Fatal(err)
	}
	paused, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		_, err := queryexec.ExecutePlanChecked(ctx, db, plan, func(queryexec.Result) error {
			close(paused)
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		done <- err
	}()
	select {
	case <-paused:
	case err := <-done:
		t.Fatalf("writer exited early %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	err = run("WRITE {UPDATE EDGE('edge-1:1') SET val=11;}")
	close(release)
	if first := <-done; err != nil || first != nil {
		t.Fatalf("independent writers %v %v", err, first)
	}
	if err = run("WRITE {UPDATE NODE('node-2:1') SET code=1;}"); status.Code(err) != codes.FailedPrecondition {
		t.Fatal(err)
	}
}

func TestPropertyIndexReplication(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		mc, sc := replicationFixture(t, layout)
		m, s := matrixDB(t, mc), matrixDB(t, sc)
		master := newQueryTestClient(t, &MetaDBService{Mdb: m})
		matrixQuery(t, master, repeatedMerge, mergeKeys(256), codes.OK)
		if layout == "blocks" {
			deliverPosition(t, m.Replication(), s.Replication())
		}
		matrixQuery(t, master, codeRule, nil, codes.OK)
		deliverPosition(t, m.Replication(), s.Replication())
		matrixQuery(t, master, "WRITE { UPDATE NODE('node-2:1') SET code=999; }", nil, codes.OK)
		deliverPosition(t, m.Replication(), s.Replication())
		if !s.Replication().UsesPropertyIndexes() || s.Replication().Position().Token() != m.Replication().Position().Token() {
			t.Fatal("inconsistent position")
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		sc.Query.WorkBudget = 64
		s = matrixDB(t, sc)
		reader := newQueryTestClient(t, &MetaDBService{Mdb: s})
		for _, v := range []int{2, 999} {
			rows := matrixQuery(t, reader, fmt.Sprintf("FROM NODE AS n WHERE n.code=%d RETURN n._id", v), nil, codes.OK)
			if v == 2 && len(rows) != 0 || v == 999 && len(rows) != 1 {
				t.Fatal(v, rows)
			}
		}
	}
}
