package metadb

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"metagraph-db/lib/config"
	"metagraph-db/service/metadb/pb"
)

func TestQueryTypedPatterns(t *testing.T) {
	db := openQueryContractDatabase(t, &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: "blocks", MachineID: 1}})
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	run := func(q string) []*pb.QueryRow {
		t.Helper()
		return scalarQuery(t, client, q, nil)
	}
	run("CREATE TYPE Order ON NODE EXPLICIT (qty int NOT NULL)")
	run("CREATE TYPE Buyer ON NODE AS n WHERE n.kind='buyer' (name string NOT NULL)")
	run("CREATE TYPE Placed ON EDGE EXPLICIT (active bool NOT NULL)")
	run(`WRITE {
		CREATE NODE AS b SET kind='buyer', name='Ann';
		CREATE NODE OF TYPE Order AS o SET qty=3;
		CREATE NODE AS x SET qty=3;
		CREATE EDGE OF TYPE Placed FROM b TO o AS e SET active=true;
		CREATE EDGE FROM b TO o AS other SET active=true;
		CREATE EDGE OF TYPE Placed FROM b TO x AS extra SET active=true;
		CREATE FRAGMENT FOR x AS f;
		ADD b TO f; ADD e TO f; ADD o TO f;
	}`)
	// Neither the property-identical node x nor the parallel untyped edge
	// should be matched by an explicit type, including on optimized paths.
	const buyer, order = "node-1:1", "node-2:1"
	for _, tc := range []struct{ q, want string }{
		{"MATCH (o:Order {qty:3}) RETURN o._id", order},
		{"MATCH (o:Order {qty:4}) RETURN o._id", ""},
		{"FROM NODE AS o MATCH (o:Order) RETURN o._id", order},
		{"MATCH (b:Buyer {name:'Ann'})-[:Placed {active:true}]->(o:Order {qty:3}) RETURN o._id", order},
		{"MATCH (o:Order)<-[e:Placed]-(b:Buyer) RETURN e._id", "edge-1:1"},
		{"FROM NODE AS b MATCH (b)-->(x:Buyer) RETURN b._id", ""},
		{"FROM NODE AS b MATCH (b)-[:Placed]->(x) WHERE x IS TYPE Order RETURN x._id", order},
		{"MATCH (b:Buyer)-[:Placed]->(o:Order), (b:Order)-->(o) RETURN b._id", ""},
		{"MATCH (b:Buyer)-[:Placed]->(o:Order), (o:Order)<-[:Placed]-(b:Order) RETURN b._id", ""},
		{"FROM NODE AS b WHERE EXISTS { MATCH (b:Buyer)-[:Placed]->(o:Order) } RETURN b._id", buyer},
		{"FROM NODE AS b WHERE EXISTS { MATCH (b:Buyer) } RETURN b._id", buyer},
		{"FROM NODE AS n WITH n AS b MATCH (b:Buyer) RETURN b._id", buyer},
		{"MATCH (b:Buyer) OPTIONAL MATCH (b)-[:Placed]->(o:Buyer) WHERE o.qty=3 WITH b AS x,o AS y WHERE y IS NULL RETURN x._id", buyer},
		{"FROM FRAGMENT AS f WHERE f CONTAINS PATTERN { (b:Buyer)-[:Placed]->(o:Order) } RETURN f._id", "fragment-1:1"},
		{"FROM FRAGMENT AS f WHERE f CONTAINS PATTERN { (b:Order)-[:Placed]->(o:Order) } RETURN f._id", ""},
		{"FROM FRAGMENT AS f WHERE EXISTS { IN FRAGMENT f { MATCH (x:Order) } } RETURN f._id", "fragment-1:1"},
		{"FROM NODE AS b MATCH WALK (b:Buyer)-[:Placed]->{0,2}(o:Order) RETURN DISTINCT o._id", order},
		{"FROM NODE AS b MATCH p = ACYCLIC (b:Buyer)-[:Placed]->{1,2}(o:Order) RETURN o._id", order},
		{"FROM NODE AS b MATCH p = SHORTEST (b:Buyer)-[:Placed]->(o:Order) RETURN o._id", order},
		{"FROM NODE AS b MATCH p = SHORTEST (b:Order)-[:Placed]->(o:Order) RETURN o._id", ""},
		{"FROM NODE AS b MATCH p = ACYCLIC (b:Buyer)-[:Placed]->{0,2}(o:Buyer) RETURN o._id", buyer},
		{"FROM NODE AS b MATCH p = TRAIL (b:Buyer)-[:Placed]->{0,1}(o:Buyer {name:'other'}) RETURN o._id", ""},
		{"FROM NODE AS b MATCH WALK (b:Buyer)-->{0,0}(o:Order) RETURN DISTINCT o._id", ""},
		{"FROM NODE AS b MATCH WALK (b:Buyer)-->{0,0}(o:Buyer) RETURN DISTINCT o._id", buyer},
		{"FROM NODE AS b MATCH WALK (b:Buyer)<-[:Placed]-{0,2}(o:Order) RETURN DISTINCT o._id", ""},
	} {
		t.Run(tc.q, func(t *testing.T) {
			rows := run(tc.q)
			if tc.want == "" && len(rows) == 0 {
				return
			}
			if tc.want == "" || len(rows) != 1 || rows[0].Values[0].GetGraphIdText() != tc.want {
				t.Fatalf("got %v, want %q", rows, tc.want)
			}
		})
	}
	for _, bad := range []string{
		"MATCH (o:MissingType) RETURN o",
		"MATCH (o:Placed) RETURN o",
		"MATCH (b:Buyer)-[:Order]->(o) RETURN o",
		"MATCH (b:Buyer)-->(o:Placed) RETURN o",
		"MATCH (b:Buyer)-[e:]->(o) RETURN o",
		"MATCH (b:Buyer:Order) RETURN b",
		"WRITE { MATCH (b:Placed) DELETE b; }",
	} {
		if _, err := client.Query(context.Background(), &pb.QueryRequest{Text: bad}); status.Code(err) != codes.InvalidArgument {
			t.Errorf("%s: %v", bad, err)
		}
	}
	run("WRITE { MATCH (o:Order) UPDATE o SET qty=5; }")
	if rows := run("FROM NODE AS n WHERE n.qty=5 RETURN n._id"); len(rows) != 1 || rows[0].Values[0].GetGraphIdText() != order {
		t.Fatalf("wrong update targets: %v", rows)
	}
	run("CREATE VIEW orders AS MATCH (o:Order) RETURN o AS item")
	if rows := run("FROM VIEW(orders) AS v RETURN v.item"); len(rows) != 1 || rows[0].Values[0].GetNode().GetId() != order {
		t.Fatalf("view: %v", rows)
	}
}
