package queryexec

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"metagraph-db/internal/testsupport"
	"metagraph-db/lib/db/dataaccess/commands"
	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	repo "metagraph-db/lib/db/repositories"
	"metagraph-db/lib/query"
)

func writePlan(t *testing.T, text string) *query.Plan {
	t.Helper()
	p, err := query.Compile("WRITE { "+text+" }", nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestParallelCreatesCommitOutOfOrder(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db := openQueryModelDatabase(t, layout)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			p := writePlan(t, "CREATE NODE AS n; UPDATE n SET k = 1; RETURN n._id")
			first, err := ExecutePlanChecked(ctx, db, p, func(a Result) error {
				b, err := ExecutePlan(ctx, db, p)
				if err != nil {
					return err
				}
				if a.Rows[0][0].GraphID.EntityId != 1 || b.Rows[0][0].GraphID.EntityId != 2 {
					return fmt.Errorf("IDs %v %v", a, b)
				}
				ids, err := testsupport.RecordIDs(db.NodeRepo)
				if err != nil || len(ids) != 1 || ids[0] != b.Rows[0][0].GraphID {
					return fmt.Errorf("visible nodes %v: %v", ids, err)
				}
				return nil
			})
			if err != nil || len(first.Rows) != 1 {
				t.Fatalf("parallel create: %v, %v", first, err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			reopened, err := database.NewMetagraphDB(db.Config)
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			c, err := ExecutePlan(ctx, reopened, p)
			if err != nil || c.Rows[0][0].GraphID.EntityId <= 2 {
				t.Fatalf("after reopen: %v %v", c, err)
			}
			attrs, err := testsupport.RecordIDs(reopened.AttributeRepo)
			if err != nil || len(attrs) != 3 {
				t.Fatalf("attributes after reopen: %v %v", attrs, err)
			}
		})
	}
}

func TestConcurrentEdgeAndNodeDeletion(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		for _, compact := range []bool{false, true} {
			for _, deleteFirst := range []bool{false, true} {
				for _, direct := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s/compact=%t/deleteFirst=%t/direct=%t", layout, compact, deleteFirst, direct), func(t *testing.T) {
						db := openQueryModelWithKeys(t, layout, compact)
						ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
						defer cancel()
						if _, err := ExecutePlan(ctx, db, writePlan(t, "CREATE NODE AS a; CREATE NODE AS b;")); err != nil {
							t.Fatal(err)
						}
						a, b := fixtureID(graphid.ENTITY_TYPE_NODE, 1), fixtureID(graphid.ENTITY_TYPE_NODE, 2)
						from, err := db.NodeRepo.GetByID(a)
						if err != nil {
							t.Fatal(err)
						}
						to, err := db.NodeRepo.GetByID(b)
						if err != nil {
							t.Fatal(err)
						}
						edge := entities.NewEdge(from, to)
						edge.Id = fixtureID(graphid.ENTITY_TYPE_EDGE, 1)
						create := writePlan(t, "CREATE EDGE FROM NODE('node-1:1') TO NODE('node-2:1') AS e;")
						remove := writePlan(t, "DELETE NODE('node-1:1');")
						first, second := create, remove
						if deleteFirst {
							first, second = second, first
						}
						done := make(chan error, 1)
						_, err = ExecutePlanChecked(ctx, db, first, func(Result) error {
							started := make(chan struct{})
							go func() {
								close(started)
								if !direct {
									_, err := ExecutePlan(ctx, db, second)
									done <- err
								} else if deleteFirst {
									done <- db.EdgeRepo.Set(edge)
								} else {
									done <- db.NodeRepo.Delete(a)
								}
							}()
							<-started
							select {
							case err := <-done:
								return fmt.Errorf("conflicting write finished before commit: %v", err)
							case <-time.After(15 * time.Millisecond):
								return nil
							}
						})
						if err != nil {
							t.Fatal(err)
						}
						select {
						case err = <-done:
						case <-ctx.Done():
							t.Fatal(ctx.Err())
						}
						var missing repo.ErrEntityNotFound
						if deleteFirst {
							if !errors.Is(err, ErrWriteTarget) && !errors.As(err, &missing) {
								t.Fatalf("expected missing endpoint, got %v", err)
							}
						} else if err != nil {
							t.Fatal(err)
						}
						if _, err := db.NodeRepo.GetByID(a); !errors.As(err, &missing) {
							t.Fatalf("deleted node: %v", err)
						}
						if _, err := db.NodeRepo.GetByID(b); err != nil {
							t.Fatal(err)
						}
						if edges, err := testsupport.RecordIDs(db.EdgeRepo); err != nil || len(edges) != 0 {
							t.Fatalf("edges: %v %v", edges, err)
						}
						if ids, err := db.EdgeRepo.GetEdgeIdsFrom(a); err != nil || len(ids) != 0 {
							t.Fatalf("outgoing: %v %v", ids, err)
						}
						if ids, err := db.EdgeRepo.GetEdgeIdsTo(b); err != nil || len(ids) != 0 {
							t.Fatalf("incoming: %v %v", ids, err)
						}
					})
				}
			}
		}
	}
}

