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

func TestShopDemoQueries(t *testing.T) {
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
			seed, err := seeds.ReadFile("demo" + tc.suffix + ".mdb")
			if err != nil {
				t.Fatal(err)
			}
			query(string(seed))

			readme, examples := demoExamples(t, "README"+tc.suffix+".md", 5)
			payment, details := demoExamples(t, "docs/payment"+tc.suffix+".md", 3)
			const scan = "FROM METAGRAPH AS x RETURN x"
			if !strings.Contains(readme, "`"+scan+"`") {
				t.Fatal("missing Workspace query in README")
			}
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
				t.Fatal("missing shop, bank or payment in the demo graph")
			}

			steps := query(examples[0])
			bankOwner := query(examples[1])
			if !slices.Equal(bankOwner.Columns, []string{"operation"}) || len(bankOwner.Rows) != 1 ||
				bankOwner.Rows[0].Values[0].GetStringValue() != tc.payment ||
				!strings.Contains(readme, "operation = "+tc.payment) {
				t.Fatalf("bank owner differs from README: %v", bankOwner)
			}
			checkDemoTables(t, readme, query(examples[2]), steps)

			created := query(examples[3])
			if !slices.Equal(created.Columns, []string{"eventId"}) || len(created.Rows) != 1 ||
				created.Rows[0].Values[0].GetGraphIdText() == "" {
				t.Fatalf("expected the new event ID: %v", created)
			}
			levels := query(examples[4])
			if !slices.Equal(levels.Columns, []string{"operation", "depth"}) || len(levels.Rows) != 2 {
				t.Fatalf("nested owners: %v", levels)
			}
			for i, name := range []string{"Pack", "Delivery"} {
				values := levels.Rows[i].Values
				if len(values) != 2 || values[0].GetStringValue() != name || values[1].GetInteger() != int64(i+1) ||
					!strings.Contains(readme, fmt.Sprintf("| %s | %d |", name, i+1)) {
					t.Fatalf("unexpected owner at depth %d: %v", i+1, values)
				}
			}
			checkDemoTables(t, payment, query(details[0]), query(details[1]))

			// The two fragments share the same bank. Their order is unspecified.
			membership := query(details[2])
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
		})
	}
}

// Run the Markdown examples themselves so edits to the published queries are tested.
func demoExamples(t *testing.T, name string, count int) (string, []string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", name))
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

func checkDemoTables(t *testing.T, doc string, paths, steps *pb.QueryRows) {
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
