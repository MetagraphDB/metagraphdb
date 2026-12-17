package metadb

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/service/metadb/pb"
)

const prepareTransfer = `WRITE FOR r IN $rows {
	CREATE NODE AS a; CREATE NODE AS b; CREATE EDGE FROM a TO b AS e;
	CREATE FRAGMENT FOR a AS f; ADD b TO f;
	UPDATE b SET stamp = 0; UPDATE e SET stamp = 0;
	RETURN a._id AS src, b._id AS dst, e._id AS edgeID, f._id AS groupID
}`

// Only one transfer of a given set of rows can succeed. The losers must roll
// back the records and index entries already staged before REMOVE fails.
const transferWrite = `WRITE FOR r IN $rows {
	LET b = NODE(r.dst); LET e = EDGE(r.edgeID); LET f = FRAGMENT(r.groupID);
	CREATE NODE AS z; CREATE EDGE FROM z TO b AS extra;
	UPDATE b SET stamp = $writer; UPDATE e SET stamp = $writer;
	REMOVE b FROM f; ADD e TO f; ADD z TO f; ADD extra TO f;
	RETURN z._id AS newNode, extra._id AS newEdge, b.stamp
}`

func transferBatch(rows []*pb.QueryRow) *pb.QueryRowBatch {
	b := &pb.QueryRowBatch{}
	for _, name := range []string{"src", "dst", "edgeID", "groupID"} {
		b.Columns = append(b.Columns, &pb.QueryInputColumn{Name: name, Type: pb.QueryInputType_QUERY_INPUT_TYPE_GRAPH_ID})
	}
	for _, row := range rows {
		input := &pb.QueryInputRow{}
		for _, v := range row.Values {
			input.Values = append(input.Values, matrixID(v.GetGraphIdText()))
		}
		b.Rows = append(b.Rows, input)
	}
	return b
}

type transferResult struct {
	writer int
	rows   []*pb.QueryRow
	err    error
}

// Every entity in one group must carry the same stamp in any snapshot.
// Validate both directions of membership and the additional edge as well.
func checkTransfer(t *testing.T, s *database.MetagraphDb, group []*pb.QueryRow, want int, result []*pb.QueryRow) {
	t.Helper()
	for i, row := range group {
		b := matrixGID(t, row.Values[1].GetGraphIdText())
		e := matrixGID(t, row.Values[2].GetGraphIdText())
		f := matrixGID(t, row.Values[3].GetGraphIdText())
		for _, id := range []graphid.GraphID{b, e} {
			count := 0
			err := s.VisitAttributes(id, func(attr *entities.Attribute) (bool, error) {
				if attr.Name != "stamp" || attr.Value != int64(want) {
					t.Fatalf("row %d: %v has %v, want writer %d", i, id, attr.Value, want)
				}
				count++
				return true, nil
			})
			if err != nil || count != 1 {
				t.Fatalf("row %d: stamp count %d: %v", i, count, err)
			}
		}
		if want == 0 {
			checkIDs(t, []graphid.GraphID{b}, s.FragmentRepo.GetNodeIds, f)
			checkIDs(t, nil, s.FragmentRepo.GetEdgeIds, f)
			checkIDs(t, []graphid.GraphID{f}, s.FragmentRepo.GetFragmentsContainingEntity, b)
			checkIDs(t, []graphid.GraphID{e}, s.EdgeRepo.GetEdgeIdsTo, b)
			continue
		}
		values := result[i].GetValues()
		if len(values) != 3 || values[2].GetInteger() != int64(want) {
			t.Fatalf("row %d RETURN: %v", i, values)
		}
		z := matrixGID(t, values[0].GetGraphIdText())
		extra := matrixGID(t, values[1].GetGraphIdText())
		if _, err := s.NodeRepo.GetByID(z); err != nil {
			t.Fatal(err)
		}
		edge, err := s.EdgeRepo.GetByID(extra)
		if err != nil || edge.GetFromId() != z || edge.GetToId() != b {
			t.Fatalf("row %d additional edge: %v, %v", i, edge, err)
		}
		checkIDs(t, []graphid.GraphID{z}, s.FragmentRepo.GetNodeIds, f)
		checkIDs(t, []graphid.GraphID{e, extra}, s.FragmentRepo.GetEdgeIds, f)
		checkIDs(t, nil, s.FragmentRepo.GetFragmentsContainingEntity, b)
		for _, id := range []graphid.GraphID{e, z, extra} {
			checkIDs(t, []graphid.GraphID{f}, s.FragmentRepo.GetFragmentsContainingEntity, id)
		}
		checkIDs(t, []graphid.GraphID{extra}, s.EdgeRepo.GetEdgeIdsFrom, z)
		checkIDs(t, []graphid.GraphID{e, extra}, s.EdgeRepo.GetEdgeIdsTo, b)
	}
}

