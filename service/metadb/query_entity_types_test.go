package metadb

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"metagraph-db/lib/config"
	"metagraph-db/service/metadb/pb"
)

type entityTypeQueries struct {
	t      *testing.T
	client pb.MetagraphDBClient
}

func (q entityTypeQueries) run(text string) []*pb.QueryRow {
	q.t.Helper()
	return scalarQuery(q.t, q.client, text, nil)
}

func (q entityTypeQueries) reject(text string, code codes.Code) {
	q.t.Helper()
	_, err := q.client.Query(context.Background(), &pb.QueryRequest{Text: text})
	if status.Code(err) != code {
		q.t.Fatalf("%s: want %v, got %v", text, code, err)
	}
}

func (q entityTypeQueries) ids(text string, want ...string) {
	q.t.Helper()
	var got []string
	for _, row := range q.run(text) {
		got = append(got, row.Values[0].GetGraphIdText())
	}
	if !slices.Equal(got, want) {
		q.t.Errorf("%s: want %v, got %v", text, want, got)
	}
}

func (q entityTypeQueries) names(text string, want ...string) {
	q.t.Helper()
	rows := q.run(text)
	if len(rows) != 1 || rows[0].Values[0].GetList() == nil {
		q.t.Fatalf("%s: expected one list, got %v", text, rows)
	}
	var got []string
	for _, name := range rows[0].Values[0].GetList().Values {
		got = append(got, name.GetStringValue())
	}
	if !slices.Equal(got, want) {
		q.t.Errorf("%s: want %v, got %v", text, want, got)
	}
}

const explicitOrder = "CREATE TYPE Order ON NODE EXPLICIT (price decimal NOT NULL)"

func TestQueryEntityTypes(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			conf := &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: layout, MachineID: 1}}
			db := openQueryContractDatabase(t, conf)
			q := entityTypeQueries{t, newQueryTestClient(t, &MetaDBService{Mdb: db})}
			q.run(explicitOrder)
			q.run("CREATE TYPE Customer ON NODE EXPLICIT (name string NOT NULL)")
			q.run("CREATE TYPE Ship ON EDGE EXPLICIT (weight int NOT NULL)")
			q.run("CREATE VIEW orders AS FROM TYPE(Order) AS n RETURN TYPES(n) AS labels")
			q.run(`WRITE {
				CREATE NODE OF TYPE Order AS a SET price=decimal(199);
				CREATE NODE OF TYPE Customer AS b SET name='Mira';
				CREATE NODE AS c SET price=decimal(199);
				CREATE EDGE OF TYPE Ship FROM a TO b AS e SET weight=2;
				CREATE EDGE FROM a TO b AS other SET weight=2;
			}`)
			q.names("FROM NODE('node-3:1') AS n RETURN TYPES(n)")
			q.names("FROM VIEW(orders) AS o RETURN o.labels", "ORDER")

			// A stored view must see new derived types and evaluate their filters
			// against the current data. Matching fields alone confer no explicit type.
			q.run("CREATE TYPE Large ON NODE AS n WHERE n.price > decimal(100) (price decimal NOT NULL)")
			q.run("CREATE TYPE BaseItem ON NODE AS n (note string)")
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			db = openQueryContractDatabase(t, conf)
			q.client = newQueryTestClient(t, &MetaDBService{Mdb: db})

			types := q.run("SHOW TYPES")
			if len(types) != 5 || !slices.ContainsFunc(types, func(r *pb.QueryRow) bool {
				return r.Values[1].GetStringValue() == "ORDER" && r.Values[2].GetStringValue() == explicitOrder
			}) {
				t.Fatal(types)
			}
			q.names("FROM VIEW(orders) AS o RETURN o.labels", "BASEITEM", "LARGE", "ORDER")
			q.names("FROM TYPE(order) AS n RETURN TYPES(n)", "BASEITEM", "LARGE", "ORDER")
			q.names("FROM TYPE(Ship) AS e RETURN TYPES(e)", "SHIP")
			q.ids("FROM TYPE(Large) AS n RETURN n._id ORDER BY n._id", "node-1:1", "node-3:1")
			q.ids("FROM TYPE(Order) AS n WHERE n._id='node-3:1' RETURN n._id")
			q.ids("FROM NODE AS n WHERE n IS TYPE Order RETURN n._id ORDER BY n._id", "node-1:1")
			q.ids("FROM NODE AS n WHERE n IS TYPE large AND n IS NOT TYPE Order RETURN n._id", "node-3:1")
			q.ids("FROM EDGE AS e WHERE e IS TYPE Ship RETURN e._id", "edge-1:1")
			q.ids("MATCH (n:Order) RETURN n._id", "node-1:1")
			q.ids("FROM NODE AS a MATCH (a:Order)-[e:Ship]->(b:Customer) RETURN e._id", "edge-1:1")
			q.run("WRITE { REMOVE TYPE Ship FROM EDGE('edge-1:1'); ADD TYPE Ship TO EDGE('edge-2:1'); }")
			q.ids("FROM TYPE(Ship) AS e RETURN e._id", "edge-2:1")
			q.run("WRITE { UPDATE NODE('node-1:1') SET price=decimal(10); }")
			q.names("FROM VIEW(orders) AS o RETURN o.labels", "BASEITEM", "ORDER")

			q.reject("DROP TYPE Order", codes.FailedPrecondition)
			q.run("DROP VIEW orders")
			q.run("DROP TYPE Order")
			q.run(explicitOrder)
			q.ids("FROM TYPE(Order) AS n RETURN n._id")
			q.names("FROM NODE('node-1:1') AS n RETURN TYPES(n)", "BASEITEM")
		})
	}
}

