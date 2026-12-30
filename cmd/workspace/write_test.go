package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/service/metadb"
	"metagraph-db/service/metadb/pb"
)

func postQuery(t *testing.T, handler http.Handler, text, params, mode string, want int) *httptest.ResponseRecorder {
	t.Helper()
	body := text
	if params != "" {
		data, err := json.Marshal(map[string]any{"text": text, "typedParameters": json.RawMessage(params)})
		if err != nil {
			t.Fatal(err)
		}
		body = string(data)
	}
	req := httptest.NewRequest(http.MethodPost, "/query", strings.NewReader(body))
	req.Host = addr
	req.Header.Set("X-MDB-Browser", "1")
	if params != "" {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	if mode != "" {
		req.Header.Set("X-MDB-Read-Only", mode)
	}
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != want {
		t.Fatalf("%s: got HTTP %d, want %d: %s", text, res.Code, want, res.Body.String())
	}
	if want != 200 && res.Header().Get("X-MDB-Write") != "" {
		t.Fatal("failed write reported as successful")
	}
	return res
}

func TestConnectionReadOnly(t *testing.T) {
	db := &testDB{name: "orders"}
	target := startDB(t, db)
	handler := routes(addr, target, false)
	const text = "// comment\n wRiTe { CREATE NODE AS n; }"
	postQuery(t, handler, text, "", "true", 403)
	postQuery(t, handler, text, "", "invalid", 400)
	postQuery(t, handler, "WRITE { DELETE NODE($id) CASCADE; }", `{"id":{"graphId":"node-1:1"}}`, "true", 403)
	postQuery(t, routes(addr, target, true), text, "", "false", 403)
	if db.calls.Load() != 0 {
		t.Fatal("read-only rejection reached the database")
	}
	for _, q := range []string{"EXPLAIN " + text, read} {
		r := postQuery(t, handler, q, "", "true", 200)
		if r.Header().Get("X-MDB-Write") != "" {
			t.Fatal("read returned write counters")
		}
	}
	postQuery(t, handler, text, "", "false", 200)
	postQuery(t, handler, text, "", "true", 403)
	if db.calls.Load() != 3 {
		t.Fatal("connection mode leaked across requests")
	}
}

// Use an isolated database behind the real gRPC boundary. Workspace itself
// never opens a database or links the storage implementation.
func TestWorkspaceWrites(t *testing.T) {
	db, err := database.NewMetagraphDB(&config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: "blocks", MachineID: 1}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	handler := routes(addr, startDB(t, &metadb.MetaDBService{Mdb: db}), false)
	rows := func(res *httptest.ResponseRecorder) []*pb.QueryRow {
		t.Helper()
		var response pb.QueryResponse
		if err := protojson.Unmarshal(res.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		return response.GetRows().GetRows()
	}
	write := func(text, params string, inputRows int, ops map[string]int) []*pb.QueryRow {
		t.Helper()
		res := postQuery(t, handler, text, params, "", 200)
		var report struct {
			Rows       int
			Operations map[string]int
		}
		if err := json.Unmarshal([]byte(res.Header().Get("X-MDB-Write")), &report); err != nil {
			t.Fatal(err)
		}
		if report.Rows != inputRows || len(report.Operations) != len(ops) {
			t.Fatalf("bad summary %+v", report)
		}
		for op, n := range ops {
			if report.Operations[op] != n {
				t.Fatalf("%s: %+v", op, report)
			}
		}
		return rows(res)
	}
	scan := func() int { return len(rows(postQuery(t, handler, "FROM METAGRAPH AS x RETURN x", "", "true", 200))) }
	result := write(`WRITE {
 CREATE NODE AS a; CREATE NODE AS b; CREATE EDGE FROM a TO b AS e;
 CREATE FRAGMENT FOR e AS f; ADD b TO f; UPDATE b SET name = 'B';
 RETURN a, e, b, f, e._id AS edgeID;
 }`, "", 1, map[string]int{"CreateNode": 2, "CreateEdge": 1, "CreateFragment": 1, "AddMembership": 1, "SetAttribute": 1})
	if len(result) != 1 || result[0].Values[0].GetNode().GetId() != "node-1:1" ||
		result[0].Values[1].GetEdge().GetFromId() != "node-1:1" || result[0].Values[2].GetNode().GetProperties().GetValues()["name"].GetStringValue() != "B" ||
		result[0].Values[3].GetFragment().GetOwnerId() != "edge-1:1" || result[0].Values[4].GetGraphIdText() != "edge-1:1" || scan() != 4 {
		t.Fatal(result)
	}
	result = write(`WRITE {
 LET n = NODE($id); LET f = FRAGMENT($fid);
 REMOVE n.name; REMOVE n FROM f; UPDATE n SET seq = $seq;
 RETURN n.name, n.seq
 }`, `{"id":{"graphId":"node-2:1"},"fid":{"graphId":"fragment-1:1"},"seq":{"integerValue":"9223372036854775807"}}`,
		1, map[string]int{"RemoveAttribute": 1, "RemoveMembership": 1, "SetAttribute": 1})
	if !result[0].Values[0].GetNull() || result[0].Values[1].GetInteger() != 1<<63-1 {
		t.Fatal(result)
	}
	write("WRITE { CREATE FRAGMENT FOR NODE('node-1:1') WITH MEMBERS $ids AS f; }", `{"ids":{"graphIds":{"ids":["node-2:1","edge-1:1"]}}}`, 1, map[string]int{"CreateFragment": 1, "AddMembership": 2})
	// Both parameter formats support set predicates and list operations in read-only mode.
	const filter = `FROM FRAGMENT AS f WHERE f CONTAINS ALL $ids RETURN f._id, LENGTH($ids) AS total`
	for _, ids := range []string{
		`{"ids":{"graphIds":{"ids":["node-2:1","edge-1:1"]}}}`,
		`{"ids":{"list":{"values":[{"graphId":"node-2:1"},{"graphId":"edge-1:1"}]}}}`,
	} {
		got := rows(postQuery(t, handler, filter, ids, "true", 200))
		if len(got) != 1 || got[0].Values[0].GetGraphIdText() != "fragment-2:1" || got[0].Values[1].GetInteger() != 2 {
			t.Fatalf("collection query returned %v", got)
		}
	}
	const batch = `WRITE FOR r IN $rows { CREATE NODE AS n SET n.name = r.city, n.active = true; RETURN n.name, n.active }`
	const params = `{"rows":{"rowBatch":{"columns":[{"name":"city","type":"QUERY_INPUT_TYPE_STRING"}],"rows":[{"values":[{"stringValue":"Уфа"}]},{"values":[{"stringValue":"Самара"}]}]}}}`
	postQuery(t, handler, batch, params, "true", 403)
	result = write(batch, params, 2, map[string]int{"CreateNode": 2, "SetAttribute": 4})
	if len(result) != 2 || result[1].Values[0].GetStringValue() != "Самара" || !result[0].Values[1].GetBoolValue() || scan() != 7 {
		t.Fatal(result)
	}
	postQuery(t, handler, `WRITE { CREATE NODE AS n; ADD n TO FRAGMENT('fragment-9999:1'); }`, "", "", 400)
	if scan() != 7 {
		t.Fatal("earlier mutation survived failed write")
	}
	write("WRITE { DELETE NODE('node-1:1') CASCADE; DELETE NODE('node-2:1'); }", "", 1, map[string]int{"DeleteEntity": 2})
	if count := scan(); count != 2 {
		t.Fatalf("after cascade got %d entities", count)
	}
}

func TestWorkspaceCatalog(t *testing.T) {
	db, err := database.NewMetagraphDB(&config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: "blocks", MachineID: 1}})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	target := startDB(t, &metadb.MetaDBService{Mdb: db})
	handler := routes(addr, target, false)
	for _, q := range []string{"// test\n CREATE FUNCTION plusOne(x) AS x+1", "CREATE VIEW numbers AS FROM NODE AS n RETURN plusOne(n.qty) AS num", "WRITE { CREATE NODE AS n SET qty=plusOne(3); }"} {
		postQuery(t, handler, q, "", "true", 403)
		response := postQuery(t, handler, q, "", "", 200)
		if response.Header().Get("X-MDB-Write") == "" {
			t.Fatal("missing write report")
		}
	}
	postQuery(t, routes(addr, target, true), "DROP VIEW numbers", "", "false", 403)
	response := postQuery(t, handler, "FROM VIEW(numbers) AS x RETURN [x.num, $items] AS result", `{"items":{"list":{"values":[{"integerValue":"42"}]}}}`, "true", 200)
	var result pb.QueryResponse
	if err := protojson.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	items := result.GetRows().Rows[0].Values[0].GetList().Values
	if items[0].GetInteger() != 5 || items[1].GetList().Values[0].GetInteger() != 42 {
		t.Fatal(items)
	}
}

