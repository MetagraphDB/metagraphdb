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

func TestMemberProbeReusesValidatedMembers(t *testing.T) {
	ctx := context.Background()
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db, fragments := queryFixture(t, layout)
			inner := fragments[1].Id
			node := fixtureID(graphid.ENTITY_TYPE_NODE, 1)
			if err := db.WithStorageRequest(ctx, true, func(w *database.MetagraphDb) error {
				if err := w.FragmentRepo.AddNodeInclusion(inner, node); err != nil {
					return err
				}
				return w.FragmentRepo.AddNodeInclusion(fragments[0].Id, fixtureID(graphid.ENTITY_TYPE_NODE, 3))
			}); err != nil {
				t.Fatal(err)
			}
			const text = "FROM FRAGMENT_BY_ID($f) AS f MATCH MEMBER m IN FRAGMENT f " +
				"WHERE EXISTS { MATCH MEMBER n IN FRAGMENT FRAGMENT_BY_ID($g) WHERE m._id = n._id } AND m._id = m._id RETURN m._id"
			plan, err := query.Compile(text, map[string]uint64{"f": fragments[0].Id.Marshall(), "g": inner.Marshall()})
			if err != nil {
				t.Fatal(err)
			}
			err = db.WithStorageRequest(ctx, false, func(snapshot *database.MetagraphDb) error {
				plain := execution{ctx: ctx, db: snapshot}
				want, err := plain.execute(plan)
				if err != nil {
					return err
				}
				indexed := execution{ctx: ctx, db: snapshot, readOnly: true}
				got, err := indexed.execute(plan)
				if err != nil {
					return err
				}
				if !reflect.DeepEqual(got, want) || len(got.Rows) != 1 || got.Rows[0][0].GraphID != node ||
					indexed.work >= plain.work {
					t.Fatalf("indexed result/work = %v/%d, plain = %v/%d", got, indexed.work, want, plain.work)
				}
				probe := indexed.memberProbes[inner]
				if probe == nil || !probe.complete || len(probe.members) != 2 {
					t.Fatal("expected a complete membership probe")
				}
				for _, budget := range []int{indexed.work - 1, indexed.work} {
					limited := execution{ctx: ctx, db: snapshot, readOnly: true, work: maxWork - budget}
					_, err := limited.execute(plan)
					if (budget < indexed.work && !errors.Is(err, ErrBudget)) || (budget == indexed.work && err != nil) {
						t.Fatalf("budget %d: %v", budget, err)
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestMemberProbeKeepsExistsShortCircuit(t *testing.T) {
	ctx := context.Background()
	db, fragments := queryFixture(t, "blocks")
	root := fragments[0].Id
	inner := fragments[1].Id
	node := fixtureID(graphid.ENTITY_TYPE_NODE, 1)
	missingEdge := fixtureID(graphid.ENTITY_TYPE_EDGE, 100)
	if err := db.WithStorageRequest(ctx, true, func(w *database.MetagraphDb) error {
		if err := w.FragmentRepo.AddNodeInclusion(inner, node); err != nil {
			return err
		}
		return w.FragmentRepo.AddEdgeInclusion(inner, missingEdge)
	}); err != nil {
		t.Fatal(err)
	}
	const text = "FROM FRAGMENT_BY_ID($f) AS f MATCH MEMBER m IN FRAGMENT f " +
		"WHERE EXISTS { MATCH MEMBER n IN FRAGMENT FRAGMENT_BY_ID($g) WHERE n._id = m._id } AND m._id = m._id RETURN m._id"
	parameters := map[string]uint64{"f": root.Marshall(), "g": inner.Marshall()}
	limited, err := query.Compile(text+" LIMIT 1", parameters)
	if err != nil {
		t.Fatal(err)
	}
	result, err := ExecutePlan(ctx, db, limited)
	if err != nil || len(result.Rows) != 1 || result.Rows[0][0].GraphID != node {
		t.Fatalf("early match: %v, %v", result, err)
	}
	full, err := query.Compile(text, parameters)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ExecutePlan(ctx, db, full); !errors.Is(err, ErrData) {
		t.Fatalf("expected the scan to reach the corrupt record, got %v", err)
	}
}

func TestIndexedIntersectionSkipsDisjointRanges(t *testing.T) {
	ctx := context.Background()
	db, fragments := queryFixture(t, "blocks")
	first, second := fragments[3].Id, fragments[4].Id
	if err := db.WithStorageRequest(ctx, true, func(w *database.MetagraphDb) error {
		for i := range 5_200 {
			node := entities.NewNode()
			node.SetGraphId(fixtureID(graphid.ENTITY_TYPE_NODE, graphid.EntityId(i+100)))
			if err := w.NodeRepo.Set(node); err != nil {
				return err
			}
			fragment := second
			if i < 200 {
				fragment = first
			}
			if err := w.FragmentRepo.AddNodeInclusion(fragment, node.Id); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]graphid.GraphID{{first, second}, {second, first}} {
		plan, err := query.Compile("FROM FRAGMENT_BY_ID($f) AS f MATCH MEMBER m IN FRAGMENT f "+
			"WHERE EXISTS { MATCH MEMBER n IN FRAGMENT FRAGMENT_BY_ID($g) WHERE m._id = n._id } RETURN m._id",
			map[string]uint64{"f": pair[0].Marshall(), "g": pair[1].Marshall()})
		if err != nil {
			t.Fatal(err)
		}
		err = db.WithStorageRequest(ctx, false, func(snapshot *database.MetagraphDb) error {
			indexed := execution{ctx: ctx, db: snapshot, readOnly: true, workBudget: 400}
			result, err := indexed.execute(plan)
			if err != nil || len(result.Rows) != 0 {
				t.Fatalf("indexed empty intersection: %v, %v", result, err)
			}
			scan := execution{ctx: ctx, db: snapshot, workBudget: 400}
			if _, err := scan.execute(plan); !errors.Is(err, ErrBudget) {
				t.Fatalf("expected the scalar scan to exceed the same budget, got %v", err)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
