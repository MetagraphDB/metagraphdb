package metadb

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/cockroachdb/pebble"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/db/queryexec"
	"metagraph-db/lib/query"
	"metagraph-db/lib/storage"
	"metagraph-db/service/metadb/pb"
	"metagraph-db/service/metadb/queryinput"
)

// Exactly 16 mutations per row. The last operation can fail after all earlier
// rows have written primary records, both directions of indexes and attributes.
const mixedWrite = `WRITE FOR r IN $rows {
	CREATE NODE AS a; CREATE NODE AS b; CREATE EDGE FROM a TO b AS e;
	CREATE FRAGMENT FOR a AS f; ADD b TO f; ADD e TO f;
	ADD a TO FRAGMENT('fragment-1:1'); ADD e TO FRAGMENT('fragment-1:1');
	UPDATE a SET label = r.label; UPDATE e SET weight = -1;
	UPDATE b SET seq = r.seq; UPDATE b SET obsolete = 0; UPDATE b SET tail = r.label;
	REMOVE b.obsolete; UPDATE e SET weight = r.seq; ADD b TO FRAGMENT(r.dest);
	RETURN a._id AS src, b._id AS dst, e._id AS edgeID, f._id AS groupID, a.label, e.weight, b.obsolete
}`

const seedWrite = `WRITE {
	CREATE NODE AS x; CREATE NODE AS y;
	CREATE FRAGMENT FOR x AS p; CREATE FRAGMENT FOR y AS q;
}`