func TestQueryEntityTypeAssignments(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	q := entityTypeQueries{t, newQueryTestClient(t, &MetaDBService{Mdb: db})}
	const names = "FROM NODE('node-1:1') AS n RETURN TYPES(n)"
	q.run("WRITE { CREATE NODE AS n; }")
	q.names(names)
	q.run(explicitOrder)
	q.run("CREATE TYPE Tagged ON NODE EXPLICIT (tag string NOT NULL)")
	q.run("CREATE TYPE Sale ON NODE AS n WHERE n.kind='sale' (price decimal NOT NULL)")
	q.run("CREATE TYPE Ship ON EDGE EXPLICIT (weight int NOT NULL)")

	q.reject("WRITE { ADD TYPE Order TO NODE('node-1:1'); }", codes.FailedPrecondition)
	q.names(names)
	q.names(`WRITE {
		LET n=NODE('node-1:1');
		ADD TYPE Order TO n;
		UPDATE n SET price=decimal(19.95);
		CREATE NODE OF TYPE Tagged, Order, Sale AS a SET price=decimal(100), tag='paid', kind='sale';
		RETURN TYPES(a)
	}`, "ORDER", "SALE", "TAGGED")
	q.names(names, "ORDER")
	q.names("FROM NODE('node-2:1') AS n RETURN TYPES(n)", "ORDER", "SALE", "TAGGED")

	// Rejecting a later command must also undo changes to earlier memberships.
	q.reject(`WRITE {
		REMOVE TYPE Order FROM NODE('node-1:1');
		CREATE NODE OF TYPE Tagged AS n;
	}`, codes.FailedPrecondition)
	q.names(names, "ORDER")
	q.reject("WRITE { UPDATE NODE('node-1:1') SET price=NULL; }", codes.FailedPrecondition)
	q.run("WRITE { LET n=NODE('node-1:1'); REMOVE TYPE Order FROM n; REMOVE n.price; }")
	q.names(names)
	q.reject("WRITE { CREATE NODE OF TYPE Sale AS n SET kind='other', price=decimal(7); }", codes.FailedPrecondition)
	q.reject("WRITE { CREATE NODE OF TYPE Order AS n SET price=7; }", codes.FailedPrecondition)
	q.ids("FROM NODE AS n RETURN n._id ORDER BY n._id", "node-1:1", "node-2:1")
	q.run("DROP TYPE Order")
	q.run(explicitOrder)
	q.names("FROM NODE('node-2:1') AS n RETURN TYPES(n)", "SALE", "TAGGED")
	q.run("WRITE { ADD TYPE Order TO NODE('node-2:1'); }")
	q.names("FROM NODE('node-2:1') AS n RETURN TYPES(n)", "ORDER", "SALE", "TAGGED")

	for _, text := range []string{
		"FROM TYPE(UnknownType) AS n RETURN n",
		"FROM NODE AS n WHERE n IS TYPE UnknownType RETURN n",
		"WRITE { CREATE NODE OF TYPE Ship AS n; }",
		"WRITE { ADD TYPE Sale TO NODE('node-1:1'); }",
		"WRITE { REMOVE TYPE Sale FROM NODE('node-2:1'); }",
	} {
		q.reject(text, codes.InvalidArgument)
	}
}

