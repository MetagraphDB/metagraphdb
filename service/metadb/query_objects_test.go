package metadb

import (
	"context"
	"slices"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"metagraph-db/service/metadb/pb"
)

func TestQueryObjectProjections(t *testing.T) {
	db := openQueryTestDatabase(t)
	t.Cleanup(func() { db.Close() })
	client := fragmentTCPClient(t, &MetaDBService{Mdb: db})
	ctx := context.Background()
	run := func(text string) *pb.QueryRows {
		t.Helper()
		res, err := client.Query(ctx, &pb.QueryRequest{Text: text})
		if err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		return res.GetRows()
	}
	created := run(`WRITE {
 CREATE NODE AS a; CREATE NODE AS b; CREATE EDGE FROM a TO b AS e;
 UPDATE a SET name = 'start'; UPDATE e SET weight = -7;
 CREATE FRAGMENT FOR a AS f; CREATE FRAGMENT FOR e AS g;
 ADD b TO f; ADD e TO f; ADD a TO g;
 RETURN a, e AS link, b, e.weight, a._id, f, g;
 }`)
	result := run("FROM NODE AS n MATCH (n)-[e]->(m) RETURN n, e AS link, m, e.weight, n._id")
	if !slices.Equal(result.Columns, []string{"n", "link", "m", "e.weight", "n._id"}) || len(result.Rows) != 1 {
		t.Fatal(result)
	}
	if len(created.Rows) != 1 || !slices.Equal(created.Columns, []string{"a", "link", "b", "weight", "_id", "f", "g"}) {
		t.Fatal(created)
	}
	for i, read := range result.Rows[0].Values {
		if !proto.Equal(created.Rows[0].Values[i], read) {
			t.Fatalf("column %d: write result differs from read: %v, %v", i, created, result)
		}
	}
	if created.Rows[0].Values[5].GetFragment().GetOwnerId() != "node-1:1" || created.Rows[0].Values[6].GetFragment().GetOwnerId() != "edge-1:1" {
		t.Fatal(created)
	}
	v := result.Rows[0].Values
	a, e, b := v[0].GetNode(), v[1].GetEdge(), v[2].GetNode()
	if a.GetId() != "node-1:1" || a.GetFragmentId() != "fragment-1:1" || a.GetMemberOfId() != "" || a.GetProperties().GetValues()["name"].GetStringValue() != "start" ||
		e.GetFromId() != a.GetId() || e.GetToId() != b.GetId() || b.GetId() != "node-2:1" || e.GetProperties().GetValues()["weight"].GetInteger() != -7 ||
		e.GetFragmentId() != "fragment-2:1" || v[3].GetInteger() != -7 || v[4].GetGraphId() == 0 {
		t.Fatal(result)
	}
	endpoints := run("FROM EDGE AS e RETURN NODE(e._from) AS src, e, NODE(e._to) AS dst, FRAGMENT(e._fragment) AS f, NODE('node-404:1') AS missing").Rows[0].Values
	if !proto.Equal(endpoints[0].GetNode(), a) || !proto.Equal(endpoints[1].GetEdge(), e) || !proto.Equal(endpoints[2].GetNode(), b) || !proto.Equal(endpoints[3], created.Rows[0].Values[6]) || !endpoints[4].GetNull() {
		t.Fatal(endpoints)
	}
	for _, text := range []string{
		"FROM NODE AS a MATCH WALK (a)-->{0,2}(b) RETURN DISTINCT b",
		"FROM NODE('node-1:1') AS a MATCH WALK (a)-->{0,2}(b) RETURN DISTINCT b AS target",
	} {
		targets := run(text)
		if len(targets.Rows) != 2 || targets.Rows[0].Values[0].GetNode() == nil || targets.Rows[1].Values[0].GetNode() == nil {
			t.Fatal(targets)
		}
	}
	const root = "FROM FRAGMENT('fragment-1:1') AS f "
	members := run(root + "MATCH MEMBER m IN FRAGMENT f RETURN f, m ORDER BY m._id")
	if len(members.Rows) != 2 {
		t.Fatal(members)
	}
	for _, r := range members.Rows {
		f, m := r.Values[0].GetFragment(), r.Values[1]
		if f.GetId() != a.GetFragmentId() || f.GetOwnerId() != a.GetId() ||
			(m.GetNode().GetMemberOfId() != f.GetId() && m.GetEdge().GetMemberOfId() != f.GetId()) {
			t.Fatal(r)
		}
	}
	lookup := run(root + "MATCH MEMBER m IN FRAGMENT f WHERE m._id = 'edge-1:1' RETURN m")
	if len(lookup.Rows) != 1 || lookup.Rows[0].Values[0].GetEdge().GetMemberOfId() != a.GetFragmentId() {
		t.Fatal(lookup)
	}
	reverse := run("FROM EDGE AS e MATCH FRAGMENT f CONTAINING e DIRECTLY RETURN f")
	f := reverse.Rows[0].Values[0].GetFragment()
	if f.GetMatchedMemberId() != e.GetId() || f.GetDepth() != 1 {
		t.Fatal(reverse)
	}
	occurrences := run(root + "MATCH OCCURRENCE v IN HIERARCHY OF f RETURN v")
	if len(occurrences.Rows) != 2 || occurrences.Rows[1].Values[0].GetFragment().GetDepth() != 2 ||
		occurrences.Rows[1].Values[0].GetFragment().GetParentId() != a.GetFragmentId() {
		t.Fatal(occurrences)
	}
	batch, err := client.Query(ctx, &pb.QueryRequest{
		Text: "FROM ENTITIES($ids) AS x RETURN x",
		TypedParameters: map[string]*pb.QueryParameter{
			"ids": {Value: &pb.QueryParameter_GraphIds{GraphIds: &pb.QueryGraphIDs{Ids: []string{b.Id, e.Id, f.Id}}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	mixed := batch.GetRows().GetRows()
	if len(mixed) != 3 || mixed[0].Values[0].GetNode().GetId() != b.Id || mixed[1].Values[0].GetEdge().GetId() != e.Id || mixed[2].Values[0].GetFragment().GetId() != f.Id {
		t.Fatal(mixed)
	}
	run("WRITE { ADD NODE('node-1:1') TO FRAGMENT('fragment-1:1'); }")
	scoped := run("FROM NODE('node-1:1') AS a IN FRAGMENT('fragment-1:1') { MATCH (a)-[e]->(b) } RETURN a,e,b")
	if len(scoped.Rows) != 1 {
		t.Fatal(scoped)
	}
	cells := scoped.Rows[0].Values
	if cells[0].GetNode().GetMemberOfId() != f.Id || cells[1].GetEdge().GetMemberOfId() != f.Id || cells[2].GetNode().GetMemberOfId() != f.Id {
		t.Fatal(scoped)
	}
	for _, text := range []string{
		"FROM NODE AS n RETURN n ORDER BY n",
		"FROM NODE AS n RETURN n, n",
		"WRITE { CREATE NODE AS n; RETURN n, n }",
		"FROM NODE AS a MATCH WALK (a)-->{0,2}(b) RETURN DISTINCT a, a",
	} {
		if _, err := client.Query(ctx, &pb.QueryRequest{Text: text}); status.Code(err) != codes.InvalidArgument {
			t.Errorf("%s: %v", text, err)
		}
	}
}

func TestMetagraphScan(t *testing.T) {
	db := openQueryTestDatabase(t)
	t.Cleanup(func() { db.Close() })
	svc := &MetaDBService{Mdb: db}
	run := func(text string) *pb.QueryResponse {
		t.Helper()
		res, err := svc.Query(context.Background(), &pb.QueryRequest{Text: text})
		if err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		return res
	}
	run(`WRITE {
    CREATE NODE AS a; CREATE NODE AS b; CREATE NODE AS shared; CREATE NODE AS isolated;
    CREATE EDGE FROM a TO b AS crossing; CREATE EDGE FROM b TO a AS reverse;
    CREATE FRAGMENT FOR a AS f; CREATE FRAGMENT FOR crossing AS g; CREATE FRAGMENT FOR isolated AS empty;
    ADD a TO f; ADD shared TO f; ADD reverse TO f;
    ADD b TO g; ADD shared TO g;
 }`)
	const text = "FROM METAGRAPH AS x RETURN x"
	if plan := run("EXPLAIN " + text).GetExplanation(); !strings.Contains(plan.GetPhysical(), "ScanMetagraph") {
		t.Fatal(plan)
	}
	full := run(text).GetRows()
	if !full.CompleteMetagraph {
		t.Fatal("missing complete scan flag")
	}
	for _, q := range []string{text + " LIMIT 20", "FROM METAGRAPH AS x RETURN x._id", "FROM METAGRAPH AS x WHERE x._id='node-2:1' RETURN x"} {
		if run(q).GetRows().CompleteMetagraph {
			t.Fatalf("false complete scan: %s", q)
		}
	}
	rows := full.Rows
	if len(rows) != 9 {
		t.Fatal(rows)
	}
	nodes := map[string]*pb.QueryNode{}
	edges := map[string]*pb.QueryEdge{}
	fragments := map[string]*pb.QueryFragment{}
	for _, r := range rows {
		cell := r.Values[0]
		if n := cell.GetNode(); n != nil {
			nodes[n.Id] = n
		}
		if e := cell.GetEdge(); e != nil {
			edges[e.Id] = e
		}
		if f := cell.GetFragment(); f != nil {
			fragments[f.Id] = f
		}
	}
	if len(nodes) != 4 || len(edges) != 2 || len(fragments) != 3 {
		t.Fatal(rows)
	}
	e := edges["edge-1:1"]
	if e.GetFromId() != "node-1:1" || e.GetToId() != "node-2:1" || e.GetFragmentId() != "fragment-2:1" {
		t.Fatal(e)
	}
	for id, want := range map[string][]string{
		"fragment-1:1": {"edge-2:1", "node-1:1", "node-3:1"},
		"fragment-2:1": {"node-2:1", "node-3:1"},
		"fragment-3:1": nil,
	} {
		got := fragments[id].GetMemberIds()
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("%s: %v, want %v", id, got, want)
		}
	}
	if rows := run(text + " LIMIT 2").GetRows().Rows; len(rows) != 2 {
		t.Fatal(rows)
	}
	if f := run("FROM FRAGMENT('fragment-1:1') AS f RETURN f").GetRows().Rows[0].Values[0].GetFragment(); len(f.MemberIds) != 0 {
		t.Fatal(f)
	}
}

func TestWriteReturnsObjectAtEndOfEachRow(t *testing.T) {
	db := openQueryTestDatabase(t)
	t.Cleanup(func() { db.Close() })
	svc := &MetaDBService{Mdb: db}
	run := func(req *pb.QueryRequest) []*pb.QueryRow {
		t.Helper()
		res, err := svc.Query(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		return res.GetRows().Rows
	}
	created := run(&pb.QueryRequest{Text: "write { create node as a; return a; }"})
	if len(created) != 1 || created[0].Values[0].GetNode().GetId() != "node-1:1" {
		t.Fatal(created)
	}
	batch := &pb.QueryRowBatch{Columns: []*pb.QueryInputColumn{{Name: "seq", Type: pb.QueryInputType_QUERY_INPUT_TYPE_INT64}}}
	for _, n := range []int64{0, 9} {
		batch.Rows = append(batch.Rows, &pb.QueryInputRow{Values: []*pb.QueryInputValue{{Value: &pb.QueryInputValue_IntegerValue{IntegerValue: n}}}})
	}
	result := run(&pb.QueryRequest{Text: `WRITE FOR r IN $rows {
 LET a = NODE('node-1:1'); UPDATE a SET seq = r.seq; RETURN (a) AS obj, a.seq
 }`, TypedParameters: map[string]*pb.QueryParameter{"rows": {Value: &pb.QueryParameter_RowBatch{RowBatch: batch}}}})
	if len(result) != 2 {
		t.Fatal(result)
	}
	for i, want := range []int64{0, 9} {
		values := result[i].Values
		n := values[0].GetNode()
		if n.GetId() != "node-1:1" || !proto.Equal(n.GetProperties().GetValues()["seq"], values[1]) || values[1].GetInteger() != want {
			t.Fatal(result)
		}
	}
	deleted := run(&pb.QueryRequest{Text: "WRITE { LET n = NODE('node-1:1'); DELETE n; RETURN n, n._id }", GraphIdFormat: pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_TEXT})
	if !deleted[0].Values[0].GetNull() || deleted[0].Values[1].GetGraphIdText() != "node-1:1" {
		t.Fatal(deleted)
	}
}

func TestWriteObjectSizeLimitRollsBack(t *testing.T) {
	db := openQueryTestDatabase(t)
	t.Cleanup(func() { db.Close() })
	svc := &MetaDBService{Mdb: db}
	db.Config.System.QueryResultMaxBytes = 128
	ctx := context.Background()
	res, err := svc.Query(ctx, &pb.QueryRequest{Text: "WRITE { CREATE NODE AS n; UPDATE n SET note = '" + strings.Repeat("a", 70) + "'; RETURN n, n AS duplicate }"})
	if res != nil || status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("response %v, error %v", res, err)
	}
	after, err := svc.Query(ctx, &pb.QueryRequest{Text: "FROM NODE AS n RETURN n._id"})
	if err != nil || len(after.GetRows().GetRows()) != 0 {
		t.Fatalf("oversized object was committed: %v %v", after, err)
	}
}