func TestConcurrentMixedWrites(t *testing.T) {
	for _, layout := range []string{"keys", "blocks"} {
		for _, clients := range []int{2, 8, 32} {
			for _, shared := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/clients_%d/shared_%t", layout, clients, shared), func(t *testing.T) {
					cfg := &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: layout, MachineID: 1}}
					empty := graphDigest(t, matrixDB(t, cfg))
					db := matrixDB(t, cfg)
					client := newQueryTestClient(t, &MetaDBService{Mdb: db})
					sizes := []int{129}
					if !shared {
						sizes = make([]int, clients)
						for i := range sizes {
							sizes[i] = []int{1, 8, 32, 129}[i%4]
						}
					}
					total := 0
					for _, size := range sizes {
						total += size
					}
					rows := matrixQuery(t, client, prepareTransfer, mixedBatch(total), codes.OK)
					if len(rows) != total {
						t.Fatalf("setup produced %d/%d rows", len(rows), total)
					}
					groups := make([][]*pb.QueryRow, len(sizes))
					offset := 0
					for i, size := range sizes {
						groups[i] = rows[offset : offset+size]
						offset += size
					}
					winners := make([]transferResult, len(groups))
					ctx, cancel := context.WithCancel(context.Background())
					defer cancel()
					err := db.WithStorageRequest(ctx, false, func(snapshot *database.MetagraphDb) error {
						start := make(chan struct{})
						done := make(chan transferResult, clients)
						var ready sync.WaitGroup
						ready.Add(clients)
						for i := range clients {
							go func() {
								batch := transferBatch(groups[i%len(groups)])
								if i%2 != 0 {
									slices.Reverse(batch.Rows)
								}
								req := &pb.QueryRequest{Text: transferWrite, GraphIdFormat: pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_TEXT,
									TypedParameters: map[string]*pb.QueryParameter{
										"rows":   {Value: &pb.QueryParameter_RowBatch{RowBatch: batch}},
										"writer": {Value: &pb.QueryParameter_IntegerValue{IntegerValue: int64(i + 1)}},
									}}
								ready.Done()
								<-start
								response, err := client.Query(ctx, req)
								out := response.GetRows().GetRows()
								if i%2 != 0 {
									slices.Reverse(out)
								}
								done <- transferResult{writer: i + 1, rows: out, err: err}
							}()
						}
						ready.Wait()
						close(start)
						for range clients {
							r := <-done
							g := (r.writer - 1) % len(groups)
							if r.err != nil {
								if !shared || status.Code(r.err) != codes.FailedPrecondition || len(r.rows) != 0 {
									t.Errorf("writer %d: %v, %d rows", r.writer, r.err, len(r.rows))
								}
								continue
							}
							if winners[g].writer != 0 || len(r.rows) != sizes[g] {
								t.Fatalf("group %d: duplicate or partial success by %d", g, r.writer)
							}
							winners[g] = r
						}
						for i, group := range groups {
							if winners[i].writer == 0 {
								t.Fatalf("group %d had no successful transfer", i)
							}
							checkTransfer(t, snapshot, group, 0, nil)
						}
						return nil
					})
					if err != nil {
						t.Fatal(err)
					}
					if err := db.Close(); err != nil {
						t.Fatal(err)
					}
					db = matrixDB(t, cfg)
					if err := db.WithStorageRequest(ctx, false, func(s *database.MetagraphDb) error {
						for i, group := range groups {
							checkTransfer(t, s, group, winners[i].writer, winners[i].rows)
						}
						return nil
					}); err != nil {
						t.Fatal(err)
					}
					client = newQueryTestClient(t, &MetaDBService{Mdb: db})
					// Clean up each independent group within the same request size
					// as its writer. TestMixedWriteCapacity covers a single large cascade.
					for _, group := range groups {
						matrixQuery(t, client, "WRITE FOR r IN $rows { DELETE NODE(r.src) CASCADE; DELETE NODE(r.dst); }", transferBatch(group), codes.OK)
					}
					if graphDigest(t, db) != empty {
						t.Fatal("leftover graph records or index entries")
					}
				})
			}
		}
	}
}