func TestWorkspaceEntityTypes(t *testing.T) {
	db, err := database.NewMetagraphDB(&config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: "blocks", MachineID: 1}})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	target := startDB(t, &metadb.MetaDBService{Mdb: db})
	handler := routes(addr, target, false)
	readOnly := routes(addr, target, true)
	write := func(q string) {
		t.Helper()
		// Local parsing cannot resolve names from the server's catalog.
		// Neither read-only mode may forward a pending WRITE.
		postQuery(t, handler, q, "", "true", 403)
		postQuery(t, readOnly, q, "", "false", 403)
		res := postQuery(t, handler, q, "", "", 200)
		if res.Header().Get("X-MDB-Write") != `{"serverPlan":true}` {
			t.Fatalf("missing server write report for %s", q)
		}
	}
	readRows := func(q string) []*pb.QueryRow {
		t.Helper()
		res := postQuery(t, readOnly, q, "", "true", 200)
		var result pb.QueryResponse
		if err := protojson.Unmarshal(res.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if res.Header().Get("X-MDB-Write") != "" {
			t.Fatalf("write report for read query %s", q)
		}
		return result.GetRows().GetRows()
	}
	write("CREATE TYPE Order ON NODE EXPLICIT (price decimal NOT NULL)")
	write("CREATE TYPE LargeOrder ON NODE AS n WHERE n.price > decimal(100) (price decimal NOT NULL)")
	if rows := readRows("SHOW TYPES"); len(rows) != 2 || rows[0].Values[1].GetStringValue() != "ORDER" {
		t.Fatal(rows)
	}
	write("WRITE { CREATE NODE OF TYPE Order AS n SET price = decimal('199'); RETURN n }")
	rows := readRows("FROM TYPE(Order) AS n RETURN n, TYPES(n) AS assigned LIMIT 50")
	if len(rows) != 1 || rows[0].Values[0].GetNode().GetId() != "node-1:1" {
		t.Fatal(rows)
	}
	names := rows[0].Values[1].GetList().GetValues()
	if len(names) != 2 || names[0].GetStringValue() != "LARGEORDER" || names[1].GetStringValue() != "ORDER" {
		t.Fatal(names)
	}
	write("WRITE { CREATE NODE AS n SET price = decimal('45'); ADD TYPE Order TO n; RETURN n }")
	if rows = readRows("MATCH (n:Order) WHERE n IS TYPE LargeOrder RETURN n LIMIT 50"); len(rows) != 1 || rows[0].Values[0].GetNode().GetId() != "node-1:1" {
		t.Fatal(rows)
	}
	write("WRITE { REMOVE TYPE Order FROM NODE('node-1:1'); }")
	if rows = readRows("FROM TYPE(Order) AS n WHERE n IS NOT TYPE LargeOrder RETURN n"); len(rows) != 1 || rows[0].Values[0].GetNode().GetId() != "node-2:1" {
		t.Fatal(rows)
	}
	postQuery(t, handler, "WRITE { CREATE NODE OF TYPE Order AS n; }", "", "", 400)
	postQuery(t, handler, "FROM TYPE(UnknownType) AS n RETURN n", "", "true", 400)
}

