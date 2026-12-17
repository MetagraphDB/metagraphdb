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

func TestFragmentMemberPropertyBatches(t *testing.T) {
	const prefix = "FROM FRAGMENT_BY_ID($root) AS f MATCH MEMBER m IN FRAGMENT f "
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			ctx := context.Background()
			db, fragments := queryFixture(t, layout)
			root := fragments[0].Id
			const entityCount = 2*memberPropertyBatchSize + 7
			err := db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
				var nextID graphid.EntityId = 1
				setProperties := func(entity entities.MetaEntity, number int64) error {
					first := entities.NewAttribute("score", entities.AttributeTypeInt, number, nil, nil, entity)
					first.SetGraphId(fixtureID(graphid.ENTITY_TYPE_ATTRIBUTE, nextID))
					middle := entities.NewAttribute("label", entities.AttributeTypeString, "текст", first, nil, entity)
					middle.SetGraphId(fixtureID(graphid.ENTITY_TYPE_ATTRIBUTE, nextID+1))
					last := entities.NewAttribute("_properties", entities.AttributeTypeInt, int64(123), middle, nil, entity)
					last.SetGraphId(fixtureID(graphid.ENTITY_TYPE_ATTRIBUTE, nextID+2))
					first.SetNextAttribute(middle)
					middle.SetNextAttribute(last)
					entity.SetFirstAttributeId(first.Id)
					nextID += 3
					if err := write.AttributeRepo.Set(first); err != nil {
						return err
					}
					if err := write.AttributeRepo.Set(middle); err != nil {
						return err
					}
					return write.AttributeRepo.Set(last)
				}
				for i := range entityCount {
					node := entities.NewNode()
					node.SetGraphId(fixtureID(graphid.ENTITY_TYPE_NODE, graphid.EntityId(i+10)))
					if err := setProperties(node, int64(i)); err != nil {
						return err
					}
					if err := write.NodeRepo.Set(node); err != nil {
						return err
					}
					if err := write.FragmentRepo.AddNodeInclusion(root, node.Id); err != nil {
						return err
					}
				}
				edge, err := write.EdgeRepo.GetByID(fixtureID(graphid.ENTITY_TYPE_EDGE, 1))
				if err != nil {
					return err
				}
				if err := setProperties(edge, -1); err != nil {
					return err
				}
				return write.EdgeRepo.Set(edge)
			})
			if err != nil {
				t.Fatal(err)
			}

			params := map[string]uint64{"root": root.Marshall()}
			for _, test := range []struct {
				text     string
				batch    bool
				wantLess bool
			}{
				{"RETURN m._id, m.score", true, true},
				{"RETURN m._id, m.score, m.label, m.absent, m.label AS copy", true, true},
				{"RETURN m._id, m._properties, m.score", true, true},
				{"RETURN m._id, m._properties", true, false},
				{"RETURN m._id, m._properties, m.'_properties' AS user_property", true, true},
				{"RETURN m._id", false, false},
				{"RETURN m._id, m.score LIMIT 1", false, false},
			} {
				t.Run(test.text, func(t *testing.T) {
					plan, err := query.Compile(prefix+test.text, params)
					if err != nil {
						t.Fatal(err)
					}
					if got := strings.Contains(plan.Explain().Physical, "BatchMemberProperties"); got != test.batch {
						t.Fatalf("unexpected plan: %+v", plan.Explain())
					}
					err = db.WithStorageRequest(ctx, false, func(snapshot *database.MetagraphDb) error {
						scalar := execution{ctx: ctx, db: snapshot}
						want, err := scalar.execute(plan)
						if err != nil {
							return err
						}
						batch := execution{ctx: ctx, db: snapshot, readOnly: true}
						got, err := batch.execute(plan)
						if err != nil {
							return err
						}
						if !reflect.DeepEqual(got, want) {
							t.Fatalf("batched result differs from scalar result (%d and %d rows)", len(got.Rows), len(want.Rows))
						}
						if strings.Contains(test.text, "AS user_property") {
							for _, row := range got.Rows {
								id := row[0].GraphID
								bag, quoted := row[1], row[2]
								if bag.Type != query.TYPE_PROPERTIES || bag.Null || bag.Properties == nil {
									t.Fatalf("expected a property bag for %v, got %+v", id, bag)
								}
								if id == fixtureID(graphid.ENTITY_TYPE_NODE, 1) {
									if len(bag.Properties.Values) != 0 || !quoted.Null {
										t.Fatalf("member without attributes: %+v", row)
									}
									continue
								}
								if len(bag.Properties.Values) != 3 || bag.Properties.Values["label"].String != "текст" ||
									quoted.Type != query.TYPE_INTEGER || quoted.Int64 != 123 ||
									!reflect.DeepEqual(quoted, bag.Properties.Values["_properties"]) {
									t.Fatalf("expected complete and quoted properties for %v, got %+v", id, row)
								}
							}
						}
						if test.wantLess && batch.work >= scalar.work {
							t.Fatalf("batched work = %d, scalar work = %d", batch.work, scalar.work)
						}
						return nil
					})
					if err != nil {
						t.Fatal(err)
					}
				})
			}

			plan, err := query.Compile(prefix+"RETURN m._id, m.score", params)
			if err != nil {
				t.Fatal(err)
			}
			db.Config.System.QueryResultMaxBytes = 128
			if _, err := ExecutePlan(ctx, db, plan); !errors.Is(err, ErrBudget) {
				t.Fatalf("response size limit: %v", err)
			}
			bag, err := query.Compile(prefix+"RETURN m._id, m._properties", params)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ExecutePlan(ctx, db, bag); !errors.Is(err, ErrBudget) {
				t.Fatalf("property bag response size limit: %v", err)
			}
			db.Config.System.QueryResultMaxBytes = 0
			if err := db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
				return write.AttributeRepo.Delete(fixtureID(graphid.ENTITY_TYPE_ATTRIBUTE, 2))
			}); err != nil {
				t.Fatal(err)
			}
			if _, err := ExecutePlan(ctx, db, plan); !errors.Is(err, ErrData) {
				t.Fatalf("missing tail after the projected attribute: %v", err)
			}
		})
	}
}
