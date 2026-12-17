package repositories

import (
	"fmt"
	"math/rand"
	"os"
	"testing"

	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
)

// ============================================================================
// HELPER FUNCTIONS
// ============================================================================

// setupBenchmarkRepo creates a test repository with cleanup function
func setupBenchmarkRepo(b *testing.B) (*FragmentRepository, string, func()) {
	b.Helper()

	tempDir, err := os.MkdirTemp("", "fragment_benchmark_test")
	if err != nil {
		b.Fatalf("Failed to create temp dir: %v", err)
	}

	repo, err := NewFragmentRepository(tempDir)
	if err != nil {
		os.RemoveAll(tempDir)
		b.Fatalf("NewFragmentRepository failed: %v", err)
	}

	cleanup := func() {
		repo.Close()
		os.RemoveAll(tempDir)
	}

	return repo, tempDir, cleanup
}

// createBenchmarkFragment creates a fragment and returns its ID
func createBenchmarkFragment(b *testing.B, repo *FragmentRepository) graphid.GraphID {
	b.Helper()

	fragment := entities.NewFragment(nil, nil)
	fragmentId := graphid.GraphID{
		EntityType: graphid.ENTITY_TYPE_FRAGMENT,
		EntityId:   graphid.EntityId(rand.Int31()),
		MachineId:  1,
	}
	fragment.SetGraphId(fragmentId)

	err := repo.Set(fragment)
	if err != nil {
		b.Fatalf("Failed to create benchmark fragment: %v", err)
	}

	return fragmentId
}

// populateFragmentWithNodes adds N nodes to a fragment and returns their IDs
func populateFragmentWithNodes(b *testing.B, repo *FragmentRepository, fragmentId graphid.GraphID, count int) []graphid.GraphID {
	b.Helper()

	nodeIds := make([]graphid.GraphID, count)

	for i := 0; i < count; i++ {
		nodeId := graphid.GraphID{
			EntityType: graphid.ENTITY_TYPE_NODE,
			EntityId:   graphid.EntityId(i + 1),
			MachineId:  1,
		}

		err := repo.AddNodeInclusion(fragmentId, nodeId)
		if err != nil {
			b.Fatalf("Failed to add node %d: %v", i, err)
		}

		nodeIds[i] = nodeId
	}

	return nodeIds
}

// populateFragmentWithEdges adds N edges to a fragment and returns their IDs
func populateFragmentWithEdges(b *testing.B, repo *FragmentRepository, fragmentId graphid.GraphID, count int) []graphid.GraphID {
	b.Helper()

	edgeIds := make([]graphid.GraphID, count)

	for i := 0; i < count; i++ {
		edgeId := graphid.GraphID{
			EntityType: graphid.ENTITY_TYPE_EDGE,
			EntityId:   graphid.EntityId(i + 1),
			MachineId:  1,
		}

		err := repo.AddEdgeInclusion(fragmentId, edgeId)
		if err != nil {
			b.Fatalf("Failed to add edge %d: %v", i, err)
		}

		edgeIds[i] = edgeId
	}

	return edgeIds
}

// ============================================================================
// NODE BENCHMARKS
// ============================================================================

// BenchmarkNodeExistsInFragment verifies O(1) membership lookup performance.
// Expected: constant time regardless of fragment size due to direct hash map lookup.
func BenchmarkNodeExistsInFragment(b *testing.B) {
	sizes := []int{100, 1000, 10000, 100000}

	for _, size := range sizes {
		// Setup once per size
		repo, _, cleanup := setupBenchmarkRepo(b)
		fragmentId := createBenchmarkFragment(b, repo)
		nodeIds := populateFragmentWithNodes(b, repo, fragmentId, size)
		targetNode := nodeIds[size/2]

		b.Run(fmt.Sprintf("size=%d/exists=true", size), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				exists, err := repo.NodeExistsInFragment(fragmentId, targetNode)
				if err != nil {
					b.Fatalf("NodeExistsInFragment failed: %v", err)
				}
				if !exists {
					b.Fatal("Expected node to exist")
				}
			}
		})

		b.Run(fmt.Sprintf("size=%d/exists=false", size), func(b *testing.B) {
			nonExistentNode := graphid.GraphID{
				EntityType: graphid.ENTITY_TYPE_NODE,
				EntityId:   graphid.EntityId(size + 99999),
				MachineId:  1,
			}
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				exists, err := repo.NodeExistsInFragment(fragmentId, nonExistentNode)
				if err != nil {
					b.Fatalf("NodeExistsInFragment failed: %v", err)
				}
				if exists {
					b.Fatal("Expected node to not exist")
				}
			}
		})

		cleanup()
	}
}

