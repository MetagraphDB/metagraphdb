package metadb

import (
	"bytes"
	"context"
	"fmt"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"metagraph-db/lib/config"
	"metagraph-db/service/metadb/pb"
)

func scalarQuery(t *testing.T, client pb.MetagraphDBClient, text string, params map[string]*pb.QueryParameter) []*pb.QueryRow {
	t.Helper()
	response, err := client.Query(context.Background(), &pb.QueryRequest{Text: text, TypedParameters: params, GraphIdFormat: pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_TEXT})
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return response.GetRows().Rows
}

func TestScalarRoundTrip(t *testing.T) {
	conf := &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: "blocks", MachineID: 1}}
	db := openQueryContractDatabase(t, conf)
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	create := `WRITE {
 CREATE NODE AS n;
 CREATE NODE AS other;
 CREATE EDGE FROM n TO other AS e;
 CREATE FRAGMENT FOR n AS f;
 ADD e TO f;
 UPDATE other SET ok = true;
 UPDATE e SET count = int('123');
 UPDATE e SET title = string(42);
 UPDATE e SET active = bool('true');
 UPDATE e SET score = float64(0.125);
 UPDATE e SET price = decimal(009007199254740993.0100);
 UPDATE e SET due = date('2026-01-01');
 UPDATE e SET ts = datetime('2026-01-01T02:00:00.123456789+03:00');
 UPDATE e SET ttl = duration('2h30m');
 UPDATE e SET owner = graph_id(n._id);
 UPDATE e SET data = $raw;
 UPDATE e SET memo = NULL;
 RETURN e
 }`
	raw := []byte{0, 255, 0, 128}
	rows := scalarQuery(t, client, create, map[string]*pb.QueryParameter{"raw": {Value: &pb.QueryParameter_BytesValue{BytesValue: raw}}})
	props := rows[0].Values[0].GetEdge().Properties
	v := props.Values
	if len(v) != 11 || v["count"].GetInteger() != 123 || v["title"].GetStringValue() != "42" || !v["active"].GetBoolValue() ||
		v["score"].GetFloatValue() != 0.125 || v["price"].GetDecimalValue() != "9007199254740993.01" ||
		v["due"].GetDateValue() != "2026-01-01" || v["ts"].GetDatetimeValue() != "2025-12-31T23:00:00.123456789Z" ||
		v["ttl"].GetDurationValue() != "2h30m0s" || v["owner"].GetGraphIdText() != "node-1:1" ||
		!bytes.Equal(v["data"].GetBytesValue(), raw) || !v["memo"].GetNull() {
		t.Fatal(props)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = openQueryContractDatabase(t, conf)
	client = newQueryTestClient(t, &MetaDBService{Mdb: db})
	matched := scalarQuery(t, client, "FROM NODE AS n MATCH (n)-[e]->(m {ok: bool('true')}) WHERE e.due = date('2026-01-01') RETURN int(e.title) AS value", nil)
	if len(matched) != 1 || matched[0].Values[0].GetInteger() != 42 {
		t.Fatal(matched)
	}
	for _, text := range []string{
		"FROM EDGE('edge-1:1') AS e RETURN e._properties",
		"FROM FRAGMENT('fragment-1:1') AS f MATCH MEMBER e IN FRAGMENT f RETURN e._properties",
	} {
		got := scalarQuery(t, client, text, nil)
		if len(got) != 1 || !proto.Equal(props, got[0].Values[0].GetProperties()) {
			t.Fatalf("%s: %v", text, got)
		}
	}
}

func TestScalarComparisons(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	run := func(text string) []*pb.QueryRow { t.Helper(); return scalarQuery(t, client, text, nil) }
	for _, pair := range [][2]string{
		{"bool('false')", "true"},
		{"float('-0.5')", "float64('0')"},
		{"decimal('-100.00000000000000001')", "decimal('-100')"},
		{"date('2024-02-29')", "date('2025-01-01')"},
		{"datetime('2026-01-01T00:00:00Z')", "datetime('2026-01-01T00:00:00.000000001Z')"},
		{"duration('90m')", "duration('2h')"},
		{"graph_id('node-2:1')", "graph_id('node-10:1')"},
		{"bytes('a')", "bytes('aa')"},
	} {
		low, high := pair[0], pair[1]
		run(fmt.Sprintf("WRITE { CREATE NODE AS a; CREATE NODE AS b; UPDATE a SET x = %s; UPDATE b SET x = %s; }", high, low))
		for _, tc := range []struct {
			op string
			n  int
		}{{"=", 1}, {"!=", 1}, {"<>", 1}, {"<", 1}, {"<=", 2}, {">", 0}, {">=", 1}} {
			filter := "FROM NODE AS n WHERE n.x " + tc.op + " " + high + " RETURN "
			scan, read := run(filter+"n._id"), run(filter+"n._id, n.x")
			if len(scan) != tc.n || len(read) != tc.n || tc.n == 1 && !proto.Equal(scan[0].Values[0], read[0].Values[0]) {
				t.Fatalf("%s: %v vs %v", filter, scan, read)
			}
		}
		got := run("FROM NODE AS n WHERE n.x >= " + low + " RETURN n.x ORDER BY n.x LIMIT 1")
		want := run("FROM NODE AS n RETURN " + low + " AS x LIMIT 1")
		if len(got) != 1 || !proto.Equal(got[0], want[0]) {
			t.Fatalf("sort %s, %s: %v", low, high, got)
		}
	}
}