func TestSecurityPreflight(t *testing.T) {
	for _, tc := range []struct {
		text           string
		auth, readOnly bool
		code           int
	}{
		{"CREATE USER alice PASSWORD 'test'", false, false, http.StatusUnauthorized},
		{"CREATE ROLE accountant", true, true, http.StatusForbidden},
		{"GRANT accountant TO alice", true, true, http.StatusForbidden},
		{"SHOW CURRENT USER", true, true, http.StatusOK},
		{"SHOW AVAILABLE DOMAINS", true, true, http.StatusOK},
		{"SHOW CURRENT PRIVILEGES", true, true, http.StatusOK},
		{"SHOW EXPOSURES", true, true, http.StatusOK},
		{"SHOW INCOMING EXPOSURES", true, true, http.StatusOK},
		{"LOGIN", true, true, http.StatusOK},
		{"LOGOUT", true, true, http.StatusOK},
		{"LOGIN; CREATE ROLE x", true, true, http.StatusBadRequest},
		{"EXPLAIN ACCESS FOR alice READ ON NODE 'node-1:1'", true, true, http.StatusOK},
		{"UNEXPOSE EDGE 'edge-1:1' FROM DOMAIN crm", true, false, http.StatusOK},
	} {
		req := httptest.NewRequest("POST", "/query", strings.NewReader(tc.text))
		if tc.auth {
			req.Header.Set("X-MDB-Authorization", "Bearer token")
		}
		rec := httptest.NewRecorder()
		q, _ := readQuery(rec, req, tc.readOnly)
		if rec.Code != tc.code || (q != nil) != (tc.code == http.StatusOK) {
			t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
		}
	}
}
