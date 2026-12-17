package metadb

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
)

func TestQueryPathResponseBudget(t *testing.T) {
	ctx := context.Background()
	db := openQueryTestDatabase(t)
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	const depth = 64
	nodes := make([]*entities.Node, depth+1)
	if err := db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
		for i := range nodes {
			nodes[i] = entities.NewNode()
			nodes[i].SetGraphId(queryFixtureID(graphid.ENTITY_TYPE_NODE, i+1))
			if err := write.NodeRepo.Set(nodes[i]); err != nil {
				return err
			}
		}
		for i := range depth {
			edge := entities.NewEdge(nodes[i], nodes[i+1])
			edge.SetGraphId(queryFixtureID(graphid.ENTITY_TYPE_EDGE, i+1))
			if err := write.EdgeRepo.Set(edge); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	client := newQueryTestClient(t, &MetaDBService{Mdb: db})
	root := nodes[0].Id.Marshall()
	const prefix = "FROM NODE($root) AS a MATCH p = ACYCLIC (a)-->{64}(b) RETURN "
	columns := make([]string, 3000)
	for i := range columns {
		columns[i] = fmt.Sprintf("p AS c%d", i)
	}
	response, err := client.Query(ctx, queryRequest(prefix+strings.Join(columns, ","), root))
	if response != nil || status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("ожидалась ошибка бюджета без ответа, получены %t, %v", response != nil, err)
	}
	response, err = client.Query(ctx, queryRequest(prefix+"p", root))
	rows := response.GetRows().GetRows()
	if err != nil || len(rows) != 1 || len(rows[0].GetValues()) != 1 {
		t.Fatalf("ожидался один полный путь, получены %v, %v", response, err)
	}
	path := rows[0].GetValues()[0].GetPath()
	if len(path.GetNodeIds()) != depth+1 || len(path.GetEdgeIds()) != depth ||
		path.GetNodeIds()[depth] != nodes[depth].Id.Text() {
		t.Fatalf("ответ неполный: %v", path)
	}
}
