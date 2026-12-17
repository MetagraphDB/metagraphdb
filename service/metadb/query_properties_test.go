package metadb

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"metagraph-db/service/metadb/pb"
)

func TestQueryGraphIDAndUserProperties(t *testing.T) {
	db := openQueryTestDatabase(t)
	t.Cleanup(func() { db.Close() })
	client := fragmentTCPClient(t, &MetaDBService{Mdb: db})
	run := func(text string) (*pb.QueryResponse, error) {
		return client.Query(context.Background(), &pb.QueryRequest{
			Text: text, GraphIdFormat: pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_TEXT,
		})
	}
	response, err := run(`WRITE {
  CREATE NODE AS a;
  CREATE NODE AS b;
  CREATE EDGE FROM a TO b AS e;
  UPDATE a SET id = 'external-a';
  UPDATE a SET name = 'start';
  UPDATE b SET id = 'external-b';
  UPDATE e SET id = 17;
  UPDATE e SET 'external-key' = 'value';
  RETURN a._id AS graph_id, a.id AS user_id, a.name, a.foobarbaz, e.id AS edge_user_id
}`)
	if err != nil {
		t.Fatal(err)
	}
	got := response.GetRows().GetRows()[0].GetValues()
	if len(got) != 5 || got[0].GetGraphIdText() != "node-1:1" || got[1].GetStringValue() != "external-a" ||
		got[2].GetStringValue() != "start" || !got[3].GetNull() || got[4].GetInteger() != 17 {
		t.Fatalf("property values: %v", got)
	}

	response, err = run(`FROM NODE('node-1:1') AS a
MATCH (a)-[e]->(b {id: 'external-b'})
WHERE a._id <> b._id
RETURN b._id, b.id, e.id, e.'external-key'`)
	if err != nil {
		t.Fatal(err)
	}
	got = response.GetRows().GetRows()[0].GetValues()
	if len(got) != 4 || got[0].GetGraphIdText() != "node-2:1" || got[1].GetStringValue() != "external-b" ||
		got[2].GetInteger() != 17 || got[3].GetStringValue() != "value" {
		t.Fatalf("pattern property values: %v", got)
	}

	response, err = run(`WRITE { LET n = NODE('node-1:1'); REMOVE n.id; RETURN n._id, n.id }`)
	if err != nil {
		t.Fatal(err)
	}
	got = response.GetRows().GetRows()[0].GetValues()
	if len(got) != 2 || got[0].GetGraphIdText() != "node-1:1" || !got[1].GetNull() {
		t.Fatalf("values after REMOVE n.id: %v", got)
	}

	for _, text := range []string{
		"WRITE { LET a = NODE('node-1:1'); UPDATE a SET _id = 'x'; }",
		"WRITE { LET a = NODE('node-1:1'); REMOVE a._id; }",
		"FROM NODE('node-1:1') AS a MATCH (a)-->(b {_id: 'x'}) RETURN b._id",
		"FROM NODE('node-1:1') AS a MATCH WALK (a)-->{0,1}(b) RETURN DISTINCT c.id",
		"FROM NODE('node-1:1') AS a RETURN ATTR(a, 'name')",
	} {
		if response, err := run(text); response != nil || status.Code(err) != codes.InvalidArgument {
			t.Errorf("invalid query %q returned %v, %v", text, response, err)
		}
	}
}