func TestStandaloneCommandRespectsWriteLocks(t *testing.T) {
	db := openQueryModelDatabase(t, "blocks")
	ctx := context.Background()
	if _, err := ExecutePlan(ctx, db, writePlan(t, "CREATE NODE AS a; CREATE NODE AS b;")); err != nil {
		t.Fatal(err)
	}
	cmd := commands.CreateEdge{NodeFromId: fixtureID(graphid.ENTITY_TYPE_NODE, 1), NodeToId: fixtureID(graphid.ENTITY_TYPE_NODE, 2)}
	rollback := errors.New("rollback")
	_, err := ExecutePlanChecked(ctx, db, writePlan(t, "DELETE NODE('node-1:1');"), func(Result) error {
		wait, stop := context.WithTimeout(ctx, 25*time.Millisecond)
		defer stop()
		if err := cmd.Execute(db, wait); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("edge did not wait for node: %v", err)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	if err := cmd.Execute(db, ctx); err != nil {
		t.Fatal(err)
	}
	if ids, err := db.EdgeRepo.GetEdgeIdsFrom(cmd.NodeFromId); err != nil || len(ids) != 1 || ids[0] != cmd.Result.Id {
		t.Fatalf("edges after rollback %v, %v", ids, err)
	}
}

func TestConcurrentWritesOppositeOrder(t *testing.T) {
	db := openQueryModelDatabase(t, "blocks")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	setup := writePlan(t, "CREATE NODE AS a; CREATE NODE AS b; UPDATE a SET k = 0; UPDATE b SET k = 0;")
	if _, err := ExecutePlan(ctx, db, setup); err != nil {
		t.Fatal(err)
	}
	const clients = 8
	start := make(chan struct{})
	done := make(chan error, clients)
	for n := 1; n <= clients; n++ {
		first, second := 1, 2
		if n%2 == 0 {
			first, second = second, first
		}
		p := writePlan(t, fmt.Sprintf("UPDATE NODE('node-%d:1') SET k = %d; UPDATE NODE('node-%d:1') SET k = %d;", first, n, second, n))
		go func() {
			<-start
			checks := 0
			_, err := ExecutePlanChecked(ctx, db, p, func(Result) error { checks++; return nil })
			if err == nil && checks != 1 {
				err = fmt.Errorf("response checked %d times", checks)
			}
			done <- err
		}()
	}
	close(start)
	for range clients {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	var last int64
	seen := 0
	for _, id := range []graphid.EntityId{1, 2} {
		err := db.VisitAttributes(fixtureID(graphid.ENTITY_TYPE_NODE, id), func(attr *entities.Attribute) (bool, error) {
			seen++
			value := attr.Value.(int64)
			if value == 0 || (id == 2 && last != value) {
				t.Errorf("inconsistent attributes: %d and %d", last, value)
			}
			last = value
			return true, nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if seen != 2 {
		t.Fatal("missing updates")
	}
}

func TestExplicitGraphIDIsNotOverwritten(t *testing.T) {
	db := openQueryModelDatabase(t, "keys")
	node := entities.NewNode()
	node.Id = fixtureID(graphid.ENTITY_TYPE_NODE, 1)
	if err := db.NodeRepo.Set(node); err != nil {
		t.Fatal(err)
	}
	got, err := ExecutePlan(context.Background(), db, writePlan(t, "CREATE NODE AS n; RETURN n._id"))
	if err != nil || got.Rows[0][0].GraphID.EntityId != 2 {
		t.Fatalf("auto ID after direct insert: %v, %v", got, err)
	}
}

func TestDirectAttributeUpdatesReloadOwner(t *testing.T) {
	db := openQueryModelDatabase(t, "blocks")
	ctx := context.Background()
	p := writePlan(t, "CREATE NODE AS n; RETURN n._id")
	got, err := ExecutePlan(ctx, db, p)
	if err != nil {
		t.Fatal(err)
	}
	id := got.Rows[0][0].GraphID
	stale, err := db.NodeRepo.GetByID(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ExecutePlan(ctx, db, writePlan(t, "UPDATE NODE('node-1:1') SET first = 1;")); err != nil {
		t.Fatal(err)
	}
	attr := entities.NewAttribute("second", entities.AttributeTypeInt, int64(2), nil, nil, stale)
	if err := db.Attribute_SetToEntity(stale, attr, ctx); err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		var names string
		err := db.VisitAttributes(id, func(a *entities.Attribute) (bool, error) { names += string(a.Name) + " "; return true, nil })
		if err != nil || names != want {
			t.Fatalf("attributes %q, want %q: %v", names, want, err)
		}
	}
	check("first second ")
	if err := db.AttributeRepo.Delete(attr.Id); err != nil {
		t.Fatal(err)
	}
	check("first ")
	writer := db.NewAttributeWriter(stale)
	if err := writer.Set("third", entities.AttributeTypeInt, int64(3)); err != nil {
		t.Fatal(err)
	}
	check("first third ")
	if _, err := ExecutePlan(ctx, db, writePlan(t, "UPDATE NODE('node-1:1') SET fourth = 4;")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Set("fifth", entities.AttributeTypeInt, int64(5)); err != nil {
		t.Fatal(err)
	}
	check("first third fourth fifth ")
	if err := db.Attribute_DeleteAll(stale, ctx); err != nil {
		t.Fatal(err)
	}
	check("")
}

// Each outer request remains uncommitted while the inner one commits.
// The underlying endpoints are shared, but the physical index keys differ.
func TestIndependentIndexWritesShareOwner(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			db := openQueryModelDatabase(t, layout)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			run := func(text string) error { _, err := ExecutePlan(ctx, db, writePlan(t, text)); return err }
			if err := run("CREATE NODE AS a; CREATE NODE AS b; CREATE NODE AS c; CREATE FRAGMENT FOR a AS f;"); err != nil {
				t.Fatal(err)
			}
			// Fill the ID gap explicitly to put both memberships in different blocks.
			node := entities.NewNode()
			node.Id = fixtureID(graphid.ENTITY_TYPE_NODE, 257)
			if err := db.NodeRepo.Set(node); err != nil {
				t.Fatal(err)
			}
			_, err := ExecutePlanChecked(ctx, db, writePlan(t, "ADD NODE('node-2:1') TO FRAGMENT('fragment-1:1');"), func(Result) error {
				return run("ADD NODE('node-257:1') TO FRAGMENT('fragment-1:1');")
			})
			if err != nil {
				t.Fatal(err)
			}
			members, err := db.FragmentRepo.GetNodeIds(fixtureID(graphid.ENTITY_TYPE_FRAGMENT, 1))
			if err != nil || len(members) != 2 {
				t.Fatalf("members=%v err=%v", members, err)
			}
			// Two outgoing edges can be prepared together. Move the allocator
			// across a packed block boundary while the first edge is staged.
			_, err = ExecutePlanChecked(ctx, db, writePlan(t, "CREATE EDGE FROM NODE('node-1:1') TO NODE('node-2:1') AS e;"), func(Result) error {
				if err := db.WithStorageRequest(ctx, true, func(w *database.MetagraphDb) error {
					for range 255 {
						if _, err := w.GetNewAutoIncGraphId(graphid.ENTITY_TYPE_EDGE); err != nil {
							return err
						}
					}
					return nil
				}); err != nil {
					return err
				}
				return run("CREATE EDGE FROM NODE('node-1:1') TO NODE('node-3:1') AS e;")
			})
			if err != nil {
				t.Fatal(err)
			}
			edges, err := db.EdgeRepo.GetEdgeIdsFrom(fixtureID(graphid.ENTITY_TYPE_NODE, 1))
			if err != nil || len(edges) != 2 || edges[0].EntityId != 1 || edges[1].EntityId != 257 {
				t.Fatalf("edges=%v err=%v", edges, err)
			}
		})
	}
}
