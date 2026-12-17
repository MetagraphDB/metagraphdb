package tests

import (
	"context"
	"fmt"
	"testing"

	"metagraph-db/lib/config"
	db "metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"

	log "github.com/sirupsen/logrus"
)

func init() {
	log.SetLevel(log.WarnLevel)
}

// newBenchMetagraphDB creates a MetagraphDb for benchmarks.
func newBenchMetagraphDB(b *testing.B) *db.MetagraphDb {
	b.Helper()

	conf := &config.Config{System: config.SystemConfig{
		PebbleDir: b.TempDir(), PebbleLayout: "blocks", MachineID: 1,
	}}

	mdb, err := db.NewMetagraphDB(conf)
	if err != nil {
		b.Fatalf("Failed to create metagraph db: %v", err)
	}

	return mdb
}

// setupStarGraph creates a hub node with numEdges outgoing edges to separate leaf nodes.
// Returns the hub node.
func setupStarGraph(b *testing.B, mdb *db.MetagraphDb, numEdges int) *entities.Node {
	b.Helper()
	ctx := context.Background()

	hub := entities.NewNode()
	if err := mdb.Node_Set(hub, ctx); err != nil {
		b.Fatalf("Failed to create hub node: %v", err)
	}

	for i := 0; i < numEdges; i++ {
		leaf := entities.NewNode()
		if err := mdb.Node_Set(leaf, ctx); err != nil {
			b.Fatalf("Failed to create leaf node %d: %v", i, err)
		}

		edge := entities.NewEdge(hub, leaf)
		if err := mdb.Edge_Set(edge, ctx); err != nil {
			b.Fatalf("Failed to create edge %d: %v", i, err)
		}
	}

	return hub
}

// BenchmarkNodeFetchEdges measures Node_FetchEdges performance with varying edge counts.
// The key metric: time should scale with node degree, NOT total edges in DB.
func BenchmarkNodeFetchEdges(b *testing.B) {
	for _, numEdges := range []int{10, 50, 100, 500} {
		b.Run(fmt.Sprintf("edges=%d", numEdges), func(b *testing.B) {
			mdb := newBenchMetagraphDB(b)
			defer mdb.Close()

			hub := setupStarGraph(b, mdb, numEdges)
			ctx := context.Background()

			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				// Reset so each iteration re-fetches
				hub.EdgesFetched = false

				if err := mdb.Node_FetchEdges(hub, ctx); err != nil {
					b.Fatalf("Node_FetchEdges failed: %v", err)
				}
			}
		})
	}
}