// BenchmarkAddNodeInclusion measures insertion performance.
// Expected: O(1) due to direct membership write.
func BenchmarkAddNodeInclusion(b *testing.B) {
	sizes := []int{100, 1000, 10000, 100000}

	for _, size := range sizes {
		// Setup once per size
		repo, _, cleanup := setupBenchmarkRepo(b)
		fragmentId := createBenchmarkFragment(b, repo)
		_ = populateFragmentWithNodes(b, repo, fragmentId, size)

		b.Run(fmt.Sprintf("size=%d", size), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				newNode := graphid.GraphID{
					EntityType: graphid.ENTITY_TYPE_NODE,
					EntityId:   graphid.EntityId(size + i + 1),
					MachineId:  1,
				}
				b.StartTimer()

				err := repo.AddNodeInclusion(fragmentId, newNode)

				b.StopTimer()
				if err != nil {
					b.Fatalf("AddNodeInclusion failed: %v", err)
				}
				// Remove node to keep fragment size constant
				err = repo.RemoveNodeInclusion(fragmentId, newNode)
				if err != nil {
					b.Fatalf("RemoveNodeInclusion cleanup failed: %v", err)
				}
				b.StartTimer()
			}
		})

		cleanup()
	}
}

// BenchmarkRemoveNodeInclusion measures deletion performance.
// Expected: O(1) due to direct membership lookup.
func BenchmarkRemoveNodeInclusion(b *testing.B) {
	sizes := []int{100, 1000, 10000, 100000}

	for _, size := range sizes {
		// Setup once per size
		repo, _, cleanup := setupBenchmarkRepo(b)
		fragmentId := createBenchmarkFragment(b, repo)
		nodeIds := populateFragmentWithNodes(b, repo, fragmentId, size)
		targetNode := nodeIds[size/2]

		b.Run(fmt.Sprintf("size=%d", size), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				// Re-add the node before each removal
				err := repo.AddNodeInclusion(fragmentId, targetNode)
				if err != nil && err != ErrNodeAlreadyInFragment {
					b.Fatalf("Re-add failed: %v", err)
				}
				b.StartTimer()

				err = repo.RemoveNodeInclusion(fragmentId, targetNode)

				b.StopTimer()
				if err != nil && err != ErrNodeNotInFragment {
					b.Fatalf("RemoveNodeInclusion failed: %v", err)
				}
				b.StartTimer()
			}
		})

		cleanup()
	}
}

// BenchmarkGetNodeIds measures traversal performance.
// Expected: O(n) linear time proportional to number of nodes.
func BenchmarkGetNodeIds(b *testing.B) {
	sizes := []int{100, 1000, 10000, 100000}

	for _, size := range sizes {
		// Setup once per size
		repo, _, cleanup := setupBenchmarkRepo(b)
		fragmentId := createBenchmarkFragment(b, repo)
		_ = populateFragmentWithNodes(b, repo, fragmentId, size)

		b.Run(fmt.Sprintf("size=%d", size), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				nodeIds, err := repo.GetNodeIds(fragmentId)
				if err != nil {
					b.Fatalf("GetNodeIds failed: %v", err)
				}
				if len(nodeIds) != size {
					b.Fatalf("Expected %d nodes, got %d", size, len(nodeIds))
				}
			}
		})

		cleanup()
	}
}

// ============================================================================
// NODE SCALING BENCHMARKS (O(1) VERIFICATION)
// ============================================================================

