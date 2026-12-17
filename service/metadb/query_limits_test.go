package metadb

import (
	"context"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
)

func TestQueryWorkLimitAndDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	db := openQueryContractDatabase(t, &config.Config{System: config.SystemConfig{
		PebbleDir: t.TempDir(), PebbleLayout: "blocks", MachineID: 1,
	}})
	const levels, leafMembers = 9, 4096
	fragments := make([]*entities.Fragment, levels)
	if err := db.WithStorageRequest(ctx, true, func(write *database.MetagraphDb) error {
		for i := range fragments {
			f := entities.NewFragment(nil, nil)
			f.SetGraphId(queryFixtureID(graphid.ENTITY_TYPE_FRAGMENT, i+1))
			if err := write.FragmentRepo.Set(f); err != nil {
				return err
			}
			fragments[i] = f
		}
		// Из первого фрагмента лист достижим по 256 путям.
		// Все 4096 участников листа учитываются в лимите для каждого вхождения.
		for i := range fragments[:len(fragments)-1] {
			for j := range 2 {
				n := entities.NewNode()
				n.SetGraphId(queryFixtureID(graphid.ENTITY_TYPE_NODE, 2*i+j+1))
				n.SetAssignedFragment(fragments[i+1])
				if err := write.NodeRepo.Set(n); err != nil {
					return err
				}
				if err := write.FragmentRepo.AddNodeInclusion(fragments[i].Id, n.Id); err != nil {
					return err
				}
			}
		}
		for i := range leafMembers {
			n := entities.NewNode()
			n.SetGraphId(queryFixtureID(graphid.ENTITY_TYPE_NODE, 2*levels+i+1))
			if err := write.NodeRepo.Set(n); err != nil {
				return err
			}
			if err := write.FragmentRepo.AddNodeInclusion(fragments[levels-1].Id, n.Id); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	client := newQueryTCPClient(t, db)
	root := fragments[0].Id.Marshall()
	shorter := fragments[levels-1].Id.Marshall()
	got, err := client.Query(ctx, queryRequest(queryS5, shorter))
	if err != nil {
		t.Fatalf("S5 below work limit: %v", err)
	}
	rows := got.GetRows().GetRows()
	if len(rows) != 1 || len(rows[0].GetValues()) != 2 ||
		rows[0].GetValues()[0].GetInteger() != leafMembers || rows[0].GetValues()[1].GetInteger() != 1 {
		t.Fatalf("S5 below work limit: %v", got)
	}

	// Проверяем истечение срока независимо от скорости достижения лимита работы.
	deadline, expire := context.WithDeadline(ctx, time.Now())
	defer expire()
	got, err = client.Query(deadline, queryRequest(queryS5, root))
	if got != nil || status.Code(err) != codes.DeadlineExceeded {
		t.Fatalf("client deadline: got %v, %v", got, err)
	}
	service := &MetaDBService{Mdb: db}
	got, err = service.Query(deadline, queryRequest(queryS5, root))
	if got != nil || status.Code(err) != codes.DeadlineExceeded {
		t.Fatalf("server deadline: got %v, %v", got, err)
	}

	got, err = client.Query(ctx, queryRequest(queryS5, root))
	if got != nil || status.Code(err) != codes.ResourceExhausted {
		t.Fatalf("work limit: got %v, %v", got, err)
	}

	// The same connection remains usable after both failed requests.
	got, err = client.Query(ctx, queryRequest(queryFragment, root))
	if err != nil || len(got.GetRows().GetRows()) != 1 {
		t.Fatalf("point query after the failures: got %v, %v", got, err)
	}
}

func TestQueryCompileLimitsOverRPC(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// A closed DB ensures that neither successful EXPLAIN nor a diagnostic opens a snapshot.
	db := openQueryTestDatabase(t)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	client := newQueryTCPClient(t, db)
	root := queryFixtureID(graphid.ENTITY_TYPE_FRAGMENT, 1).Marshall()
	const prefix = "EXPLAIN FROM FRAGMENT_BY_ID($root) AS f RETURN "
	nested := func(depth int) string {
		return prefix + strings.Repeat("(", depth) + "f._id" + strings.Repeat(")", depth)
	}
	atTextLimit := prefix + "f._id"
	atTextLimit += " //" + strings.Repeat("я", (query.MAX_TEXT_BYTES-len(atTextLimit)-3)/2)
	atTextLimit += strings.Repeat(" ", query.MAX_TEXT_BYTES-len(atTextLimit))
	for _, tc := range []struct {
		name string
		text string
		code codes.Code
	}{
		{"depth at limit", nested(query.MAX_EXPRESSION_DEPTH), codes.OK},
		{"depth over limit", nested(query.MAX_EXPRESSION_DEPTH + 1), codes.ResourceExhausted},
		{"text at limit", atTextLimit, codes.OK},
		{"text over limit", atTextLimit + " ", codes.ResourceExhausted},
		{"invalid type", prefix + "SIZE(f) AS n", codes.InvalidArgument},
		{"storage unavailable", queryFragment, codes.Internal},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := client.Query(ctx, queryRequest(tc.text, root))
			if status.Code(err) != tc.code || (tc.code == codes.OK && got.GetExplanation().GetPhysical() == "") ||
				(tc.code != codes.OK && got != nil) {
				t.Fatalf("request returned a response=%t, error=%v, want %v", got != nil, err, tc.code)
			}
		})
	}
}