func TestQueryEntityTypeResponseRollback(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	db.Config.System.QueryResultMaxBytes = 256
	q := entityTypeQueries{t, newQueryTestClient(t, &MetaDBService{Mdb: db})}
	q.run(explicitOrder)
	q.run("WRITE { CREATE NODE AS n SET price=decimal(10); }")
	q.reject("WRITE { LET n=NODE('node-1:1'); ADD TYPE Order TO n; UPDATE n SET note='"+strings.Repeat("x", 512)+"'; RETURN n }", codes.ResourceExhausted)
	q.names("FROM NODE AS n RETURN TYPES(n)")
	q.ids("FROM NODE AS n WHERE n.note IS NOT NULL RETURN n._id")
}

func TestQueryTypeMigrationBySelection(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	q := entityTypeQueries{t, newQueryTestClient(t, &MetaDBService{Mdb: db})}
	q.run("CREATE TYPE OrderType ON NODE AS n WHERE n.kind='order' (price decimal)")
	q.run(`WRITE {
		CREATE NODE AS a SET kind='order', price=decimal(42);
		CREATE NODE AS b SET kind='order';
		CREATE NODE AS other SET price=decimal(42);
		CREATE EDGE FROM a TO b AS e;
		CREATE EDGE FROM a TO b AS f;
	}`)
	q.run(explicitOrder)
	const migrate = "WRITE { MATCH (n:OrderType) ADD IF NOT EXISTS TYPE Order TO n; RETURN n._id }"
	q.reject(migrate, codes.FailedPrecondition)
	q.ids("FROM TYPE(Order) AS n RETURN n._id")
	q.run("WRITE { UPDATE NODE('node-2:1') SET price=decimal(10); }")
	for i := 0; i < 2; i++ {
		q.ids(migrate, "node-1:1", "node-2:1")
	}
	q.run("CREATE TYPE Rel ON EDGE EXPLICIT (weight int)")
	q.reject("WRITE { MATCH (n:Order) ADD TYPE Rel TO n; }", codes.InvalidArgument)
	q.reject("WRITE { MATCH (n:Order) REMOVE TYPE OrderType FROM n; }", codes.InvalidArgument)
	q.ids("WRITE { MATCH (n:Order)-[e]->(b) ADD TYPE Rel TO e; RETURN e._id }", "edge-1:1", "edge-2:1")
	// The same target occurs twice, but the removal must run exactly once.
	q.ids("WRITE { MATCH (a)-[e:Rel]->(b) REMOVE TYPE Order FROM b; RETURN b._id }", "node-2:1")
	q.ids("FROM TYPE(Order) AS n RETURN n._id", "node-1:1")
	q.run("WRITE { MATCH (n:OrderType) REMOVE IF EXISTS TYPE Order FROM n; }")
	q.ids("FROM TYPE(Order) AS n RETURN n._id")
}

func TestQueryTypeReplication(t *testing.T) {
	mc, sc := replicationFixture(t, "blocks")
	master, replica := matrixDB(t, mc), matrixDB(t, sc)
	writer := entityTypeQueries{t, newQueryTestClient(t, &MetaDBService{Mdb: master})}
	reader := entityTypeQueries{t, newQueryTestClient(t, &MetaDBService{Mdb: replica})}
	writer.run(explicitOrder)
	writer.run("WRITE { CREATE NODE OF TYPE Order AS n SET price=decimal(10); }")
	startReplication(t, master)
	startReplication(t, replica)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	wait := func() {
		t.Helper()
		if err := replica.Replication().Wait(ctx, master.Replication().Position().Token()); err != nil {
			t.Fatal(err)
		}
	}
	wait()
	const names = "FROM NODE AS n RETURN TYPES(n)"
	reader.names(names, "ORDER")
	writer.run("CREATE TYPE Small ON NODE AS n WHERE n.price < decimal(20) (price decimal)")
	writer.run("WRITE { REMOVE TYPE Order FROM NODE('node-1:1'); }")
	wait()
	reader.names(names, "SMALL")
	writer.run("WRITE { ADD TYPE Order TO NODE('node-1:1'); }")
	wait()
	reader.names(names, "ORDER", "SMALL")
}
