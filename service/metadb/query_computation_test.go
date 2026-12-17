package metadb

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"metagraph-db/service/metadb/pb"
)

func TestQueryExpressions(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	run := func(text string) []*pb.QueryValue {
		t.Helper()
		rows := scalarQuery(t, client, text, nil)
		if len(rows) != 1 {
			t.Fatalf("%s: %v", text, rows)
		}
		return rows[0].Values
	}
	values := run(`WRITE {
		CREATE NODE AS n SET qty=2, raw='ёЖ', fee=decimal('9007199254740993.115');
		UPDATE n SET qty=n.qty+1, total=int(n.qty)*5, label=UPPER(n.raw);
		RETURN n.qty,n.total,n.label,n.total/2 AS half
	}`)
	if values[0].GetInteger() != 3 || values[1].GetInteger() != 15 || values[2].GetStringValue() != "ЁЖ" || values[3].GetInteger() != 7 {
		t.Fatal(values)
	}
	values = run(`FROM NODE AS n WHERE (n.qty+1) * 2 = 8 AND -n.total<-10 RETURN
		-n.qty+3*2 AS p, 8/2/2 AS a, -17%5 AS r, 10-(2+3) AS b,ABS(-n.qty) AS c,
		ROUND(n.fee,2) AS fee, n.fee-decimal('9007199254740993') AS diff,
		decimal(1)/decimal(3) AS share, float64(1+2)*float64(1.5) AS f,
		LOWER(n.raw) AS word, LENGTH(n.raw) AS len, LENGTH(bytes(n.raw)) AS bytes,
		MONTH(date('2026-12-01')) AS mon, HOUR(datetime('2026-01-01T01:00:00+03:00')) AS h`)
	if values[0].GetInteger() != 3 || values[1].GetInteger() != 2 || values[2].GetInteger() != -2 || values[3].GetInteger() != 5 || values[4].GetInteger() != 3 ||
		values[5].GetDecimalValue() != "9007199254740993.12" || values[6].GetDecimalValue() != "0.115" || values[7].GetDecimalValue() != "0.333333333333333333" ||
		values[8].GetFloatValue() != 4.5 || values[9].GetStringValue() != "ёж" || values[10].GetInteger() != 2 || values[11].GetInteger() != 4 ||
		values[12].GetInteger() != 12 || values[13].GetInteger() != 22 {
		t.Fatal(values)
	}
	values = run(`FROM NODE AS n RETURN
		CASE WHEN n.x=2 THEN 1/0 WHEN n.qty=3 THEN 42 ELSE int('bad') END AS v,
		CASE WHEN FALSE THEN 1 END AS missing,
		COALESCE(n.x, NULL, n.qty, int('bad')) AS qty,
		NULLIF(n.qty,3) AS z, NULLIF(1,2) AS nz, n.x+2 AS empty`)
	if values[0].GetInteger() != 42 || !values[1].GetNull() || values[2].GetInteger() != 3 || !values[3].GetNull() || values[4].GetInteger() != 1 || !values[5].GetNull() {
		t.Fatal(values)
	}
	for _, expr := range []string{"1/0", "1%0", "9223372036854775807 + 1", "-9223372036854775808 - 1", "-9223372036854775808 / -1", "-1 * -9223372036854775808", "abs(-9223372036854775808)", "decimal(1)/decimal(0)", "float('1e308') * float(10)", "n.raw+1", "n.qty + float(1)", "ROUND(1,-1)"} {
		_, err := client.Query(context.Background(), &pb.QueryRequest{Text: "FROM NODE AS n RETURN " + expr + " AS x"})
		if status.Code(err) != codes.InvalidArgument {
			t.Errorf("%s: %v", expr, err)
		}
	}
}

func TestQueryComputedSetBatch(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	batch := &pb.QueryRowBatch{Columns: []*pb.QueryInputColumn{{Name: "raw", Type: pb.QueryInputType_QUERY_INPUT_TYPE_STRING}}}
	for _, raw := range []string{"3", "0"} {
		batch.Rows = append(batch.Rows, &pb.QueryInputRow{Values: []*pb.QueryInputValue{{Value: &pb.QueryInputValue_StringValue{StringValue: raw}}}})
	}
	params := map[string]*pb.QueryParameter{"rows": {Value: &pb.QueryParameter_RowBatch{RowBatch: batch}}}
	_, err := client.Query(context.Background(), &pb.QueryRequest{Text: "WRITE FOR r IN $rows { CREATE NODE AS n SET result=12/int(r.raw); }", TypedParameters: params})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatal(err)
	}
	if got := scalarQuery(t, client, "FROM NODE AS n RETURN n._id", nil); len(got) != 0 {
		t.Fatal(got)
	}
	rows := scalarQuery(t, client, "WRITE FOR r IN $rows { CREATE NODE AS n SET result=12/NULLIF(int(r.raw),0); RETURN n.result }", params)
	if len(rows) != 2 || rows[0].Values[0].GetInteger() != 4 || !rows[1].Values[0].GetNull() {
		t.Fatal(rows)
	}
}

func TestQueryConcurrentIncrements(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	scalarQuery(t, client, "WRITE { CREATE NODE AS n SET counter=0; }", nil)
	const workers = 6
	start := make(chan struct{})
	done := make(chan error, workers)
	for i := 0; i < workers; i++ {
		go func() {
			<-start
			_, err := client.Query(context.Background(), &pb.QueryRequest{Text: "WRITE { LET n=NODE('node-1:1'); UPDATE n SET counter=n.counter+1; }"})
			done <- err
		}()
	}
	close(start)
	for i := 0; i < workers; i++ {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	rows := scalarQuery(t, client, "FROM NODE AS n RETURN n.counter", nil)
	if len(rows) != 1 || rows[0].Values[0].GetInteger() != workers {
		t.Fatal(rows)
	}
}