// BenchmarkAddNodeInclusionScaling measures node insertion performance with
// pre-populated fragments. O(1) is verified when ns/op is flat across sizes.
func BenchmarkAddNodeInclusionScaling(b *testing.B) {
	sizes := []int{10, 100, 1000, 10000}

	for _, size := range sizes {
		repo, _, cleanup := setupBenchmarkRepo(b)
		fragmentId := createBenchmarkFragment(b, repo)
		_ = populateFragmentWithNodes(b, repo, fragmentId, size)

		b.Run(fmt.Sprintf("preload=%d", size), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				newNode := graphid.GraphID{
					EntityType: graphid.ENTITY_TYPE_NODE,
					EntityId:   graphid.EntityId(size + i + 1),
					MachineId:  1,
				}
				b.StartTimer()

				err := repo.AddNodeInclusion(fragmentId, newNode)

				b.StopTimer()
				if err != nil {
					b.Fatalf("AddNodeInclusion failed: %v", err)
				}
				err = repo.RemoveNodeInclusion(fragmentId, newNode)
				if err != nil {
					b.Fatalf("RemoveNodeInclusion cleanup failed: %v", err)
				}
				b.StartTimer()
			}
		})

		cleanup()
	}
}

// ============================================================================
// EDGE BENCHMARKS
// ============================================================================

// BenchmarkEdgeExistsInFragment verifies O(1) membership lookup performance for edges.
// Expected: constant time regardless of fragment size due to direct hash map lookup.
func BenchmarkEdgeExistsInFragment(b *testing.B) {
	sizes := []int{100, 1000, 10000, 100000}

	for _, size := range sizes {
		// Setup once per size
		repo, _, cleanup := setupBenchmarkRepo(b)
		fragmentId := createBenchmarkFragment(b, repo)
		edgeIds := populateFragmentWithEdges(b, repo, fragmentId, size)
		targetEdge := edgeIds[size/2]

		b.Run(fmt.Sprintf("size=%d/exists=true", size), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				exists, err := repo.EdgeExistsInFragment(fragmentId, targetEdge)
				if err != nil {
					b.Fatalf("EdgeExistsInFragment failed: %v", err)
				}
				if !exists {
					b.Fatal("Expected edge to exist")
				}
			}
		})

		b.Run(fmt.Sprintf("size=%d/exists=false", size), func(b *testing.B) {
			nonExistentEdge := graphid.GraphID{
				EntityType: graphid.ENTITY_TYPE_EDGE,
				EntityId:   graphid.EntityId(size + 99999),
				MachineId:  1,
			}
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				exists, err := repo.EdgeExistsInFragment(fragmentId, nonExistentEdge)
				if err != nil {
					b.Fatalf("EdgeExistsInFragment failed: %v", err)
				}
				if exists {
					b.Fatal("Expected edge to not exist")
				}
			}
		})

		cleanup()
	}
}

// BenchmarkAddEdgeInclusion measures edge insertion performance.
// Expected: O(1) due to direct membership write.
func BenchmarkAddEdgeInclusion(b *testing.B) {
	sizes := []int{100, 1000, 10000, 100000}

	for _, size := range sizes {
		// Setup once per size
		repo, _, cleanup := setupBenchmarkRepo(b)
		fragmentId := createBenchmarkFragment(b, repo)
		_ = populateFragmentWithEdges(b, repo, fragmentId, size)

		b.Run(fmt.Sprintf("size=%d", size), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				newEdge := graphid.GraphID{
					EntityType: graphid.ENTITY_TYPE_EDGE,
					EntityId:   graphid.EntityId(size + i + 1),
					MachineId:  1,
				}
				b.StartTimer()

				err := repo.AddEdgeInclusion(fragmentId, newEdge)

				b.StopTimer()
				if err != nil {
					b.Fatalf("AddEdgeInclusion failed: %v", err)
				}
				// Remove edge to keep fragment size constant
				err = repo.RemoveEdgeInclusion(fragmentId, newEdge)
				if err != nil {
					b.Fatalf("RemoveEdgeInclusion cleanup failed: %v", err)
				}
				b.StartTimer()
			}
		})

		cleanup()
	}
}

