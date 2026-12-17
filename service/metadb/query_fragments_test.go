package metadb

import (
	"context"
	"net"
	"slices"
	"strconv"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/service/metadb/pb"
)

func TestFragmentLanguageOverTCP(t *testing.T) {
	for _, layout := range []string{"blocks", "keys"} {
		t.Run(layout, func(t *testing.T) {
			testFragmentLanguageOverTCP(t, layout)
		})
	}
}

func testFragmentLanguageOverTCP(t *testing.T, layout string) {
	t.Helper()
	db, err := database.NewMetagraphDB(&config.Config{System: config.SystemConfig{
		PebbleDir: t.TempDir(), PebbleLayout: layout, PebbleBatchMin: 1, MachineID: 1,
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	client := fragmentTCPClient(t, &MetaDBService{Mdb: db})
	ctx := context.Background()

	id := func(kind graphid.EntityType, number graphid.EntityId) graphid.GraphID {
		return graphid.GraphID{EntityType: kind, EntityId: number, MachineId: 1}
	}
	var nodes [5]*entities.Node
	for i := range nodes {
		nodes[i] = entities.NewNode()
		nodes[i].SetGraphId(id(graphid.ENTITY_TYPE_NODE, graphid.EntityId(i+1)))
	}
	var fragments [4]*entities.Fragment
	for i := range fragments {
		fragments[i] = entities.NewFragment(nil, nil)
		fragments[i].SetGraphId(id(graphid.ENTITY_TYPE_FRAGMENT, graphid.EntityId(i+1)))
	}
	ownerEdge := entities.NewEdge(nodes[0], nodes[1])
	ownerEdge.SetGraphId(id(graphid.ENTITY_TYPE_EDGE, 1))
	link := entities.NewEdge(nodes[0], nodes[1])
	link.SetGraphId(id(graphid.ENTITY_TYPE_EDGE, 2))

	nodes[4].SetAssignedFragment(fragments[0])
	fragments[0].AssignToEntity(nodes[4])
	nodes[2].SetAssignedFragment(fragments[1])
	fragments[1].AssignToEntity(nodes[2])
	ownerEdge.SetAssignedFragment(fragments[2])
	fragments[2].AssignToEntity(ownerEdge)
	nodes[3].SetAssignedFragment(fragments[3])
	fragments[3].AssignToEntity(nodes[3])

	if err := db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
		for _, node := range nodes {
			if err := write.NodeRepo.Set(node); err != nil {
				return err
			}
		}
		for _, edge := range []*entities.Edge{ownerEdge, link} {
			if err := write.EdgeRepo.Set(edge); err != nil {
				return err
			}
		}
		for _, fragment := range fragments {
			if err := write.FragmentRepo.Set(fragment); err != nil {
				return err
			}
		}
		for _, member := range []struct {
			fragment int
			node     int
		}{{0, 0}, {0, 1}, {0, 2}, {1, 3}, {2, 3}, {3, 0}} {
			if err := write.FragmentRepo.AddNodeInclusion(fragments[member.fragment].Id, nodes[member.node].Id); err != nil {
				return err
			}
		}
		if err := write.FragmentRepo.AddEdgeInclusion(fragments[0].Id, ownerEdge.Id); err != nil {
			return err
		}
		for _, i := range []int{0, 1} {
			if err := write.FragmentRepo.AddEdgeInclusion(fragments[i].Id, link.Id); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	params := map[string]*pb.QueryParameter{
		"root":    {Value: &pb.QueryParameter_GraphId{GraphId: "fragment-1:1"}},
		"node":    {Value: &pb.QueryParameter_GraphId{GraphId: "node-1:1"}},
		"edge":    {Value: &pb.QueryParameter_GraphId{GraphId: "edge-2:1"}},
		"missing": {Value: &pb.QueryParameter_GraphId{GraphId: "node-99:1"}},
	}
	run := func(text string) (*pb.QueryResponse, error) {
		return client.Query(ctx, &pb.QueryRequest{
			Text: text, TypedParameters: params,
			GraphIdFormat: pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_TEXT,
		})
	}

	const findRoot = "FROM FRAGMENT($root) AS root "
	const reverse = "FROM NODE($node) AS x MATCH FRAGMENT f CONTAINING x TRANSITIVELY WITH DEPTH AS depth RETURN f._id AS fragment_id, depth"
	const occurrences = findRoot + "MATCH OCCURRENCE v IN HIERARCHY OF root WITH DEPTH AS depth "
	const nested = findRoot + "MATCH FRAGMENT f NESTED IN root RETURN f._id AS fragment_id"
	for _, test := range []struct {
		name, text string
		columns    []string
		want       []string
	}{
		{"lookup", findRoot + "RETURN root._id AS fragment_id", []string{"fragment_id"}, []string{"fragment-1:1"}},
		{"members", findRoot + "MATCH MEMBER m IN FRAGMENT root RETURN m._id AS member_id", []string{"member_id"}, []string{"edge-1:1", "edge-2:1", "node-1:1", "node-2:1", "node-3:1"}},
		{"nested", nested, []string{"fragment_id"}, []string{"fragment-2:1", "fragment-3:1", "fragment-4:1"}},
		{"occurrences", occurrences + "RETURN v.'fragment'._id AS fragment_id, depth", []string{"fragment_id", "depth"}, []string{
			"fragment-1:1 1", "fragment-2:1 2", "fragment-3:1 2", "fragment-4:1 3", "fragment-4:1 3",
		}},
		{"direct edge", "FROM EDGE($edge) AS x MATCH FRAGMENT f CONTAINING x DIRECTLY RETURN f._id AS fragment_id", []string{"fragment_id"}, []string{"fragment-1:1", "fragment-2:1"}},
		{"transitive node and shortcut", reverse, []string{"fragment_id", "depth"}, []string{"fragment-1:1 1", "fragment-2:1 2", "fragment-3:1 2", "fragment-4:1 1"}},
		{"missing entity", "FROM NODE($missing) AS x MATCH FRAGMENT f CONTAINING x TRANSITIVELY RETURN f._id AS fragment_id", []string{"fragment_id"}, nil},
		{"counts", findRoot + "RETURN COUNT { MATCH MEMBER m IN FRAGMENT root } AS direct_members, COUNT { MATCH OCCURRENCE v IN HIERARCHY OF root } AS occurrences", []string{"direct_members", "occurrences"}, []string{"5 5"}},
		{"summary", occurrences + "RETURN SUM(COUNT { MATCH MEMBER m IN FRAGMENT v.'fragment' }) AS member_count, MAX(depth) AS max_depth", []string{"member_count", "max_depth"}, []string{"10 3"}},
		{"path scope", "FROM NODE($node) AS a IN FRAGMENT($root) { MATCH p = ACYCLIC (a)-->{1,4}(b) } RETURN p", []string{"p"}, []string{
			"node-1:1,node-2:1 edge-1:1", "node-1:1,node-2:1 edge-2:1",
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, err := run(test.text)
			if err != nil {
				t.Fatal(err)
			}
			rows := result.GetRows()
			if !slices.Equal(rows.GetColumns(), test.columns) {
				t.Fatalf("columns %v, want %v", rows.GetColumns(), test.columns)
			}
			got := fragmentRowStrings(t, rows)
			slices.Sort(got)
			if !slices.Equal(got, test.want) {
				t.Fatalf("rows %v, want %v", got, test.want)
			}
		})
	}

	if _, err := run("WRITE { LET f = FRAGMENT($root); REMOVE EDGE($edge) FROM f; ADD EDGE($edge) TO FRAGMENT($root); RETURN f._id }"); err != nil {
		t.Fatalf("fragment references in WRITE: %v", err)
	}
	if _, err := run(`WRITE {
		ADD NODE('node-3:1') TO FRAGMENT('fragment-2:1');
		ADD NODE('node-3:1') TO FRAGMENT('fragment-4:1');
		ADD NODE('node-5:1') TO FRAGMENT('fragment-4:1');
	}`); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, text string
		want       []string
	}{
		{"nested excludes root", nested, []string{"fragment-2:1", "fragment-3:1", "fragment-4:1"}},
		{"reverse uses minimum depth", reverse, []string{"fragment-1:1 1", "fragment-2:1 2", "fragment-3:1 2", "fragment-4:1 1"}},
		{"reverse from a fragment's own node", "FROM NODE('node-3:1') AS x MATCH FRAGMENT f CONTAINING x TRANSITIVELY WITH DEPTH AS depth RETURN f._id, depth", []string{"fragment-1:1 1", "fragment-2:1 1", "fragment-3:1 2", "fragment-4:1 1"}},
		{"occurrences cut each cyclic branch", occurrences + "RETURN v.'fragment'._id AS fragment_id, depth", []string{
			"fragment-1:1 1", "fragment-2:1 2", "fragment-2:1 4", "fragment-3:1 2", "fragment-4:1 3", "fragment-4:1 3",
		}},
		{"occurrence count", findRoot + "RETURN COUNT { MATCH OCCURRENCE v IN HIERARCHY OF root } AS n", []string{"6"}},
		{"S5 retains direct members", occurrences + "RETURN SUM(COUNT { MATCH MEMBER m IN FRAGMENT v.'fragment' }) AS member_count, MAX(depth) AS max_depth", []string{"18 4"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, err := run(test.text)
			if err != nil {
				t.Fatal(err)
			}
			got := fragmentRowStrings(t, result.GetRows())
			slices.Sort(got)
			if !slices.Equal(got, test.want) {
				t.Fatalf("rows %v, want %v", got, test.want)
			}
		})
	}
	if err := db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
		return write.FragmentRepo.AddReverseRelation(nodes[1].Id, id(graphid.ENTITY_TYPE_FRAGMENT, 99))
	}); err != nil {
		t.Fatal(err)
	}
	const dangling = "FROM NODE('node-2:1') AS x MATCH FRAGMENT f CONTAINING x "
	for _, mode := range []string{"DIRECTLY", "TRANSITIVELY"} {
		if got, err := run(dangling + mode + " RETURN f._id"); got != nil || status.Code(err) != codes.DataLoss {
			t.Fatalf("dangling reverse index (%s): got %v, %v", mode, got, err)
		}
	}
}

func fragmentTCPClient(t *testing.T, service *MetaDBService) pb.MetagraphDBClient {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	pb.RegisterMetagraphDBServer(server, service)
	go server.Serve(listener)
	t.Cleanup(server.Stop)
	conn, err := grpc.NewClient(listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return pb.NewMetagraphDBClient(conn)
}

func fragmentRowStrings(t *testing.T, rows *pb.QueryRows) []string {
	t.Helper()
	var result []string
	for _, row := range rows.GetRows() {
		var cells []string
		for _, cell := range row.GetValues() {
			switch v := cell.GetValue().(type) {
			case *pb.QueryValue_GraphIdText:
				cells = append(cells, v.GraphIdText)
			case *pb.QueryValue_Integer:
				cells = append(cells, strconv.FormatInt(v.Integer, 10))
			case *pb.QueryValue_Path:
				cells = append(cells, strings.Join(v.Path.GetNodeIds(), ",")+" "+strings.Join(v.Path.GetEdgeIds(), ","))
			default:
				t.Fatalf("unexpected cell %v", cell)
			}
		}
		result = append(result, strings.Join(cells, " "))
	}
	return result
}
