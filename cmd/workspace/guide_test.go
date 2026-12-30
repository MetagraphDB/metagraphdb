package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/service/metadb"
	"metagraph-db/service/metadb/pb"
)

func TestDocumentationQueries(t *testing.T) {
	for _, tc := range []struct {
		lang, suffix, shop, bank, payment string
	}{
		{"ru", "", "Магазин", "Банк", "платёж"},
		{"en", ".en", "Shop", "Bank", "payment"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			db, err := database.NewMetagraphDB(&config.Config{System: config.SystemConfig{
				PebbleDir: t.TempDir(), PebbleLayout: "blocks", MachineID: 1,
			}})
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			service := &metadb.MetaDBService{Mdb: db}
			query := func(text string) *pb.QueryRows {
				t.Helper()
				res, err := service.Query(context.Background(), &pb.QueryRequest{
					Text:          text,
					GraphIdFormat: pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_TEXT,
				})
				if err != nil {
					t.Fatalf("%s\n%v", text, err)
				}
				return res.GetRows()
			}
			_, examples := guideExamples(t, "README"+tc.suffix+".md", 2)
			count := query(examples[0])
			if !slices.Equal(count.Columns, []string{"nodes"}) || len(count.Rows) != 1 || count.Rows[0].Values[0].GetInteger() != 0 {
				t.Fatalf("initial node count: %v", count)
			}
			if rows := query(examples[1]); len(rows.Rows) != 0 {
				t.Fatalf("initial payments: %v", rows)
			}
			payment, details := guideExamples(t, "docs/payment"+tc.suffix+".md", 4)
			query(details[0])
			const scan = "FROM METAGRAPH AS x RETURN x"
			graph := query(scan)
			if !graph.GetCompleteMetagraph() {
				t.Fatal("Workspace query did not return the complete graph")
			}
			// Resolve IDs from this seed so the test does not depend on creation order.
			nodes, edges := map[string]string{}, map[string]string{}
			for _, row := range graph.Rows {
				if n := row.Values[0].GetNode(); n != nil {
					nodes[n.GetProperties().GetValues()["name"].GetStringValue()] = n.Id
				}
				if e := row.Values[0].GetEdge(); e != nil {
					edges[e.GetProperties().GetValues()["name"].GetStringValue()] = e.Id
				}
			}
			if nodes[tc.shop] == "" || nodes[tc.bank] == "" || edges[tc.payment] == "" {
				t.Fatal("missing shop, bank or payment in the payment graph")
			}

			paths := query(details[1])
			checkPaymentTables(t, payment, paths, query(examples[1]))
			checkPaymentTables(t, payment, paths, query(details[2]))

			// The two fragments share the same bank. Their order is unspecified.
			membership := query(details[3])
			if !slices.Equal(membership.Columns, []string{"owner", "bank_id"}) || len(membership.Rows) != 2 {
				t.Fatalf("bank memberships: %v", membership)
			}
			owners := map[string]bool{nodes[tc.shop]: true, edges[tc.payment]: true}
			for _, row := range membership.Rows {
				v := row.Values
				if len(v) != 2 || v[1].GetGraphIdText() != nodes[tc.bank] || !owners[v[0].GetGraphIdText()] {
					t.Fatalf("unexpected bank membership: %v", row)
				}
				delete(owners, v[0].GetGraphIdText())
			}
			_, moves := guideExamples(t, "docs/nesting"+tc.suffix+".md", 4)
			// Use the returned IDs. A live database need not start at node-1:1.
			created := query(moves[0])
			if len(created.Rows) != 1 {
				t.Fatalf("creating nested objects: %v", created)
			}
			ids := created.Rows[0].Values
			if len(ids) != 3 || ids[2].GetGraphIdText() == "" {
				t.Fatalf("missing IDs: %v", ids)
			}
			if op := query(moves[1]); len(op.Rows) != 1 || op.Rows[0].Values[0].GetStringValue() != "Verify" {
				t.Fatalf("unexpected verification: %v", op)
			}
			checkDepth := func(names ...string) {
				t.Helper()
				levels := query(moves[2])
				if len(levels.Rows) != len(names) {
					t.Fatalf("nested owners: %v", levels)
				}
				for i, name := range names {
					v := levels.Rows[i].Values
					if len(v) != 3 || v[0].GetStringValue() != name || v[1].GetInteger() != int64(i+1) || v[2].GetGraphIdText() != ids[2].GetGraphIdText() {
						t.Fatalf("wrong owner at depth %d: %v", i+1, v)
					}
				}
			}
			checkDepth("Verify", "Pay")
			move := strings.NewReplacer("edge-1:1", ids[0].GetGraphIdText(), "edge-2:1", ids[1].GetGraphIdText(), "node-4:1", ids[2].GetGraphIdText()).Replace(moves[3])
			query(move)
			checkDepth("Pay")
		})
	}
}

// Run the Markdown examples themselves so edits to the published queries are tested.
func guideExamples(t *testing.T, name string, count int) (string, []string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", name))
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.ReplaceAll(string(data), "\r\n", "\n")
	blocks := regexp.MustCompile("(?ms)^```text\n(.*?)\n```$").FindAllStringSubmatch(doc, -1)
	if len(blocks) != count {
		t.Fatalf("%s: found %d query blocks, want %d", name, len(blocks), count)
	}
	var queries []string
	for _, block := range blocks {
		queries = append(queries, block[1])
	}
	return doc, queries
}

func checkPaymentTables(t *testing.T, doc string, paths, steps *pb.QueryRows) {
	t.Helper()
	if !slices.Equal(paths.Columns, []string{"hops", "route"}) || len(paths.Rows) != 2 {
		t.Fatalf("API-to-bank paths: %v", paths)
	}
	for i, row := range paths.Rows {
		v := row.Values
		if len(v) != 2 || v[0].GetInteger() != int64(i+3) {
			t.Fatalf("unexpected hop count: %v", row)
		}
		var route []string
		for _, node := range v[1].GetList().GetValues() {
			route = append(route, node.GetStringValue())
		}
		line := fmt.Sprintf("| %d | %s |", v[0].GetInteger(), strings.Join(route, " → "))
		if len(route) != i+4 || !strings.Contains(doc, line) {
			t.Fatalf("route differs from example: %s", line)
		}
	}
	if !slices.Equal(steps.Columns, []string{"payment_ms", "operation", "step_ms"}) || len(steps.Rows) != 1 {
		t.Fatalf("payment steps: %v", steps)
	}
	v := steps.Rows[0].Values
	if len(v) != 3 || v[0].GetInteger() != 84 || v[2].GetInteger() != 41 {
		t.Fatalf("unexpected latency: %v", steps)
	}
	line := fmt.Sprintf("| %d | %s | %d |", v[0].GetInteger(), v[1].GetStringValue(), v[2].GetInteger())
	if !strings.Contains(doc, line) {
		t.Fatalf("verification differs from example: %s", line)
	}
}