func TestNullableAndCasts(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	run := func(text string) []*pb.QueryRow { t.Helper(); return scalarQuery(t, client, text, nil) }
	run("WRITE { CREATE NODE AS n; UPDATE n SET raw = 'bad'; UPDATE n SET x = nullable(int(n.raw)); }")
	got := run("FROM NODE AS n WHERE n.x IS NULL AND n.absent IS NULL RETURN n._properties, nullable(date(n.raw)) AS d, int(NULL) AS i")
	if len(got) != 1 || !got[0].Values[1].GetNull() || !got[0].Values[2].GetNull() {
		t.Fatal(got)
	}
	props := got[0].Values[0].GetProperties().Values
	if !props["x"].GetNull() || props["absent"] != nil {
		t.Fatal(props)
	}
	if got := run("FROM NODE AS n WHERE NOT (n.x = NULL) RETURN n._id"); len(got) != 0 {
		t.Fatal(got)
	}
	run("WRITE { UPDATE NODE('node-1:1') SET x = int('42'); UPDATE NODE('node-1:1') SET raw = '123'; }")
	got = run("FROM NODE AS n WHERE int(n.raw) > n.x AND n.x IS NOT NULL RETURN string(n.x) AS s, int(n.raw) AS i")
	if len(got) != 1 || got[0].Values[0].GetStringValue() != "42" || got[0].Values[1].GetInteger() != 123 {
		t.Fatal(got)
	}
	run("WRITE { LET n = NODE('node-1:1'); UPDATE n SET x = NULL; REMOVE n.x; }")
	if got := run("FROM NODE AS n RETURN n._properties"); got[0].Values[0].GetProperties().Values["x"] != nil {
		t.Fatal(got)
	}
	for _, expr := range []string{"date('2026-02-29')", "float('NaN')", "float('Inf')", "int('9223372036854775808')", "decimal('1.2.3')", "graph_id('node-01:1')", "bool('no')", "duration('bad')", "datetime('2026-01-01')", "date(n.raw)"} {
		_, err := client.Query(context.Background(), &pb.QueryRequest{Text: "FROM NODE AS n RETURN " + expr + " AS x"})
		if status.Code(err) != codes.InvalidArgument {
			t.Errorf("%s: %v", expr, err)
		}
	}
}

func TestScalarWriteBatch(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	batch := &pb.QueryRowBatch{Columns: []*pb.QueryInputColumn{{Name: "source", Type: pb.QueryInputType_QUERY_INPUT_TYPE_STRING}, {Name: "price", Type: pb.QueryInputType_QUERY_INPUT_TYPE_DECIMAL}}}
	for _, s := range []string{"2024-02-29", "bad"} {
		batch.Rows = append(batch.Rows, &pb.QueryInputRow{Values: []*pb.QueryInputValue{{Value: &pb.QueryInputValue_StringValue{StringValue: s}}, {Value: &pb.QueryInputValue_DecimalValue{DecimalValue: "1.20"}}}})
	}
	params := map[string]*pb.QueryParameter{"rows": {Value: &pb.QueryParameter_RowBatch{RowBatch: batch}}, "ok": {Value: &pb.QueryParameter_BoolValue{BoolValue: true}}}
	text := "WRITE FOR r IN $rows { CREATE NODE AS n; UPDATE n SET price = r.price; UPDATE n SET flag = $ok; UPDATE n SET d = %s; RETURN n.d, n.price, n.flag }"
	_, err := client.Query(context.Background(), &pb.QueryRequest{Text: fmt.Sprintf(text, "date(r.source)"), TypedParameters: params})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatal(err)
	}
	if rows := scalarQuery(t, client, "FROM NODE AS n RETURN n._id", nil); len(rows) > 0 {
		t.Fatal("partial write", rows)
	}
	batch.Rows[1].Values[1].Value = &pb.QueryInputValue_Null{Null: true}
	rows := scalarQuery(t, client, fmt.Sprintf(text, "nullable(date(r.source))"), params)
	if len(rows) != 2 || rows[0].Values[0].GetDateValue() != "2024-02-29" || rows[0].Values[1].GetDecimalValue() != "1.2" || !rows[1].Values[0].GetNull() || !rows[1].Values[1].GetNull() || !rows[1].Values[2].GetBoolValue() {
		t.Fatal(rows)
	}
}
