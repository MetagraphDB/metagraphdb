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

func TestWriteSelectionAndCopies(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			conf := &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: layout, MachineID: 1}}
			db := openQueryContractDatabase(t, conf)
			client := newQueryTestClient(t, &MetaDBService{Mdb: db})
			run := func(text string) []*pb.QueryRow { t.Helper(); return scalarQuery(t, client, text, nil) }
			run(`WRITE {
 CREATE NODE AS a SET {score: 1, label: 'A'};
 CREATE NODE AS b SET {score: 2, label: 'B'};
 CREATE NODE AS c;
 CREATE EDGE FROM a TO b AS e SET tag='x';
 CREATE EDGE FROM a TO b AS e2 SET tag='y';
 CREATE FRAGMENT FOR a WITH MEMBERS { MATCH (n)-[r]->(m) WHERE n.score=1 RETURN m } AS f;
 CREATE FRAGMENT FOR e AS owned;
 ADD e TO f;
 ADD IF NOT EXISTS e TO f;
 REMOVE IF EXISTS a FROM f;
 UPDATE IF EXISTS NODE('node-999:1') SET k=1;
 DELETE IF EXISTS EDGE('edge-999:1');
 }`)
			rows := run(`WRITE { MATCH (n)-[r]->(m) WHERE m.label='B' UPDATE n SET score=int(n.score)+1; RETURN n._id, n.score }`)
			if len(rows) != 1 || rows[0].Values[1].GetInteger() != 2 {
				t.Fatalf("parallel matches: %v", rows)
			}
			rows = run(`WRITE {
 LET a=NODE('node-1:1');
 LET b=NODE('node-2:1');
 LET c=NODE('node-3:1');
 LET e=EDGE('edge-1:1');
 CREATE FRAGMENT IF NOT EXISTS FOR a AS f;
 COPY f FOR c AS g;
 REMOVE b FROM g;
 MOVE b FROM f TO g;
 REWIRE e FROM c TO a;
 COPY b AS clone SET label='C';
 COPY e AS link;
 RETURN e,link,clone,f,g
 }`)
			got := rows[0].Values
			if e := got[0].GetEdge(); e.Id != "edge-1:1" || e.FromId != "node-3:1" || e.ToId != "node-1:1" || e.Properties.Values["tag"].GetStringValue() != "x" {
				t.Fatal(rows)
			}
			if got[1].GetEdge().Properties.Values["tag"].GetStringValue() != "x" || got[2].GetNode().Properties.Values["score"].GetInteger() != 2 {
				t.Fatal(rows)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			db = openQueryContractDatabase(t, conf)
			client = newQueryTestClient(t, &MetaDBService{Mdb: db})
			if got := run("FROM NODE('node-1:1') AS n MATCH (n)-[e]->(m) RETURN e._id"); len(got) != 1 || got[0].Values[0].GetGraphIdText() != "edge-2:1" {
				t.Fatal(got)
			}
			if got := run("FROM NODE('node-1:1') AS n MATCH (n)<-[e]-(m) RETURN e._id"); len(got) != 2 {
				t.Fatal(got)
			}
			if got := run("FROM EDGE('edge-1:1') AS e RETURN e._fragment"); got[0].Values[0].GetGraphIdText() != "fragment-2:1" {
				t.Fatal(got)
			}
			if got := run("FROM NODE('node-2:1') AS n MATCH FRAGMENT f CONTAINING n DIRECTLY RETURN f._id"); len(got) != 1 || got[0].Values[0].GetGraphIdText() != "fragment-3:1" {
				t.Fatal(got)
			}
			if got := run("FROM EDGE('edge-1:1') AS e MATCH FRAGMENT f CONTAINING e DIRECTLY RETURN f._id"); len(got) != 2 {
				t.Fatal(got)
			}
			rows = run(`WRITE { MATCH EDGE AS e WHERE e.tag='x' DELETE e; RETURN e._id,e }`)
			if len(rows) != 2 || !rows[0].Values[1].GetNull() || len(run("FROM EDGE AS e RETURN e")) != 1 {
				t.Fatal(rows)
			}
			if got := run("WRITE { MATCH (n) WHERE n.score=99 UPDATE n SET changed=true; RETURN n }"); len(got) != 0 {
				t.Fatal(got)
			}
		})
	}
}

func TestWriteSelectionGuards(t *testing.T) {
	conf := &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), MachineID: 1, PebbleLayout: "keys"}, Query: config.QueryLimits{WriteMaxSteps: 3, WriteMaxRows: 2}}
	db := openQueryContractDatabase(t, conf)
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	run := func(text string) []*pb.QueryRow { t.Helper(); return scalarQuery(t, client, text, nil) }
	run("WRITE { CREATE NODE AS a SET x=1; }")
	run("WRITE { CREATE NODE AS b SET x=1; }")
	run("WRITE { CREATE NODE AS c; }")
	for text, want := range map[string]codes.Code{
		"WRITE { MATCH (n) UPDATE n SET marker=true; }":                               codes.ResourceExhausted,
		"WRITE { MATCH (n) WHERE n.x=1 UPDATE n SET marker=true,tag=0; }":             codes.ResourceExhausted,
		"WRITE { UPDATE NODE('node-3:1') SET marker=true; MERGE NODE KEY x=1 AS n; }": codes.FailedPrecondition,
		"WRITE { MATCH (n) UPDATE n SET marker=true; CREATE NODE AS b; }":             codes.InvalidArgument,
		"WRITE { MATCH (n)-->(m) UPDATE n SET marker=m.x; }":                          codes.InvalidArgument,
		"WRITE { CREATE NODE AS n SET {_id:1}; }":                                     codes.InvalidArgument,
		"WRITE { MERGE NODE KEY x=1 AS n SET n.x=2; }":                                codes.InvalidArgument,
	} {
		_, err := client.Query(context.Background(), &pb.QueryRequest{Text: text})
		if status.Code(err) != want {
			t.Fatalf("%s: expected %v, got %v", text, want, err)
		}
		if got := run("FROM NODE AS n WHERE n.marker IS NOT NULL RETURN n"); len(got) != 0 {
			t.Fatal(got)
		}
	}
}

func TestWriteMergeConcurrent(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	const text = "WRITE { MERGE NODE KEY external_id='unique' AS n SET active=true; RETURN n._id }"
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := client.Query(context.Background(), &pb.QueryRequest{Text: text})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	close(start)
	wg.Wait()
	if got := scalarQuery(t, client, "FROM NODE AS n RETURN n", nil); len(got) != 1 {
		t.Fatal(got)
	}
	params := map[string]*pb.QueryParameter{"attrs": {Value: &pb.QueryParameter_MapValue{MapValue: &pb.QueryInputMap{Values: map[string]*pb.QueryInputValue{"price": {Value: &pb.QueryInputValue_DecimalValue{DecimalValue: "25.9"}}}}}}}
	const edge = `WRITE { MERGE NODE KEY external_id='unique' AS n; MERGE EDGE FROM n TO n KEY label='loop' AS e SET $attrs; RETURN e }`
	for i := 0; i < 2; i++ {
		rows := scalarQuery(t, client, edge, params)
		if got := rows[0].Values[0].GetEdge(); got.Properties.Values["price"].GetDecimalValue() != "25.9" {
			t.Fatal(rows)
		}
	}
	if got := scalarQuery(t, client, "FROM EDGE AS e RETURN e", nil); len(got) != 1 {
		t.Fatal(got)
	}
}
