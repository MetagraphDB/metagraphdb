package metadb

import (
	"context"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"metagraph-db/lib/config"
	"metagraph-db/service/metadb/pb"
)

func TestWriteConstraints(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			conf := &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: layout, MachineID: 1}}
			db := openQueryContractDatabase(t, conf)
			client := newQueryTestClient(t, &MetaDBService{Mdb: db})
			run := func(text string, want codes.Code) {
				t.Helper()
				_, err := client.Query(context.Background(), &pb.QueryRequest{Text: text})
				if status.Code(err) != want {
					t.Fatalf("%s: expected %s, got %v", text, want, err)
				}
			}
			const prefix = "CREATE CONSTRAINT "
			const selectOrder = " ON NODE AS n WHERE n.kind='order' REQUIRE "
			run("WRITE { CREATE NODE AS n SET kind='order'; }", codes.OK)
			run(prefix+"required"+selectOrder+"n.price IS NOT NULL", codes.FailedPrecondition)
			run("WRITE { UPDATE NODE('node-1:1') SET price=5; }", codes.OK)
			run(prefix+"required"+selectOrder+"n.price IS NOT NULL", codes.OK)
			run(prefix+"whole"+selectOrder+"n.price IS TYPE int", codes.OK)
			run(prefix+"positive"+selectOrder+"CHECK (n.price>0)", codes.OK)
			run(prefix+"order_id"+selectOrder+"n.code IS UNIQUE", codes.OK)
			run(prefix+"label ON EDGE AS e REQUIRE e.label IS NOT NULL", codes.OK)
			run("WRITE { CREATE NODE AS a; CREATE EDGE FROM a TO a AS e; }", codes.FailedPrecondition)
			run("WRITE { CREATE NODE AS a; CREATE EDGE FROM a TO a AS e SET label='loop'; }", codes.OK)
			run("WRITE { CREATE NODE AS a SET kind='order'; UPDATE a SET code=1,price=7; }", codes.OK)
			run("WRITE { CREATE NODE AS a SET kind='order',price=9,code=1; }", codes.FailedPrecondition)
			run("WRITE { CREATE NODE AS a SET kind='order',price='9'; }", codes.FailedPrecondition)
			run("WRITE { CREATE NODE AS a SET kind='order',price=NULL; }", codes.FailedPrecondition)
			run("WRITE { LET a=NODE('node-1:1'); REMOVE a.price; }", codes.FailedPrecondition)
			run("WRITE { MATCH (n) WHERE n.kind='order' UPDATE n SET price=0; }", codes.FailedPrecondition)
			run("WRITE { CREATE NODE AS a SET kind='order'; DELETE a; }", codes.OK)
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			db = openQueryContractDatabase(t, conf)
			client = newQueryTestClient(t, &MetaDBService{Mdb: db})
			run("WRITE { UPDATE NODE('node-1:1') SET price=-5; }", codes.FailedPrecondition)
			rows := scalarQuery(t, client, "FROM NODE AS n RETURN n.price ORDER BY n._id", nil)
			if len(rows) != 3 || rows[0].Values[0].GetInteger() != 5 || rows[2].Values[0].GetInteger() != 7 {
				t.Fatal(rows)
			}
			run("DROP CONSTRAINT positive", codes.OK)
			run("WRITE { UPDATE NODE('node-1:1') SET price=-5; }", codes.OK)
		})
	}
}

func TestUniqueConcurrent(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	_, err := client.Query(context.Background(), &pb.QueryRequest{Text: "CREATE CONSTRAINT tag ON NODE AS n REQUIRE n.tag IS UNIQUE"})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	results := make([]codes.Code, 2)
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, err := client.Query(context.Background(), &pb.QueryRequest{Text: "WRITE { CREATE NODE AS n SET tag='a'; }"})
			results[i] = status.Code(err)
		}(i)
	}
	close(start)
	wg.Wait()
	if results[0] == codes.FailedPrecondition {
		results[0], results[1] = results[1], results[0]
	}
	if results[0] != codes.OK || results[1] != codes.FailedPrecondition {
		t.Fatal(results)
	}
	if got := scalarQuery(t, client, "FROM NODE AS n RETURN n", nil); len(got) != 1 {
		t.Fatal(got)
	}
}

func TestNamedEntityTypes(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	run := func(text string, want codes.Code) {
		t.Helper()
		_, err := client.Query(context.Background(), &pb.QueryRequest{Text: text})
		if status.Code(err) != want {
			t.Fatalf("%s: expected %s, got %v", text, want, err)
		}
	}
	const definition = "CREATE TYPE sale ON NODE AS n WHERE n.kind='order' (price decimal NOT NULL, due date)"
	run(definition, codes.OK)
	run("CREATE TYPE shipment ON EDGE AS e (weight int NOT NULL)", codes.OK)
	run("WRITE { CREATE NODE AS n SET kind='order'; }", codes.FailedPrecondition)
	run("WRITE { CREATE NODE AS n SET kind='order',price=1; }", codes.FailedPrecondition)
	run("WRITE { CREATE NODE AS n SET kind='order',price=decimal(1),due='2025-01-01'; }", codes.FailedPrecondition)
	run("WRITE { CREATE NODE AS n SET kind='order',price=decimal(1),note='other'; CREATE NODE AS a; CREATE EDGE FROM a TO n AS e; }", codes.FailedPrecondition)
	run("WRITE { CREATE NODE AS n SET kind='order',price=decimal(1),note='other'; CREATE NODE AS a; CREATE EDGE FROM a TO n AS e SET weight=1; }", codes.OK)
	if got := scalarQuery(t, client, "SHOW TYPES", nil); len(got) != 2 {
		t.Fatal(got)
	}
	run("DROP TYPE sale", codes.OK)
	run("WRITE { CREATE NODE AS n SET kind='order'; }", codes.OK)
	run(definition, codes.FailedPrecondition)
}