func matrixDB(t *testing.T, cfg *config.Config) *database.MetagraphDb {
	t.Helper()
	db, err := database.NewMetagraphDB(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}

func matrixQuery(t *testing.T, client pb.MetagraphDBClient, text string, batch *pb.QueryRowBatch, want codes.Code) []*pb.QueryRow {
	t.Helper()
	req := &pb.QueryRequest{Text: text, GraphIdFormat: pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_TEXT}
	if batch != nil {
		req.TypedParameters = map[string]*pb.QueryParameter{"rows": {Value: &pb.QueryParameter_RowBatch{RowBatch: batch}}}
	}
	response, err := client.Query(context.Background(), req)
	if status.Code(err) != want || (err != nil && response != nil) {
		t.Fatalf("Query: %v, want %v, response present=%t", err, want, response != nil)
	}
	if want == codes.NotFound && !strings.Contains(err.Error(), fmt.Sprintf("строка %d,", len(batch.Rows))) {
		t.Fatalf("unexpected failure location: %v", err)
	}
	return response.GetRows().GetRows()
}

func matrixID(id string) *pb.QueryInputValue {
	return &pb.QueryInputValue{Value: &pb.QueryInputValue_GraphId{GraphId: id}}
}

func mixedBatch(n int) *pb.QueryRowBatch {
	b := &pb.QueryRowBatch{Columns: []*pb.QueryInputColumn{
		{Name: "seq", Type: pb.QueryInputType_QUERY_INPUT_TYPE_INT64},
		{Name: "label", Type: pb.QueryInputType_QUERY_INPUT_TYPE_STRING},
		{Name: "dest", Type: pb.QueryInputType_QUERY_INPUT_TYPE_GRAPH_ID},
	}}
	for i := 1; i <= n; i++ {
		b.Rows = append(b.Rows, &pb.QueryInputRow{Values: []*pb.QueryInputValue{
			{Value: &pb.QueryInputValue_IntegerValue{IntegerValue: int64(i)}},
			{Value: &pb.QueryInputValue_StringValue{StringValue: fmt.Sprintf("ряд-%d", i)}},
			matrixID("fragment-2:1"),
		}})
	}
	return b
}

// Compare all persisted graph keys, including orphaned index blocks that a
// traversal from surviving entities would miss. GraphID counters may advance.
func graphDigest(t *testing.T, db *database.MetagraphDb) [32]byte {
	t.Helper()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := pebble.Open(db.Config.System.PebbleDir, &pebble.Options{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := raw.Close(); err != nil {
			t.Error(err)
		}
	}()
	it, err := raw.NewIter(&pebble.IterOptions{LowerBound: []byte{storage.PebbleNodes}, UpperBound: []byte{storage.PebbleMetadata}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := it.Close(); err != nil {
			t.Error(err)
		}
	}()
	hash := sha256.New()
	for ok := it.First(); ok; ok = it.Next() {
		v, err := it.ValueAndErr()
		if err != nil {
			t.Fatal(err)
		}
		for _, data := range [][]byte{it.Key(), v} {
			var size [8]byte
			binary.BigEndian.PutUint64(size[:], uint64(len(data)))
			hash.Write(size[:])
			hash.Write(data)
		}
	}
	if err := it.Error(); err != nil {
		t.Fatal(err)
	}
	return [32]byte(hash.Sum(nil))
}

func matrixGID(t *testing.T, text string) graphid.GraphID {
	t.Helper()
	id, err := graphid.Parse(text)
	if err != nil {
		t.Fatalf("ID %q: %v", text, err)
	}
	return id
}

func checkIDs(t *testing.T, want []graphid.GraphID, read func(graphid.GraphID) ([]graphid.GraphID, error), id graphid.GraphID) {
	t.Helper()
	got, err := read(id)
	slices.SortFunc(want, func(a, b graphid.GraphID) int {
		if a == b {
			return 0
		}
		if graphid.Less(a, b) {
			return -1
		}
		return 1
	})
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("index for %s: got %v, want %v, err %v", id.Text(), got, want, err)
	}
}

// Derive the expected topology from the input and the returned identifiers.
// Do not assume IDs are consecutive, even within one WRITE FOR.
func checkMixedGraph(t *testing.T, db *database.MetagraphDb, rows []*pb.QueryRow) {
	t.Helper()
	n := len(rows)
	p, q := matrixGID(t, "fragment-1:1"), matrixGID(t, "fragment-2:1")
	err := db.WithStorageRequest(context.Background(), false, func(s *database.MetagraphDb) error {
		all := recordIDs(t, s)
		for _, c := range []struct {
			name  string
			ids   []graphid.GraphID
			count int
		}{
			{"nodes", all.Nodes, 2 + 2*n}, {"edges", all.Edges, n}, {"fragments", all.Fragments, n + 2}, {"attributes", all.Attributes, 4 * n},
		} {
			if len(c.ids) != c.count {
				t.Fatalf("%s count %d, want %d", c.name, len(c.ids), c.count)
			}
		}
		seen := map[graphid.GraphID]bool{}
		var sources, targets, edges []graphid.GraphID
		for i, row := range rows {
			values := row.GetValues()
			label := fmt.Sprintf("ряд-%d", i+1)
			seq := int64(i + 1)
			if len(values) != 7 || values[4].GetStringValue() != label || values[5].GetInteger() != seq || !values[6].GetNull() {
				t.Fatalf("bad RETURN at row %d: %v", i+1, row)
			}
			var ids [4]graphid.GraphID
			for j := range ids {
				id := matrixGID(t, values[j].GetGraphIdText())
				if seen[id] {
					t.Fatalf("reused ID %v", id)
				}
				seen[id] = true
				ids[j] = id
			}
			a, b, e, f := ids[0], ids[1], ids[2], ids[3]
			sources, targets, edges = append(sources, a), append(targets, b), append(edges, e)
			src, err := s.NodeRepo.GetByID(a)
			if err != nil || src.GetAssignedFragmentId() != f {
				t.Fatalf("owner %v: %v", a, err)
			}
			dst, err := s.NodeRepo.GetByID(b)
			if err != nil || !dst.GetAssignedFragmentId().Undefined() {
				t.Fatalf("target %v: %v", b, err)
			}
			edge, err := s.EdgeRepo.GetByID(e)
			if err != nil || edge.GetFromId() != a || edge.GetToId() != b {
				t.Fatalf("edge %v: %v", e, err)
			}
			frag, err := s.FragmentRepo.GetByID(f)
			if err != nil || frag.GetAssignedEntityId() != a {
				t.Fatalf("fragment %v: %v", f, err)
			}
			checkIDs(t, []graphid.GraphID{e}, s.EdgeRepo.GetEdgeIdsFrom, a)
			checkIDs(t, []graphid.GraphID{e}, s.EdgeRepo.GetEdgeIdsTo, b)
			checkIDs(t, nil, s.EdgeRepo.GetEdgeIdsTo, a)
			checkIDs(t, nil, s.EdgeRepo.GetEdgeIdsFrom, b)
			checkIDs(t, []graphid.GraphID{b}, s.FragmentRepo.GetNodeIds, f)
			checkIDs(t, []graphid.GraphID{e}, s.FragmentRepo.GetEdgeIds, f)
			checkIDs(t, []graphid.GraphID{p}, s.FragmentRepo.GetFragmentsContainingEntity, a)
			checkIDs(t, []graphid.GraphID{f, q}, s.FragmentRepo.GetFragmentsContainingEntity, b)
			checkIDs(t, []graphid.GraphID{p, f}, s.FragmentRepo.GetFragmentsContainingEntity, e)
			for id, want := range map[graphid.GraphID]map[string]any{
				a: {"label": label}, b: {"seq": seq, "tail": label}, e: {"weight": seq},
			} {
				err := s.VisitAttributes(id, func(attr *entities.Attribute) (bool, error) {
					key := string(attr.Name)
					if want[key] != attr.Value {
						t.Fatalf("row %d, %v.%s = %v, want %v", i+1, id, key, attr.Value, want[key])
					}
					delete(want, key)
					return true, nil
				})
				if err != nil || len(want) != 0 {
					t.Fatalf("attributes for %v: missing %v, err %v", id, want, err)
				}
			}
		}
		checkIDs(t, sources, s.FragmentRepo.GetNodeIds, p)
		checkIDs(t, edges, s.FragmentRepo.GetEdgeIds, p)
		checkIDs(t, targets, s.FragmentRepo.GetNodeIds, q)
		checkIDs(t, nil, s.FragmentRepo.GetEdgeIds, q)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestMixedWriteMatrix(t *testing.T) {
	runWriteSizes(t, []int{0, 1, 2, 16, 127, 128, 129, 255, 256, 257, 1024})
}

func runWriteSizes(t *testing.T, sizes []int) {
	for _, layout := range []string{"keys", "blocks"} {
		for _, n := range sizes {
			t.Run(fmt.Sprintf("%s/rows_%d", layout, n), func(t *testing.T) {
				cfg := &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: layout, MachineID: 1}}
				db := matrixDB(t, cfg)
				client := newQueryTestClient(t, &MetaDBService{Mdb: db})
				matrixQuery(t, client, seedWrite, nil, codes.OK)
				seed := graphDigest(t, db)
				db = matrixDB(t, cfg)
				client = newQueryTestClient(t, &MetaDBService{Mdb: db})
				batch := mixedBatch(n)
				if n == query.MAX_WRITE_ROWS {
					matrixQuery(t, client, mixedWrite, mixedBatch(n+1), codes.ResourceExhausted)
					matrixQuery(t, client, strings.Replace(mixedWrite, "RETURN", "UPDATE a SET extra = 1; RETURN", 1), batch, codes.ResourceExhausted)
				}
				if n > 0 {
					batch.Rows[n-1].Values[2] = matrixID("fragment-999999:1")
					matrixQuery(t, client, mixedWrite, batch, codes.NotFound)
					if graphDigest(t, db) != seed {
						t.Fatal("late failure left partial data")
					}
					batch.Rows[n-1].Values[2] = matrixID("fragment-2:1")
					db = matrixDB(t, cfg)
					client = newQueryTestClient(t, &MetaDBService{Mdb: db})
				}
				rows := matrixQuery(t, client, mixedWrite, batch, codes.OK)
				if len(rows) != n {
					t.Fatalf("got %d rows, want %d", len(rows), n)
				}
				if err := db.Close(); err != nil {
					t.Fatal(err)
				}
				// With -race, Pebble records a stack for every table iterator.
				// Give the cascade time to finish so we can verify all records and indexes.
				cascadeCfg := *cfg
				cascadeCfg.Query.TimeoutMS = 120_000
				db = matrixDB(t, &cascadeCfg)
				checkMixedGraph(t, db, rows)
				remove := &pb.QueryRowBatch{Columns: []*pb.QueryInputColumn{{Name: "id", Type: pb.QueryInputType_QUERY_INPUT_TYPE_GRAPH_ID}}}
				for _, row := range rows {
					remove.Rows = append(remove.Rows, &pb.QueryInputRow{Values: []*pb.QueryInputValue{matrixID(row.Values[0].GetGraphIdText())}})
				}
				client = newQueryTestClient(t, &MetaDBService{Mdb: db})
				matrixQuery(t, client, "WRITE FOR r IN $rows { DELETE NODE(r.id) CASCADE; }", remove, codes.OK)
				if graphDigest(t, db) != seed {
					t.Fatal("cascade did not restore original records and indexes")
				}
			})
		}
	}
}

func mixedPlan(t *testing.T, n int) *query.Plan {
	t.Helper()
	req := &pb.QueryRequest{Text: mixedWrite, TypedParameters: map[string]*pb.QueryParameter{
		"rows": {Value: &pb.QueryParameter_RowBatch{RowBatch: mixedBatch(n)}},
	}}
	inputs, err := queryinput.Decode(req, proto.Size(req), config.QueryLimits{}.Effective())
	if err != nil {
		t.Fatal(err)
	}
	plan, err := query.CompileRequest(req.GetText(), inputs)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func TestMixedWriteCancellation(t *testing.T) {
	const n = 257
	plan := mixedPlan(t, n)
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			cfg := &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: layout, MachineID: 1}}
			db := matrixDB(t, cfg)
			matrixQuery(t, newQueryTestClient(t, &MetaDBService{Mdb: db}), seedWrite, nil, codes.OK)
			seed := graphDigest(t, db)
			db = matrixDB(t, cfg)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			staged := 0
			result, err := queryexec.ExecutePlanChecked(ctx, db, plan, func(r queryexec.Result) error {
				staged = len(r.Rows)
				cancel()
				return nil
			})
			if staged != n || !errors.Is(err, context.Canceled) || len(result.Rows) != 0 {
				t.Fatalf("staged %d, returned %d, err %v", staged, len(result.Rows), err)
			}
			if graphDigest(t, db) != seed {
				t.Fatal("canceled batch changed graph data")
			}
		})
	}
}

