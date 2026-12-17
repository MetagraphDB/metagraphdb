package metadb

import (
	"context"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"metagraph-db/lib/config"
	"metagraph-db/service/metadb/pb"
	"testing"
)

func TestQueryCatalog(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			conf := &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: layout, MachineID: 1}}
			db := openQueryContractDatabase(t, conf)
			client := newQueryTestClient(t, &MetaDBService{Mdb: db})
			run := func(q string) []*pb.QueryRow { t.Helper(); return scalarQuery(t, client, q, nil) }
			fail := func(q string, code codes.Code) {
				t.Helper()
				if _, err := client.Query(context.Background(), &pb.QueryRequest{Text: q}); status.Code(err) != code {
					t.Fatalf("%s expected %s got %v", q, code, err)
				}
			}
			run("CREATE FUNCTION twice(x) AS x * 2")
			run("CREATE VIEW amounts AS FROM NODE AS n RETURN n.title AS label, twice(n.qty) AS quantity")
			run("WRITE { CREATE NODE AS n SET title='item',qty=twice(3); }")
			run("CREATE VIEW positive AS FROM VIEW(amounts) AS v WHERE v.quantity > 0 RETURN v.label, v.quantity")
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			db = openQueryContractDatabase(t, conf)
			client = newQueryTestClient(t, &MetaDBService{Mdb: db})
			rows := run("FROM VIEW(positive) AS x RETURN x.label,x.quantity")
			if len(rows) != 1 || rows[0].Values[0].GetStringValue() != "item" || rows[0].Values[1].GetInteger() != 12 {
				t.Fatal(rows)
			}
			if len(run("SHOW SCHEMA")) != 3 || len(run("SHOW VIEWS")) != 2 || len(run("SHOW FUNCTIONS")) != 1 || len(run("SHOW PROPERTIES NODE")) != 2 {
				t.Fatal("catalog shape")
			}
			fail("DROP FUNCTION twice", codes.FailedPrecondition)
			fail("DROP VIEW amounts", codes.FailedPrecondition)
			fail("CREATE VIEW nope AS WRITE {CREATE NODE AS n;}", codes.InvalidArgument)
			fail("CREATE FUNCTION bad(x) AS bad(x)", codes.InvalidArgument)
			run("DROP VIEW positive")
			run("DROP VIEW amounts")
			run("DROP FUNCTION twice")
			fail("FROM NODE AS n RETURN twice(n.qty) AS q", codes.InvalidArgument)
			if len(run("SHOW SCHEMA")) != 0 {
				t.Fatal("catalog not empty")
			}
		})
	}
}
