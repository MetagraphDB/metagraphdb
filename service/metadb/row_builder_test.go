package metadb

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/db/queryexec"
	"metagraph-db/lib/query"
	"metagraph-db/service/metadb/pb"
)

func TestRowBuilderExactWireLimit(t *testing.T) {
	id := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_NODE, EntityId: 250, MachineId: 1}
	other := id
	other.EntityId++
	edge := graphid.GraphID{EntityType: graphid.ENTITY_TYPE_EDGE, EntityId: 1, MachineId: 1}
	graph := queryexec.Cell{Type: query.TYPE_GRAPH_ID, GraphID: id}
	path := queryexec.Cell{Type: query.TYPE_PATH, Path: &queryexec.Path{Nodes: []graphid.GraphID{id, other}, Edges: []graphid.GraphID{edge}, Reversed: []bool{true}}}
	nested := queryexec.Cell{Type: query.TYPE_LIST, List: []queryexec.Cell{graph, path, {Type: query.TYPE_NULL, Null: true}}}
	for _, text := range []string{"FROM NODE AS n RETURN n._id", "FROM METAGRAPH AS x RETURN x"} {
		plan, err := query.Compile(text, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, format := range []pb.QueryGraphIdFormat{pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_UNSPECIFIED, pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_TEXT} {
			t.Run(fmt.Sprintf("%s-%v", text, format), func(t *testing.T) {
				for _, n := range []int{0, 1, 112, 113, 120, 121, 127, 128, 16370, 16371, 16383, 16384} {
					rows := [][]queryexec.Cell{{graph}, {{Type: query.TYPE_STRING, String: strings.Repeat("a", n)}}, {nested}}
					for count := 1; count <= len(rows); count++ {
						// Compare against the normal encoder, including every nested
						// length prefix in the final response.
						want, err := encodeQueryRows(context.Background(), queryexec.Result{Columns: []string{plan.Columns()[0].Name}, Rows: rows[:count]}, format)
						if err != nil {
							t.Fatal(err)
						}
						want.CompleteMetagraph = plan.CompleteMetagraph()
						wire, err := proto.Marshal(&pb.QueryResponse{Result: &pb.QueryResponse_Rows{Rows: want}})
						if err != nil {
							t.Fatal(err)
						}
						for _, extra := range []int{-1, 0, 1} {
							b := newRowBuilder(plan, format, len(wire)+extra)
							for i, cells := range rows[:count] {
								err := b.add(cells)
								if extra < 0 && i == count-1 {
									var budget *queryexec.BudgetError
									if !errors.As(err, &budget) || budget.Requested != len(wire) || budget.Reason != "response_wire_bytes" || len(b.rows.Rows) != i {
										t.Fatalf("size %d, accepted %d: %v", len(wire), len(b.rows.Rows), err)
									}
								} else if err != nil {
									t.Fatal(err)
								}
								if b.size != proto.Size(b.rows) {
									t.Fatalf("running size %d, actual %d", b.size, proto.Size(b.rows))
								}
							}
							if extra >= 0 && !proto.Equal(b.rows, want) {
								t.Fatal("encoded rows differ")
							}
						}
					}
				}
			})
		}
	}
}