func TestMixedWriteCyclicCascade(t *testing.T) {
	const graph = `WRITE {
		CREATE NODE AS a; CREATE NODE AS b; CREATE NODE AS c;
		CREATE EDGE FROM a TO b AS e; CREATE EDGE FROM a TO b AS parallel;
		CREATE EDGE FROM b TO b AS loop;
		CREATE FRAGMENT FOR a AS f; CREATE FRAGMENT FOR b AS g; CREATE FRAGMENT FOR e AS h;
		ADD b TO f; ADD e TO f; ADD c TO g; ADD c TO h; ADD a TO g;
		UPDATE e SET weight = 7; UPDATE b SET name = 'test';
	}`
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			cfg := &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: layout, MachineID: 1}}
			empty := graphDigest(t, matrixDB(t, cfg))
			db := matrixDB(t, cfg)
			matrixQuery(t, newQueryTestClient(t, &MetaDBService{Mdb: db}), graph, nil, codes.OK)
			before := graphDigest(t, db)
			db = matrixDB(t, cfg)
			client := newQueryTestClient(t, &MetaDBService{Mdb: db})
			// Deleting the fragment would indirectly delete its protected owner.
			matrixQuery(t, client, `WRITE {
				UPDATE EDGE('edge-1:1') SET weight = 10;
				DELETE FRAGMENT('fragment-1:1') CASCADE;
			}`, nil, codes.FailedPrecondition)
			if graphDigest(t, db) != before {
				t.Fatal("failed cascade changed graph data")
			}
			db = matrixDB(t, cfg)
			client = newQueryTestClient(t, &MetaDBService{Mdb: db})
			matrixQuery(t, client, "WRITE { DELETE NODE('node-1:1') CASCADE; }", nil, codes.OK)
			if graphDigest(t, db) != empty {
				t.Fatal("cascade left graph records or index entries")
			}
		})
	}
}

