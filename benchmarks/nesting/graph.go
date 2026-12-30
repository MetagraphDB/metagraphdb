package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
)

const (
	branches = 32
	fanout   = 32
	width    = branches * fanout
)

func root(i int) int        { return 1 + i*(2*width+1) }
func leaf(i, j int) int     { return root(i) + 1 + width + j }
func edge(i, j int) int     { return 1 + i*2*branches + j }
func fragment(i, j int) int { return 1 + i*(1+2*branches) + j }
func gid(k graphid.EntityType, n int) graphid.GraphID {
	return graphid.GraphID{MachineId: 1, EntityId: graphid.EntityId(n), EntityType: k}
}
func openDB(path, layout string) *database.MetagraphDb {
	db, err := database.NewMetagraphDB(&config.Config{System: config.SystemConfig{MachineID: 1, PebbleDir: path, PebbleLayout: layout, PebbleCacheMiB: 64, PebbleBatchMin: 1}})
	must(err)
	return db
}
func must(err error) {
	if err != nil {
		panic(err)
	}
}

// Create disjoint three-level trees. The timed workload never allocates IDs.
// Both membership indexes and all ordinary edge endpoints are populated.
func seed(path, layout string, roots int) {
	must(os.Mkdir(path, 0700))
	db := openDB(path, layout)
	defer func() { must(db.Close()) }()
	start := time.Now()
	for i := 0; i < roots; i++ {
		must(db.WithStorageRequest(context.Background(), true, func(tx *database.MetagraphDb) error {
			nodes := make([]*entities.Node, 2*width+1)
			frag := func(j int, owner entities.MetaEntity) *entities.Fragment {
				f := entities.NewFragment(nil, nil)
				f.SetGraphId(gid(graphid.ENTITY_TYPE_FRAGMENT, fragment(i, j)))
				f.AssignToEntity(owner)
				owner.SetAssignedFragment(f)
				return f
			}
			for j := range nodes {
				n := entities.NewNode()
				n.SetGraphId(gid(graphid.ENTITY_TYPE_NODE, root(i)+j))
				nodes[j] = n
			}
			top := frag(0, nodes[0])
			for _, n := range nodes {
				if err := tx.NodeRepo.Set(n); err != nil {
					return err
				}
			}
			if err := tx.FragmentRepo.Set(top); err != nil {
				return err
			}
			for _, n := range nodes[1 : width+1] {
				if err := tx.FragmentRepo.AddNodeInclusion(top.Id, n.Id); err != nil {
					return err
				}
			}
			for j := 0; j < branches; j++ {
				parent := top
				for level := 0; level < 2; level++ {
					ix := j*2 + level
					e := entities.NewEdge(nodes[1+ix], nodes[2+ix])
					e.SetGraphId(gid(graphid.ENTITY_TYPE_EDGE, edge(i, ix)))
					f := frag(1+ix, e)
					if err := tx.EdgeRepo.Set(e); err != nil {
						return err
					}
					if err := tx.FragmentRepo.Set(f); err != nil {
						return err
					}
					if err := tx.FragmentRepo.AddEdgeInclusion(parent.Id, e.Id); err != nil {
						return err
					}
					parent = f
				}
				for k := 0; k < fanout; k++ {
					if err := tx.FragmentRepo.AddNodeInclusion(parent.Id, nodes[1+width+j*fanout+k].Id); err != nil {
						return err
					}
				}
			}
			return nil
		}))
		if (i+1)%64 == 0 {
			fmt.Fprintf(os.Stderr, "seeded %d roots in %s\n", i+1, time.Since(start))
		}
	}
}
