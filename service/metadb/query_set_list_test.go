package metadb

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"metagraph-db/lib/config"
	"metagraph-db/service/metadb/pb"
)

func TestWriteSetList(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			conf := &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: layout, MachineID: 1}}
			db := openQueryContractDatabase(t, conf)
			client := newQueryTestClient(t, &MetaDBService{Mdb: db})
			run := func(text string) []*pb.QueryValue {
				t.Helper()
				rows := scalarQuery(t, client, text, nil)
				if len(rows) != 1 {
					t.Fatalf("%s: %v", text, rows)
				}
				return rows[0].Values
			}
			v := run(`WRITE {
 CREATE NODE AS n SET n.qwe=10,n.foo='bar',n.self=n._id;
 CREATE NODE AS b SET b.name='Казань', b.source=n.foo;
 CREATE EDGE FROM n TO b AS e SET e.distance=820,e.duration=duration('12h'),e.src=n._id;
 UPDATE n SET n.qwe=11, n.copy=n.qwe, n.foo='new';
 RETURN n,b,e
 }`)
			n, b, e := v[0].GetNode(), v[1].GetNode(), v[2].GetEdge()
			if n.Properties.Values["self"].GetGraphIdText() != n.Id || n.Properties.Values["copy"].GetInteger() != 11 ||
				b.Properties.Values["source"].GetStringValue() != "bar" || e.FromId != n.Id || e.ToId != b.Id ||
				e.Properties.Values["src"].GetGraphIdText() != n.Id || e.Properties.Values["duration"].GetDurationValue() != "12h0m0s" {
				t.Fatal(v)
			}
			run(`WRITE {
 LET n=NODE('node-1:1');
 UPDATE n SET n.foo='first', n.qwe=12;
 REMOVE n.copy;
 UPDATE n SET foo='last', copy=n.foo;
 UPDATE EDGE('edge-1:1') SET distance=821, 'price'=decimal('1.25');
 RETURN n
 }`)
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			db = openQueryContractDatabase(t, conf)
			client = newQueryTestClient(t, &MetaDBService{Mdb: db})
			v = run("FROM NODE('node-1:1') AS n MATCH (n)-[e]->(b) RETURN n.foo,n.copy,n.qwe,e.distance,e.price,b.name")
			if v[0].GetStringValue() != "last" || v[1].GetStringValue() != "last" || v[2].GetInteger() != 12 ||
				v[3].GetInteger() != 821 || v[4].GetDecimalValue() != "1.25" || v[5].GetStringValue() != "Казань" {
				t.Fatal(v)
			}
			_, err := client.Query(context.Background(), &pb.QueryRequest{Text: `WRITE {
 LET n=NODE('node-1:1');
 CREATE NODE AS c SET c.x=1;
 CREATE EDGE FROM n TO c AS e SET e.x=2;
 UPDATE n SET n.foo='rollback', n.x=1, n.qwe='wrong type';
 }`})
			if status.Code(err) != codes.FailedPrecondition {
				t.Fatal(err)
			}
			v = run("FROM NODE('node-1:1') AS n RETURN n.foo,n.x")
			if v[0].GetStringValue() != "last" || !v[1].GetNull() {
				t.Fatal(v)
			}
			ids := recordIDs(t, db)
			if len(ids.Nodes) != 2 || len(ids.Edges) != 1 || len(ids.Attributes) != 10 {
				t.Fatal(ids)
			}
		})
	}
}

func TestWriteSetListBatch(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	batch := &pb.QueryRowBatch{Columns: []*pb.QueryInputColumn{{Name: "raw", Type: pb.QueryInputType_QUERY_INPUT_TYPE_STRING}}}
	for _, s := range []string{"21", "bad"} {
		batch.Rows = append(batch.Rows, &pb.QueryInputRow{Values: []*pb.QueryInputValue{{Value: &pb.QueryInputValue_StringValue{StringValue: s}}}})
	}
	params := map[string]*pb.QueryParameter{"rows": {Value: &pb.QueryParameter_RowBatch{RowBatch: batch}}, "flag": {Value: &pb.QueryParameter_BoolValue{BoolValue: true}}}
	const start = "WRITE FOR r IN $rows { CREATE NODE AS n SET n.raw=r.raw, n.flag=$flag, n.age="
	const end = "; RETURN n.raw,n.age,n.flag }"
	_, err := client.Query(context.Background(), &pb.QueryRequest{Text: start + "int(r.raw)" + end, TypedParameters: params})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatal(err)
	}
	if got := scalarQuery(t, client, "FROM NODE AS n RETURN n._id", nil); len(got) != 0 {
		t.Fatal(got)
	}
	got := scalarQuery(t, client, start+"nullable(int(n.raw))"+end, params)
	if len(got) != 2 || got[0].Values[1].GetInteger() != 21 || got[1].Values[0].GetStringValue() != "bad" || !got[1].Values[1].GetNull() || !got[1].Values[2].GetBoolValue() {
		t.Fatal(got)
	}
}