// A writes nodes 1,2, B writes 2,3, C writes 3,1. All three must commit.
// Checking each node in isolation would miss a cycle of overwritten values.
func TestOverlappingWriteSerialOrder(t *testing.T) {
	const n = 17
	const statement = `WRITE FOR r IN $rows {
		LET a = NODE(r.src); LET b = NODE(r.dst);
		UPDATE a SET stamp = r.seq; UPDATE b SET stamp = r.seq;
		CREATE EDGE FROM a TO b AS e; UPDATE e SET stamp = r.seq;
		RETURN a.stamp AS src, b.stamp AS dst, e.stamp AS seq
	}`
	var requests [3]*pb.QueryRequest
	for i := range requests {
		batch := mixedBatch(n)
		batch.Columns[1] = &pb.QueryInputColumn{Name: "src", Type: pb.QueryInputType_QUERY_INPUT_TYPE_GRAPH_ID}
		batch.Columns[2].Name = "dst"
		for j, row := range batch.Rows {
			row.Values[0] = &pb.QueryInputValue{Value: &pb.QueryInputValue_IntegerValue{IntegerValue: int64(i*n + j + 1)}}
			row.Values[1] = matrixID(fmt.Sprintf("node-%d:1", i+1))
			row.Values[2] = matrixID(fmt.Sprintf("node-%d:1", (i+1)%3+1))
		}
		requests[i] = &pb.QueryRequest{Text: statement, TypedParameters: map[string]*pb.QueryParameter{
			"rows": {Value: &pb.QueryParameter_RowBatch{RowBatch: batch}},
		}}
	}
	serial := map[[3]int64]bool{}
	for _, order := range [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
		var stamps [3]int64
		for _, i := range order {
			last := int64((i + 1) * n)
			stamps[i], stamps[(i+1)%3] = last, last
		}
		serial[stamps] = true
	}
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			cfg := &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: layout, MachineID: 1}}
			db := matrixDB(t, cfg)
			client := newQueryTestClient(t, &MetaDBService{Mdb: db})
			matrixQuery(t, client, "WRITE { CREATE NODE AS a; CREATE NODE AS b; CREATE NODE AS c; }", nil, codes.OK)
			start := make(chan struct{})
			done := make(chan transferResult, 3)
			for i, req := range requests {
				go func() {
					<-start
					response, err := client.Query(context.Background(), req)
					done <- transferResult{writer: i, rows: response.GetRows().GetRows(), err: err}
				}()
			}
			close(start)
			for range requests {
				r := <-done
				if r.err != nil || len(r.rows) != n {
					t.Fatalf("writer %d: %d rows, %v", r.writer, len(r.rows), r.err)
				}
				for j, row := range r.rows {
					want := int64(r.writer*n + j + 1)
					if len(row.Values) != 3 || row.Values[0].GetInteger() != want || row.Values[1].GetInteger() != want || row.Values[2].GetInteger() != want {
						t.Fatalf("writer %d row %d: got %v, want %d", r.writer, j, row, want)
					}
				}
			}
			var stamps [3]int64
			nodes := matrixQuery(t, client, "FROM NODE AS a RETURN a._id, a.stamp", nil, codes.OK)
			for _, row := range nodes {
				id := matrixGID(t, row.Values[0].GetGraphIdText())
				stamps[id.EntityId-1] = row.Values[1].GetInteger()
			}
			if len(nodes) != 3 || !serial[stamps] {
				t.Fatalf("no serial order produces stamps %v", stamps)
			}
			edges := matrixQuery(t, client, "FROM NODE AS a MATCH (a)-[e]->(b) RETURN a._id AS src, b._id AS dst, e.stamp", nil, codes.OK)
			seen := map[int64]bool{}
			for _, row := range edges {
				v := row.Values
				stamp := v[2].GetInteger()
				i := (stamp - 1) / n
				if stamp < 1 || stamp > 3*n || seen[stamp] || v[0].GetGraphIdText() != fmt.Sprintf("node-%d:1", i+1) || v[1].GetGraphIdText() != fmt.Sprintf("node-%d:1", (i+1)%3+1) {
					t.Fatalf("unexpected edge %v", row)
				}
				seen[stamp] = true
			}
			if len(seen) != 3*n {
				t.Fatalf("only %d edges persisted", len(seen))
			}
		})
	}
}
