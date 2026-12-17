package metadb

import (
	"context"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"metagraph-db/service/metadb/pb"
)

func TestQueryProfile(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	scalarQuery(t, client, "WRITE { CREATE NODE AS a SET k = 3; CREATE NODE AS b SET k = 5; CREATE EDGE FROM a TO b AS e; }", nil)
	run := func(text string) (*pb.QueryResponse, error) {
		return client.Query(context.Background(), &pb.QueryRequest{Text: text})
	}
	const read = "FROM NODE AS n WHERE n.k > 2 RETURN n.k ORDER BY n.k LIMIT 1"
	var work int64
	for _, prefix := range []string{"PROFILE ", "EXPLAIN ANALYZE "} {
		result, err := run(prefix + read)
		if err != nil {
			t.Fatal(err)
		}
		rows := result.GetRows()
		if !slices.Equal(rows.Columns, []string{"operator", "calls", "rows", "work", "elapsed_ns", "bytes", "physical_plan"}) {
			t.Fatal(rows.Columns)
		}
		stats := make(map[string][]*pb.QueryValue)
		for _, row := range rows.Rows {
			stats[row.Values[0].GetStringValue()] = row.Values
		}
		for _, op := range []string{"Query", "Source", "ReadRows", "Filter", "Sort", "ProjectCell", "LoadAttribute"} {
			v := stats[op]
			if len(v) != 7 || v[1].GetInteger() < 1 || v[2].GetInteger() < 1 || v[4].GetInteger() < 0 {
				t.Fatalf("%s: %v", op, rows)
			}
		}
		total := stats["Query"]
		if total[2].GetInteger() != 1 || total[3].GetInteger() < 1 || !strings.Contains(total[6].GetStringValue(), "TopK") ||
			stats["ReadRows"][2].GetInteger() != 2 || stats["Sort"][5].GetInteger() < 1 {
			t.Fatal(rows)
		}
		if work != 0 && work != total[3].GetInteger() {
			t.Fatalf("inconsistent work: %d vs %d", work, total[3].GetInteger())
		}
		work = total[3].GetInteger()
		_, err = run(prefix + "WRITE { CREATE NODE AS c; }")
		if status.Code(err) != codes.InvalidArgument {
			t.Errorf("%sWRITE got %v", prefix, err)
		}
	}
	normal, err := run("EXPLAIN " + read)
	if err != nil || normal.GetExplanation() == nil {
		t.Fatalf("EXPLAIN: %v, %v", normal, err)
	}
	meta, err := run("PROFILE FROM METAGRAPH AS x RETURN x")
	if err != nil || meta.GetRows().GetCompleteMetagraph() || meta.GetRows().Rows[0].Values[2].GetInteger() != 3 {
		t.Fatalf("PROFILE METAGRAPH: %v, %v", meta, err)
	}
	for _, tc := range []struct{ text, op string }{
		{"FROM NODE AS n MATCH (n)-->(m) RETURN m._id", "Match"},
		{"FROM NODE AS n RETURN COUNT(*) AS total", "AggregateOrDistinct"},
	} {
		rows := scalarQuery(t, client, "PROFILE "+tc.text, nil)
		if !slices.ContainsFunc(rows, func(row *pb.QueryRow) bool {
			return row.Values[0].GetStringValue() == tc.op && row.Values[2].GetInteger() == 1
		}) {
			t.Errorf("%s: %v", tc.text, rows)
		}
	}
}
