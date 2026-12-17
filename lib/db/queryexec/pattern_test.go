package queryexec

import (
	"context"
	"errors"
	"reflect"

	"testing"

	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
)

func TestFixedPatternScopeAndAttributeSnapshot(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			ctx := context.Background()
			db := openQueryModelDatabase(t, layout)
			nodes := []*entities.Node{entities.NewNode(), entities.NewNode(), entities.NewNode()}
			fragment := entities.NewFragment(nil, nil)
			fragment.SetGraphId(fixtureID(graphid.ENTITY_TYPE_FRAGMENT, 1))
			for i, node := range nodes {
				node.SetGraphId(fixtureID(graphid.ENTITY_TYPE_NODE, graphid.EntityId(i+1)))
			}
			role := entities.NewAttribute("role", entities.AttributeTypeString, "посредник", nil, nil, nodes[1])
			role.SetGraphId(fixtureID(graphid.ENTITY_TYPE_ATTRIBUTE, 1))
			nodes[1].SetFirstAttributeId(role.GraphId())
			edges := []*entities.Edge{entities.NewEdge(nodes[0], nodes[1]), entities.NewEdge(nodes[1], nodes[2]), entities.NewEdge(nodes[0], nodes[2])}
			for i, edge := range edges {
				edge.SetGraphId(fixtureID(graphid.ENTITY_TYPE_EDGE, graphid.EntityId(i+1)))
			}
			if err := db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
				if err := write.FragmentRepo.Set(fragment); err != nil {
					return err
				}
				for _, node := range nodes {
					if err := write.NodeRepo.Set(node); err != nil {
						return err
					}
					if err := write.FragmentRepo.AddNodeInclusion(fragment.Id, node.Id); err != nil {
						return err
					}
				}
				for _, edge := range edges {
					if err := write.EdgeRepo.Set(edge); err != nil {
						return err
					}
				}
				for _, edge := range edges[:2] {
					if err := write.FragmentRepo.AddEdgeInclusion(fragment.Id, edge.Id); err != nil {
						return err
					}
				}
				return write.AttributeRepo.Set(role)
			}); err != nil {
				t.Fatal(err)
			}
			plan, err := query.Compile(`FROM NODE($root) AS a IN FRAGMENT FRAGMENT_BY_ID($scope) {
				MATCH (a)-[e]->(b {role: 'посредник'})-[f]->(c), (a)-[g]->(c)
				WHERE a._id <> b._id AND b._id <> c._id AND a._id <> c._id
			} RETURN g._id`, map[string]uint64{"root": nodes[0].Id.Marshall(), "scope": fragment.Id.Marshall()})
			if err != nil {
				t.Fatal(err)
			}
			result, err := ExecutePlan(ctx, db, plan)
			if err != nil || len(result.Rows) != 0 {
				t.Fatalf("ребро вне области: %v, %v", result, err)
			}
			if err := db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
				return write.FragmentRepo.AddEdgeInclusion(fragment.Id, edges[2].Id)
			}); err != nil {
				t.Fatal(err)
			}
			if err := db.WithStorageRequest(ctx, false, func(snapshot *database.MetagraphDb) error {
				if err := db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
					role.Value = "другая роль"
					return write.AttributeRepo.Set(role)
				}); err != nil {
					return err
				}
				exec := execution{ctx: ctx, db: snapshot}
				result, err := exec.execute(plan)
				want := []Cell{{Type: query.TYPE_GRAPH_ID, GraphID: edges[2].Id}}
				if err != nil || len(result.Rows) != 1 || !reflect.DeepEqual(result.Rows[0], want) {
					t.Fatalf("старый снимок: %v, %v, ожидалась строка %v", result, err, want)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			result, err = ExecutePlan(ctx, db, plan)
			if err != nil || len(result.Rows) != 0 {
				t.Fatalf("новый снимок: %v, %v", result, err)
			}
			if err := db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
				return write.AttributeRepo.Delete(role.GraphId())
			}); err != nil {
				t.Fatal(err)
			}
			result, err = ExecutePlan(ctx, db, plan)
			if !errors.Is(err, ErrData) || len(result.Rows) != 0 {
				t.Fatalf("потерянная запись атрибута: %v, %v", result, err)
			}
		})
	}
}
