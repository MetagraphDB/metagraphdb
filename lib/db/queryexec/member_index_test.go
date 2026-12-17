package queryexec

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
)

func TestFragmentMemberIndexPlans(t *testing.T) {
	const members = "FROM FRAGMENT_BY_ID($root) AS r MATCH MEMBER m IN FRAGMENT r WHERE "
	const intersect = "EXISTS { MATCH MEMBER n IN FRAGMENT FRAGMENT_BY_ID($other) WHERE n._id = m._id }"
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			ctx := context.Background()
			db, fragments := queryFixture(t, layout)
			root, other := fragments[0].Id, fragments[1].Id
			node := fixtureID(graphid.ENTITY_TYPE_NODE, 513)
			edge := fixtureID(graphid.ENTITY_TYPE_EDGE, 1)
			if err := db.WithStorageRequest(ctx, true, func(w *database.MetagraphDb) error {
				if err := w.FragmentRepo.AddEdgeInclusion(other, edge); err != nil {
					return err
				}
				for i := range 512 {
					n := entities.NewNode()
					n.SetGraphId(fixtureID(graphid.ENTITY_TYPE_NODE, graphid.EntityId(i+2)))
					if err := w.NodeRepo.Set(n); err != nil {
						return err
					}
					if err := w.FragmentRepo.AddNodeInclusion(root, n.Id); err != nil {
						return err
					}
				}
				return w.FragmentRepo.AddNodeInclusion(other, node)
			}); err != nil {
				t.Fatal(err)
			}
			for _, test := range []struct {
				name, where, op string
				id              graphid.GraphID
				want            []graphid.GraphID
				budget          int
			}{
				{"node hit", "m._id = $member RETURN m._id LIMIT 1", "SeekMember", node, []graphid.GraphID{node}, 8},
				{"edge hit", "$member = m._id RETURN m._id", "SeekMember", edge, []graphid.GraphID{edge}, 8},
				{"miss", "m._id = $member RETURN m._id LIMIT 1", "SeekMember", fixtureID(graphid.ENTITY_TYPE_NODE, 999), nil, 8},
				{"non-member kind", "m._id = $member RETURN m._id", "SeekMember", root, nil, 8},
				{"intersection", intersect + " RETURN m._id", "IntersectMembers", node, []graphid.GraphID{node, fixtureID(graphid.ENTITY_TYPE_NODE, 2), edge}, 300},
				{"intersection with limit", intersect + " RETURN m._id LIMIT 1", "", node, []graphid.GraphID{node}, 4096},
			} {
				t.Run(test.name, func(t *testing.T) {
					plan, err := query.Compile(members+test.where, map[string]uint64{"root": root.Marshall(), "other": other.Marshall(), "member": test.id.Marshall()})
					if err != nil {
						t.Fatal(err)
					}
					explain := plan.Explain()
					if index := strings.Contains(explain.Physical, "SeekMember") || strings.Contains(explain.Physical, "IntersectMembers"); index != (test.op != "") || (index && (!strings.Contains(explain.Physical, test.op) || strings.Contains(explain.Logical, test.op))) {
						t.Fatalf("unexpected plan: %+v", explain)
					}
					err = db.WithStorageRequest(ctx, false, func(snapshot *database.MetagraphDb) error {
						indexed := execution{ctx: ctx, db: snapshot, readOnly: true, workBudget: test.budget}
						fast, err := indexed.execute(plan)
						if err != nil {
							return err
						}
						scan := execution{ctx: ctx, db: snapshot}
						slow, err := scan.execute(plan)
						if err != nil {
							return err
						}
						var ids []graphid.GraphID
						for _, row := range fast.Rows {
							ids = append(ids, row[0].GraphID)
						}
						if !reflect.DeepEqual(fast, slow) || !reflect.DeepEqual(ids, test.want) {
							t.Fatalf("indexed %v, scan %v, want IDs %v", fast, slow, test.want)
						}
						if test.op != "" && indexed.work >= scan.work {
							t.Fatalf("indexed work %d, scan work %d", indexed.work, scan.work)
						}
						return nil
					})
					if err != nil {
						t.Fatal(err)
					}
				})
			}
			if err := db.WithStorageRequest(ctx, true, func(w *database.MetagraphDb) error {
				return w.NodeRepo.Delete(node)
			}); err != nil {
				t.Fatal(err)
			}
			for _, filter := range []string{"m._id = $member", intersect} {
				plan, err := query.Compile(members+filter+" RETURN m._id", map[string]uint64{"root": root.Marshall(), "other": other.Marshall(), "member": node.Marshall()})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := ExecutePlan(ctx, db, plan); !errors.Is(err, ErrData) {
					t.Fatalf("dangling index entry for %s: %v", filter, err)
				}
			}
		})
	}
}