// BenchmarkRemoveEdgeInclusion measures edge deletion performance.
// Expected: O(1) due to direct membership lookup.
func BenchmarkRemoveEdgeInclusion(b *testing.B) {
	sizes := []int{100, 1000, 10000, 100000}

	for _, size := range sizes {
		// Setup once per size
		repo, _, cleanup := setupBenchmarkRepo(b)
		fragmentId := createBenchmarkFragment(b, repo)
		edgeIds := populateFragmentWithEdges(b, repo, fragmentId, size)
		targetEdge := edgeIds[size/2]

		b.Run(fmt.Sprintf("size=%d", size), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				// Re-add the edge before each removal
				err := repo.AddEdgeInclusion(fragmentId, targetEdge)
				if err != nil && err != ErrEdgeAlreadyInFragment {
					b.Fatalf("Re-add failed: %v", err)
				}
				b.StartTimer()

				err = repo.RemoveEdgeInclusion(fragmentId, targetEdge)

				b.StopTimer()
				if err != nil && err != ErrEdgeNotInFragment {
					b.Fatalf("RemoveEdgeInclusion failed: %v", err)
				}
				b.StartTimer()
			}
		})

		cleanup()
	}
}

// BenchmarkGetEdgeIds measures edge traversal performance.
// Expected: O(n) linear time proportional to number of edges.
func BenchmarkGetEdgeIds(b *testing.B) {
	sizes := []int{100, 1000, 10000, 100000}

	for _, size := range sizes {
		// Setup once per size
		repo, _, cleanup := setupBenchmarkRepo(b)
		fragmentId := createBenchmarkFragment(b, repo)
		_ = populateFragmentWithEdges(b, repo, fragmentId, size)

		b.Run(fmt.Sprintf("size=%d", size), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				edgeIds, err := repo.GetEdgeIds(fragmentId)
				if err != nil {
					b.Fatalf("GetEdgeIds failed: %v", err)
				}
				if len(edgeIds) != size {
					b.Fatalf("Expected %d edges, got %d", size, len(edgeIds))
				}
			}
		})

		cleanup()
	}
}

// ============================================================================
// EDGE SCALING BENCHMARKS (O(1) VERIFICATION)
// ============================================================================

// BenchmarkAddEdgeInclusionScaling measures edge insertion performance with
// pre-populated fragments. O(1) is verified when ns/op is flat across sizes.
func BenchmarkAddEdgeInclusionScaling(b *testing.B) {
	sizes := []int{10, 100, 1000, 10000}

	for _, size := range sizes {
		repo, _, cleanup := setupBenchmarkRepo(b)
		fragmentId := createBenchmarkFragment(b, repo)
		_ = populateFragmentWithEdges(b, repo, fragmentId, size)

		b.Run(fmt.Sprintf("preload=%d", size), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				newEdge := graphid.GraphID{
					EntityType: graphid.ENTITY_TYPE_EDGE,
					EntityId:   graphid.EntityId(size + i + 1),
					MachineId:  1,
				}
				b.StartTimer()

				err := repo.AddEdgeInclusion(fragmentId, newEdge)

				b.StopTimer()
				if err != nil {
					b.Fatalf("AddEdgeInclusion failed: %v", err)
				}
				err = repo.RemoveEdgeInclusion(fragmentId, newEdge)
				if err != nil {
					b.Fatalf("RemoveEdgeInclusion cleanup failed: %v", err)
				}
				b.StartTimer()
			}
		})

		cleanup()
	}
}

// BenchmarkRemoveEdgeInclusionScaling measures edge deletion performance with
// pre-populated fragments. O(1) is verified when ns/op is flat across sizes.
func BenchmarkRemoveEdgeInclusionScaling(b *testing.B) {
	sizes := []int{10, 100, 1000, 10000}

	for _, size := range sizes {
		repo, _, cleanup := setupBenchmarkRepo(b)
		fragmentId := createBenchmarkFragment(b, repo)
		edgeIds := populateFragmentWithEdges(b, repo, fragmentId, size)
		targetEdge := edgeIds[size/2]

		b.Run(fmt.Sprintf("preload=%d", size), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				b.StopTimer()
				err := repo.AddEdgeInclusion(fragmentId, targetEdge)
				if err != nil && err != ErrEdgeAlreadyInFragment {
					b.Fatalf("Re-add failed: %v", err)
				}
				b.StartTimer()

				err = repo.RemoveEdgeInclusion(fragmentId, targetEdge)

				b.StopTimer()
				if err != nil && err != ErrEdgeNotInFragment {
					b.Fatalf("RemoveEdgeInclusion failed: %v", err)
				}
				b.StartTimer()
			}
		})

		cleanup()
	}
}