// Exit without Close after one acknowledged transaction and a second staged
// transaction. Reopening must recover exactly the graph from the first reply.
func TestMixedWriteProcessExit(t *testing.T) {
	const child = "METAGRAPH_TEST_EXIT_LAYOUT"
	const exitBeforeCommit = 42
	const n = 129
	if layout := os.Getenv(child); layout != "" {
		db := matrixDB(t, &config.Config{System: config.SystemConfig{PebbleDir: "db", PebbleLayout: layout, MachineID: 1}})
		client := newQueryTestClient(t, &MetaDBService{Mdb: db})
		matrixQuery(t, client, seedWrite, nil, codes.OK)
		rows := matrixQuery(t, client, mixedWrite, mixedBatch(n), codes.OK)
		data, err := proto.Marshal(&pb.QueryRows{Rows: rows})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile("reply.pb", data, 0600); err != nil {
			t.Fatal(err)
		}
		_, err = queryexec.ExecutePlanChecked(context.Background(), db, mixedPlan(t, n), func(r queryexec.Result) error {
			if len(r.Rows) == n {
				os.Exit(exitBeforeCommit)
			}
			return errors.New("incomplete staged rows")
		})
		t.Fatalf("expected process exit before commit, got %v", err)
	}

	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, layout := range []string{"keys", "blocks"} {
		t.Run(layout, func(t *testing.T) {
			dir := t.TempDir()
			cmd := exec.Command(binary, "-test.run=^TestMixedWriteProcessExit$")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), child+"="+layout)
			out, err := cmd.CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != exitBeforeCommit {
				t.Fatalf("child: %v\n%s", err, out)
			}
			data, err := os.ReadFile(filepath.Join(dir, "reply.pb"))
			if err != nil {
				t.Fatal(err)
			}
			var reply pb.QueryRows
			if err := proto.Unmarshal(data, &reply); err != nil || len(reply.Rows) != n {
				t.Fatalf("acknowledged %d rows: %v", len(reply.Rows), err)
			}
			db := matrixDB(t, &config.Config{System: config.SystemConfig{PebbleDir: filepath.Join(dir, "db"), PebbleLayout: layout, MachineID: 1}})
			checkMixedGraph(t, db, reply.Rows)
		})
	}
}
