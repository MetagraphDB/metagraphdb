package metadb

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/security"
	"metagraph-db/service/metadb/pb"
)

const testKey = "test-key-00000000000000000000000000"

type actor struct {
	t            *testing.T
	client       pb.MetagraphDBClient
	name, domain string
}

func (a actor) ctx() context.Context {
	return metadata.NewOutgoingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+a.name+":"+testKey, "metagraph-domain", a.domain))
}

func (a actor) call(text string, want codes.Code) []*pb.QueryRow {
	a.t.Helper()
	out, err := a.client.Query(a.ctx(), &pb.QueryRequest{Text: text, GraphIdFormat: pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_TEXT})
	if status.Code(err) != want {
		a.t.Fatalf("%s/%s %s: %v %v, want %v", a.name, a.domain, text, out, err, want)
	}
	return out.GetRows().GetRows()
}

func (a actor) run(text string) []*pb.QueryRow { a.t.Helper(); return a.call(text, codes.OK) }
func (a actor) count(n int, text string) {
	a.t.Helper()
	rows := a.run(text)
	if len(rows) != n {
		a.t.Fatalf("%s: got %v want %d", text, rows, n)
	}
}

func secured(t *testing.T, layout string, keys bool) (*MetaDBService, actor) {
	cfg := &config.Config{System: config.SystemConfig{PebbleDir: t.TempDir(), PebbleLayout: layout, PebbleEntityIDKeys: keys, MachineID: 1, PebbleBatchMin: 1}, Security: &config.SecurityConfig{Identities: config.SecurityMode{Mode: "catalog"}, AccessControl: config.SecurityMode{Mode: "catalog"}}}
	m := openQueryContractDatabase(t, cfg)
	h, _ := security.Hash("service", testKey)
	c := security.NewCatalog()
	c.Admin = "root"
	c.Users["root"] = &security.User{Name: "root", Kind: "service", Hash: h}
	if err := m.WithStorageRequest(context.Background(), true, func(tx *database.MetagraphDb) error { return c.Save(tx.Metastore) }); err != nil {
		t.Fatal(err)
	}
	svc, err := NewService(context.Background(), m)
	if err != nil {
		t.Fatal(err)
	}
	return svc, actor{t, newQueryTestClient(t, svc), "root", "public"}
}

func TestDomainRBAC(t *testing.T) {
	for _, layout := range []string{"blocks", "keys"} {
		for _, keys := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s-%v", layout, keys), func(t *testing.T) {
				svc, a := secured(t, layout, keys)
				if _, err := a.client.Metadata(context.Background(), &pb.NoOp{}); status.Code(err) != codes.Unauthenticated {
					t.Fatal(err)
				}
				a.run("CREATE DOMAIN mdm")
				a.run("CREATE DOMAIN crm")
				a.domain = "mdm"
				a.run("CREATE TYPE mdm.Person ON NODE EXPLICIT (name string, phone string)")
				a.run("CREATE ROLE reader")
				a.run("CREATE ROLE manager")
				a.run("GRANT reader TO manager")
				a.call("GRANT manager TO reader", codes.InvalidArgument)
				a.run("CREATE SERVICE ACCOUNT ivan TOKEN '" + testKey + "' DEFAULT DOMAIN crm")
				a.run("GRANT manager TO ivan")
				a.run("GRANT USAGE ON DOMAIN crm TO reader")
				a.run("GRANT USAGE ON TYPE mdm.Person IN DOMAIN crm TO reader")
				a.run("GRANT READ, READ (name, salary), EXPAND, REFERENCES ON EXPOSED TYPE mdm.Person IN DOMAIN crm TO reader")
				a.run("GRANT READ, READ (name), CREATE, UPDATE (name), REFERENCES ON OWNED NODE IN DOMAIN crm TO reader")
				a.run("GRANT READ, TRAVERSE, CREATE ON OWNED EDGE IN DOMAIN crm TO reader")
				a.run("CREATE POLICY mdm.share ON TYPE mdm.Person ALLOW READ, READ (name,phone), EXPAND, REFERENCES")
				a.run("WRITE { CREATE NODE OF TYPE Person AS v SET salary = 99, name='Vasya',phone='secret'; CREATE NODE OF TYPE Person AS p SET name='Petya'; CREATE NODE AS h SET name='HR'; CREATE FRAGMENT FOR v AS f; ADD h TO f; CREATE EDGE FROM v TO p AS e; RETURN v._id,p._id AS other_id }")
				a.run("CREATE VIEW mdm.people AS FROM TYPE(Person) AS p RETURN p.name AS label, p.salary AS salary")
				a.run("GRANT READ ON VIEW mdm.people IN DOMAIN crm TO reader")
				b := a
				b.name = "ivan"
				b.domain = "crm"
				b.call("SHOW DOMAINS", codes.PermissionDenied)
				b.call("SHOW EXPOSURES", codes.PermissionDenied)
				available := b.run("SHOW AVAILABLE DOMAINS")
				if len(available) != 1 || available[0].Values[0].GetStringValue() != "crm" {
					t.Fatal(available)
				}
				if len(b.run("SHOW CURRENT PRIVILEGES")) == 0 {
					t.Fatal("missing inherited privileges")
				}
				b.count(0, "FROM NODE AS n RETURN n._id")
				b.call("CREATE ROLE x", codes.PermissionDenied)
				a.run("EXPOSE NODE 'node-1:1' TO DOMAIN crm USING POLICY mdm.share")
				a.count(1, "SHOW EXPOSURES")
				a.domain = "crm"
				a.count(1, "SHOW INCOMING EXPOSURES")
				a.count(0, "SHOW EXPOSURES")
				a.domain = "mdm"
				rows := b.run("FROM TYPE(mdm.Person) AS n RETURN n.name,n.phone,n.salary,n._properties")
				if len(rows) != 1 || rows[0].Values[0].GetStringValue() != "Vasya" || !rows[0].Values[1].GetNull() || !rows[0].Values[2].GetNull() || strings.Contains(rows[0].String(), "secret") {
					t.Fatal(rows)
				}
				b.count(0, "FROM NODE AS n WHERE n.salary=99 RETURN n._id")
				b.count(0, "FROM NODE('node-2:1') AS n RETURN n")
				b.count(0, "FROM EDGE AS e RETURN e")
				if v := b.run("FROM VIEW(mdm.people) AS v RETURN v.label, v.salary"); len(v) != 1 || !v[0].Values[1].GetNull() {
					t.Fatal(v)
				}
				if v := b.run("FROM FRAGMENT AS f RETURN SIZE(MEMBERS(f)) AS cnt"); len(v) != 1 || v[0].Values[0].GetInteger() != 0 {
					t.Fatal(v)
				}
				b.call("WRITE { LET x=NODE('node-1:1'); UPDATE x SET name='unauthorized'; }", codes.PermissionDenied)
				b.call("WRITE { LET x=NODE('node-1:1'); DELETE x; }", codes.PermissionDenied)
				b.run("WRITE { LET x=NODE('node-1:1'); CREATE NODE AS c SET name='CRM'; CREATE EDGE FROM c TO x AS k; RETURN c._id }")
				b.count(1, "FROM EDGE AS e RETURN e._id")
				a.call("WRITE { LET x=NODE('node-1:1'); DELETE x; }", codes.PermissionDenied)
				a.run("UNEXPOSE NODE 'node-1:1' FROM DOMAIN crm")
				b.count(1, "FROM NODE AS n RETURN n._id")
				b.count(0, "FROM EDGE AS e RETURN e._id")
				a.count(1, "FROM NODE AS n WHERE n.salary=99 RETURN n._id")
				a.run("REVOKE manager FROM ivan")
				b.call("FROM NODE AS n RETURN n", codes.PermissionDenied)
				a.run("ALTER USER ivan DISABLE")
				b.call("SHOW CURRENT USER", codes.Unauthenticated)
				cfg := svc.Mdb.Config
				if err := svc.Mdb.Close(); err != nil {
					t.Fatal(err)
				}
				unsafe := *cfg
				unsafe.Security = nil
				if m, err := database.NewMetagraphDB(&unsafe); err == nil {
					m.Close()
					t.Fatal("insecure reopen")
				}
				m := openQueryContractDatabase(t, cfg)
				defer m.Close()
				restarted, err := NewService(context.Background(), m)
				if err != nil {
					t.Fatal(err)
				}
				a.client = newQueryTestClient(t, restarted)
				a.count(3, "FROM NODE AS n RETURN n._id")
			})
		}
	}
}

func TestBootstrapPassword(t *testing.T) {
	db := openQueryTestDatabase(t)
	defer db.Close()
	h, _ := security.Hash("user", "initial")
	t.Setenv("MDB_TEST_HASH", h)
	db.Config.Security = &config.SecurityConfig{BootstrapUser: "root", BootstrapHashEnv: "MDB_TEST_HASH", Identities: config.SecurityMode{Mode: "catalog"}, AccessControl: config.SecurityMode{Mode: "catalog"}, RefreshPeriod: time.Second}
	svc, err := NewService(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	client := newQueryTestClient(t, svc)
	for _, v := range []string{"root:bad", "root:initial"} {
		ctx := metadata.NewOutgoingContext(context.Background(), metadata.Pairs("authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(v))))
		_, err := client.Metadata(ctx, &pb.NoOp{})
		if (err == nil) != (v == "root:initial") {
			t.Fatal(err)
		}
	}
}

func TestEdgeProjection(t *testing.T) {
	svc, a := secured(t, "keys", true)
	defer svc.Mdb.Close()
	a.run("CREATE DOMAIN crm")
	a.run("CREATE ROLE readers")
	a.run("CREATE SERVICE ACCOUNT reader TOKEN '" + testKey + "' DEFAULT DOMAIN crm")
	a.run("GRANT readers TO reader")
	a.run("GRANT USAGE ON DOMAIN crm TO readers")
	a.run("GRANT READ, READ (name,phone) ON EXPOSED NODE IN DOMAIN crm TO readers")
	a.run("GRANT READ, EXPAND ON EXPOSED EDGE IN DOMAIN crm TO readers")
	a.run("WRITE { CREATE NODE AS n SET name='Vasya',phone='123'; CREATE NODE AS org SET name='Shop'; CREATE NODE AS hidden; CREATE EDGE FROM n TO org AS e; CREATE FRAGMENT FOR e AS f; ADD n TO f; ADD hidden TO f; }")
	a.run("CREATE POLICY people ON NODE ALLOW READ,READ(name,phone)")
	a.run("CREATE POLICY rel ON EDGE ALLOW READ, TRAVERSE, EXPAND")
	a.run("EXPOSE EDGE 'edge-1:1' TO DOMAIN crm USING POLICY rel")
	a.run("EXPOSE NODE 'node-1:1' TO DOMAIN crm USING POLICY people")
	b := a
	b.domain = "crm"
	b.name = "reader"
	b.count(0, "FROM EDGE AS e RETURN e")
	b.count(0, "FROM EDGE('edge-1:1') AS e RETURN e._id")
	b.count(0, "FROM FRAGMENT AS f RETURN f")
	a.run("EXPOSE NODE 'node-2:1' TO DOMAIN crm USING POLICY people")
	b.count(1, "FROM EDGE AS e RETURN e")
	b.count(1, "FROM EDGE('edge-1:1') AS e RETURN e._id")
	const path = "FROM NODE AS a MATCH (a)-[e]->(b) RETURN e._id"
	b.count(0, path)
	a.run("GRANT TRAVERSE ON EXPOSED EDGE IN DOMAIN crm TO readers")
	b.count(1, path)
	if got := b.run("FROM FRAGMENT AS f RETURN SIZE(MEMBERS(f)) AS cnt"); len(got) != 1 || got[0].Values[0].GetInteger() != 1 {
		t.Fatal(got)
	}
	a.run("REVOKE EXPAND ON EXPOSED EDGE IN DOMAIN crm FROM readers")
	b.count(0, "FROM FRAGMENT AS f RETURN f")
	a.run("ALTER POLICY rel ON EDGE ALLOW READ")
	b.count(0, path)
	b.count(1, "FROM EDGE AS e RETURN e")
	b.count(1, "FROM EDGE('edge-1:1') AS e RETURN e._id")
	a.run("REVOKE READ (phone) ON EXPOSED NODE IN DOMAIN crm FROM readers")
	if got := b.run("FROM NODE AS n WHERE n.name='Vasya' RETURN n.phone"); len(got) != 1 || !got[0].Values[0].GetNull() {
		t.Fatal(got)
	}
	if got := b.run("FROM NODE('node-1:1') AS n RETURN n.name,n.phone"); len(got) != 1 || got[0].Values[0].GetStringValue() != "Vasya" || !got[0].Values[1].GetNull() {
		t.Fatal(got)
	}
	b.count(0, "FROM NODE('node-3:1') AS n RETURN n._id")
	b.count(0, "FROM NODE('node-99:1') AS n RETURN n._id")
	for _, row := range b.run("SHOW PROPERTIES") {
		if strings.Contains(row.String(), "phone") {
			t.Fatal(row)
		}
	}
	a.domain = "crm"
	for _, field := range []string{"phone", "name"} {
		got := a.run("EXPLAIN ACCESS FOR reader READ (" + field + ") ON NODE 'node-1:1'")
		if len(got) < 2 || !strings.Contains(got[0].Values[0].GetStringValue(), fmt.Sprintf("allowed=%t", field == "name")) {
			t.Fatal(got)
		}
	}
	a.domain = "public"
	a.call("DROP POLICY rel", codes.InvalidArgument)
	a.call("DROP DOMAIN crm RESTRICT", codes.InvalidArgument)
	a.run("UNEXPOSE NODE 'node-1:1' FROM DOMAIN crm")
	b.count(0, "FROM EDGE AS e RETURN e")
	b.count(0, "FROM EDGE('edge-1:1') AS e RETURN e._id")
	a.count(1, "FROM EDGE AS e RETURN e")
}

func TestSecuritySessions(t *testing.T) {
	svc, a := secured(t, "blocks", false)
	defer svc.Mdb.Close()
	a.run("CREATE ROLE base")
	a.run("CREATE ROLE delegate")
	a.run("GRANT base TO delegate")
	a.run("CREATE SERVICE ACCOUNT worker TOKEN '" + testKey + "'")
	a.run("GRANT USAGE ON DOMAIN public TO base")
	a.run("GRANT delegate TO worker")
	a.run("GRANT base TO worker")
	b := a
	b.name = "worker"
	session := func() context.Context {
		token := b.run("LOGIN")[0].Values[0].GetStringValue()
		return metadata.NewOutgoingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+token))
	}
	check := func(ctx context.Context, text string, want codes.Code) {
		t.Helper()
		_, err := a.client.Query(ctx, &pb.QueryRequest{Text: text})
		if status.Code(err) != want {
			t.Fatalf("%s: got %v, want %v", text, err, want)
		}
	}
	ctx := session()
	check(ctx, "LOGIN", codes.PermissionDenied)
	check(ctx, "SHOW USERS", codes.PermissionDenied)
	check(ctx, "LOGOUT", codes.OK)
	check(ctx, "SHOW CURRENT USER", codes.Unauthenticated)
	ctx = session()
	a.run("REVOKE delegate FROM worker")
	check(ctx, "SHOW CURRENT ROLES", codes.OK)
	a.run("REVOKE base FROM worker")
	check(ctx, "SHOW CURRENT USER", codes.PermissionDenied)
	a.run("GRANT base TO worker")
	check(ctx, "SHOW CURRENT USER", codes.OK)
	a.run("ALTER USER worker DISABLE")
	a.run("ALTER USER worker ENABLE")
	check(ctx, "SHOW CURRENT USER", codes.Unauthenticated)
	ctx = session()
	a.run("ALTER SERVICE ACCOUNT worker TOKEN '" + testKey + "new'")
	check(ctx, "SHOW CURRENT USER", codes.Unauthenticated)
	b.call("LOGIN", codes.Unauthenticated)
	a.run("DROP SERVICE ACCOUNT worker")
	a.call("DROP ROLE base", codes.InvalidArgument)
	a.run("DROP ROLE delegate")
	a.run("DROP ROLE base")
	a.call("ALTER USER root DISABLE", codes.PermissionDenied)
	a.call("DROP USER root", codes.PermissionDenied)
	a.call("CREATE ROLE ok; CREATE ROLE extra", codes.InvalidArgument)
	a.count(0, "SHOW ROLES")
}

func TestSecurityReload(t *testing.T) {
	dir := t.TempDir()
	put := func(name, body string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path+".tmp", []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".tmp", path); err != nil {
			t.Fatal(err)
		}
	}
	hash, _ := security.Hash("service", testKey)
	t.Setenv("RBAC_HASH", hash)
	put("global/users.yaml", "users: [{name: worker, kind: service, token_hash_env: RBAC_HASH}]")
	put("global/roles.yaml", "roles: [{name: base},{name: operator, inherits: [base]}]")
	put("crm/roles.yaml", "roles: [{name: operator, inherits: [reader]},{name: reader}]")
	const binding = "bindings: [{role: operator, users: [worker]}]"
	put("crm/bindings.yaml", binding)
	put("global/rules.json", `{"version":1,"rules":[{"id":"domain","role":"base","effect":"allow","resource":"domain","domain":"public","actions":["usage"]},{"id":"graph","role":"reader","effect":"allow","resource":"node","actions":["read","create"]}]}`)
	db := openQueryTestDatabase(t)
	defer db.Close()
	db.Config.Security = &config.SecurityConfig{ConfigDir: dir, Recursive: true, RefreshPeriod: 15 * time.Millisecond, Identities: config.SecurityMode{Mode: "file"}, AccessControl: config.SecurityMode{Mode: "file"}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc, err := NewService(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	a := actor{t, newQueryTestClient(t, svc), "worker", "public"}
	a.count(3, "SHOW CURRENT ROLES")
	a.call("CREATE USER one PASSWORD 'p'", codes.PermissionDenied)
	a.call("GRANT base TO worker", codes.PermissionDenied)
	a.call("GRANT READ ON NODE TO reader", codes.PermissionDenied)
	a.run("WRITE {CREATE NODE AS n;}")
	const scan = "FROM NODE AS n RETURN n._id"
	a.count(1, scan)
	token := a.run("LOGIN")[0].Values[0].GetStringValue()
	login := metadata.NewOutgoingContext(ctx, metadata.Pairs("authorization", "Bearer "+token))
	wait := func(want codes.Code, n int) {
		t.Helper()
		until := time.Now().Add(4 * time.Second)
		for {
			r, err := a.client.Query(a.ctx(), &pb.QueryRequest{Text: scan})
			if status.Code(err) == want && len(r.GetRows().GetRows()) == n {
				return
			}
			if time.Now().After(until) {
				t.Fatalf("wanted %v/%d got %v %v", want, n, r, err)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	put("crm/rules.json", `{"version":1,"rules":[{"id":"block","priority":-1,"user_regex":"work.*","effect":"deny","resource":"node","actions":["read"]}]}`)
	wait(codes.OK, 0)
	put("crm/rules.json", "{")
	wait(codes.Unavailable, 0)
	put("crm/rules.json", `{"version":1,"rules":[]}`)
	wait(codes.OK, 1)
	if _, err := a.client.Metadata(login, &pb.NoOp{}); status.Code(err) != codes.Unauthenticated {
		t.Fatal(err)
	}
	put("crm/bindings.yaml", "bindings: []")
	wait(codes.PermissionDenied, 0)
	put("crm/bindings.yaml", binding)
	wait(codes.OK, 1)
	put("crm/users.yaml", "users: [{name: worker, enabled: false}]")
	wait(codes.Unauthenticated, 0)
}

func TestDomainTypedWriteAndBindings(t *testing.T) {
	svc, a := secured(t, "keys", false)
	defer svc.Mdb.Close()
	a.run("CREATE TYPE Person ON NODE EXPLICIT (name string)")
	a.run("CREATE ROLE editor")
	a.run("CREATE SERVICE ACCOUNT worker TOKEN '" + testKey + "'")
	a.run("GRANT editor TO worker")
	a.run("GRANT USAGE ON DOMAIN public TO editor")
	a.run("GRANT USAGE ON TYPE Person TO editor")
	a.run("GRANT CREATE, READ, READ(name), UPDATE(name) ON OWNED TYPE Person TO editor")
	b := a
	b.name = "worker"
	b.call("WRITE { CREATE NODE AS n; }", codes.PermissionDenied)
	b.run("WRITE { CREATE NODE OF TYPE Person AS n SET name='Mary'; }")
	b.call("WRITE { CREATE NODE OF TYPE Person AS n SET name='X', salary=9; }", codes.PermissionDenied)
	b.call("WRITE { LET x=NODE('node-1:1'); UPDATE x SET name='A', salary=1; }", codes.PermissionDenied)
	a.count(1, "FROM NODE AS n WHERE n.name='Mary' RETURN n")
	a.count(1, "FROM NODE AS n RETURN n")
	a.run("CREATE FUNCTION amount(x) AS x * 2")
	a.run("CREATE FUNCTION total(x) AS amount(x) + 1")
	a.run("CREATE DOMAIN finance")
	a.domain = "finance"
	a.run("CREATE FUNCTION amount(x) AS x * 10")
	a.run("CREATE TYPE Person ON NODE EXPLICIT (name string)")
	a.run("WRITE { CREATE NODE OF TYPE Person AS n SET name='John'; }")
	rows := a.run("FROM TYPE(Person) AS n RETURN amount(1) AS local_value, public.total(1) AS other_value")
	if len(rows) != 1 || rows[0].Values[0].GetInteger() != 10 || rows[0].Values[1].GetInteger() != 3 {
		t.Fatal(rows)
	}
	a.count(0, "FROM TYPE(public.Person) AS n RETURN n")
	b.count(1, "FROM TYPE(Person) AS n RETURN n")
}

func TestSecurityCombined(t *testing.T) {
	svc, a := secured(t, "keys", false)
	defer svc.Mdb.Close()
	a.run("WRITE { CREATE NODE AS n SET name='John', phone='123', salary=1; }")
	a.run("CREATE ROLE reader")
	a.run("CREATE SERVICE ACCOUNT worker TOKEN '" + testKey + "'")
	a.run("GRANT reader TO worker")
	a.run("GRANT USAGE ON DOMAIN public TO reader")
	a.run("GRANT READ, READ (name,phone) ON NODE TO reader")
	dir := t.TempDir()
	rules := `{"version":1,"rules":[
 {"id":"context","resource":"domain","effect":"allow","actions":["usage"]},
 {"id":"nodes","resource":"node","effect":"allow","actions":["read"]},
 {"id":"fields","resource":"node","role":"reader","effect":"allow","fields":["name","salary"],"actions":["read_field"]}
 ]}`
	if err := os.WriteFile(filepath.Join(dir, "rules.json"), []byte(rules), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := svc.Mdb.Config.Security
	cfg.AccessControl.Mode = "combined"
	cfg.ConfigDir = dir
	cfg.RefreshPeriod = time.Minute
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	combined, err := NewService(ctx, svc.Mdb)
	if err != nil {
		t.Fatal(err)
	}
	b := actor{t, newQueryTestClient(t, combined), "worker", "public"}
	rows := b.run("FROM NODE AS n RETURN n.name,n.phone,n.salary")
	if len(rows) != 1 || rows[0].Values[0].GetStringValue() != "John" || !rows[0].Values[1].GetNull() || !rows[0].Values[2].GetNull() {
		t.Fatal(rows)
	}
	b.name = "root"
	b.call("CREATE DOMAIN finance", codes.PermissionDenied)
}

func TestSecurityConcurrentRevocation(t *testing.T) {
	svc, a := secured(t, "keys", false)
	defer svc.Mdb.Close()
	a.run("CREATE ROLE reader")
	a.run("CREATE SERVICE ACCOUNT worker TOKEN '" + testKey + "'")
	a.run("GRANT reader TO worker")
	a.run("GRANT USAGE ON DOMAIN public TO reader")
	a.run("GRANT READ ON NODE TO reader")
	a.run("WRITE {CREATE NODE AS n;}")
	b := a
	b.name = "worker"
	start := make(chan struct{})
	done := make(chan error, 12)
	revoked := make(chan struct{})
	for range 12 {
		go func() {
			<-start
			for i := 0; i < 5; i++ {
				after := false
				select {
				case <-revoked:
					after = true
				default:
				}
				r, err := b.client.Query(b.ctx(), &pb.QueryRequest{Text: "FROM NODE AS n RETURN n._id"})
				if err != nil {
					done <- err
					return
				}
				if after && len(r.GetRows().Rows) != 0 {
					done <- fmt.Errorf("stale read after revoke")
					return
				}
			}
			done <- nil
		}()
	}
	close(start)
	a.run("REVOKE READ ON NODE FROM reader")
	close(revoked)
	for range 12 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	b.count(0, "FROM NODE AS n RETURN n._id")
}

func BenchmarkSecurityProjection(b *testing.B) {
	for _, protected := range []bool{false, true} {
		b.Run(fmt.Sprintf("protected=%t", protected), func(b *testing.B) {
			m, err := database.NewMetagraphDB(&config.Config{System: config.SystemConfig{PebbleDir: b.TempDir(), PebbleLayout: "keys", PebbleBatchMin: 1, MachineID: 1}})
			if err != nil {
				b.Fatal(err)
			}
			defer m.Close()
			svc := &MetaDBService{Mdb: m}
			ctx := context.Background()
			var text strings.Builder
			text.WriteString("WRITE {")
			for i := 0; i < 100; i++ {
				fmt.Fprintf(&text, "CREATE NODE AS n%d SET name='N', phone='123';", i)
			}
			text.WriteString("}")
			if _, err := svc.Query(ctx, &pb.QueryRequest{Text: text.String()}); err != nil {
				b.Fatal(err)
			}
			if protected {
				m.Config.Security = &config.SecurityConfig{Identities: config.SecurityMode{Mode: "catalog"}, AccessControl: config.SecurityMode{Mode: "catalog"}}
				c := security.NewCatalog()
				h, _ := security.Hash("service", testKey)
				c.Admin = "bench"
				c.Users[c.Admin] = &security.User{Name: c.Admin, Kind: "service", Hash: h}
				if err := m.WithStorageRequest(ctx, true, func(tx *database.MetagraphDb) error { return c.Save(tx.Metastore) }); err != nil {
					b.Fatal(err)
				}
				svc, err = NewService(ctx, m)
				if err != nil {
					b.Fatal(err)
				}
				ctx = metadata.NewIncomingContext(ctx, metadata.Pairs("authorization", "Bearer bench:"+testKey))
			}
			req := &pb.QueryRequest{Text: "FROM NODE AS n RETURN n.name"}
			b.ResetTimer()
			for range b.N {
				out, err := svc.Query(ctx, req)
				if err != nil || len(out.GetRows().Rows) != 100 {
					b.Fatalf("unexpected response: %v", err)
				}
			}
		})
	}
}

func TestSecurityReplicaMarker(t *testing.T) {
	mc, sc := replicationFixture(t, "keys")
	master, slave := matrixDB(t, mc), matrixDB(t, sc)
	client := newQueryTestClient(t, &MetaDBService{Mdb: slave})
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := master.WithStorageRequest(ctx, true, func(tx *database.MetagraphDb) error { return security.NewCatalog().Save(tx.Metastore) }); err != nil {
		t.Fatal(err)
	}
	stopMaster := startReplication(t, master)
	defer stopMaster()
	stopSlave := startReplication(t, slave)
	defer stopSlave()
	if err := slave.Replication().Wait(ctx, master.Replication().Position().Token()); err != nil {
		t.Fatal(err)
	}
	matrixQuery(t, client, "FROM NODE AS n RETURN n._id", nil, codes.PermissionDenied)
	matrixQuery(t, client, "SHOW PROPERTIES", nil, codes.PermissionDenied)
}

// Exercise one physical person with two source IDs. Each source owns its ID
// and MDM owns the containing fragment. Nothing is copied on publication.
func TestDomainMDMSplit(t *testing.T) {
	svc, a := secured(t, "blocks", true)
	defer svc.Mdb.Close()
	for _, d := range []string{"mdm", "crm", "hr"} {
		a.run("CREATE DOMAIN " + d)
	}
	a.run("CREATE ROLE integration")
	a.run("CREATE SERVICE ACCOUNT agent TOKEN '" + testKey + "'")
	a.run("GRANT integration TO agent")
	for _, d := range []string{"crm", "hr"} {
		a.domain = d
		a.run("GRANT USAGE ON DOMAIN " + d + " TO integration")
		a.run("GRANT READ,READ(external_id) ON OWNED NODE TO integration")
		a.run("GRANT READ,READ(name,salary),EXPAND ON EXPOSED NODE TO integration")
		a.run("WRITE { CREATE NODE AS n SET external_id='" + d + "-123'; }")
		a.run("CREATE POLICY source_id ON NODE ALLOW READ, REFERENCES, READ(external_id)")
	}
	a.domain = "mdm"
	a.run("WRITE { CREATE NODE AS v SET name='Vasya', salary=100; CREATE NODE AS p SET name='Petya'; CREATE FRAGMENT FOR v AS f; CREATE FRAGMENT FOR p AS g; }")
	a.call("WRITE { ADD NODE('node-1:1') TO FRAGMENT('fragment-1:1'); }", codes.PermissionDenied)
	for i, d := range []string{"crm", "hr"} {
		a.domain = d
		a.run(fmt.Sprintf("EXPOSE NODE 'node-%d:1' TO DOMAIN mdm USING POLICY source_id", i+1))
	}
	a.domain = "mdm"
	a.run("WRITE { LET f=FRAGMENT('fragment-1:1'); ADD NODE('node-1:1') TO f; ADD NODE('node-2:1') TO f; }")
	a.run("CREATE POLICY card ON NODE ALLOW READ,READ(name),EXPAND")
	a.run("CREATE POLICY payroll ON NODE ALLOW READ,READ(name,salary),EXPAND")
	b := a
	b.name = "agent"
	b.domain = "crm"
	const containers = "FROM NODE AS n MATCH FRAGMENT f CONTAINING n DIRECTLY RETURN f._id"
	b.count(0, containers)
	b.count(1, "FROM NODE AS n RETURN n")
	a.run("EXPOSE NODE 'node-3:1' TO DOMAIN crm USING POLICY card")
	a.run("EXPOSE NODE 'node-3:1' TO DOMAIN hr USING POLICY payroll")
	for _, d := range []string{"crm", "hr", "crm"} {
		b.domain = d
		b.count(1, containers)
		rows := b.run("FROM NODE AS n WHERE n.name='Vasya' RETURN n._id,n.salary")
		if len(rows) != 1 || rows[0].Values[0].GetGraphIdText() != "node-3:1" || rows[0].Values[1].GetNull() != (d == "crm") {
			t.Fatal(rows)
		}
		if rows := b.run("FROM FRAGMENT AS f MATCH MEMBER NODE n IN FRAGMENT f RETURN n.external_id"); len(rows) != 1 || rows[0].Values[0].GetStringValue() != d+"-123" {
			t.Fatal(rows)
		}
	}
	b.count(0, "FROM NODE AS n WHERE EXISTS { FROM NODE AS x WHERE x.salary=100 RETURN x._id } RETURN n")
	a.run("UNEXPOSE NODE 'node-3:1' FROM DOMAIN crm")
	a.run("WRITE { LET n=NODE('node-1:1'); REMOVE n FROM FRAGMENT('fragment-1:1'); ADD n TO FRAGMENT('fragment-2:1'); }")
	b.count(0, containers)
	b.count(1, "FROM NODE AS n RETURN n")
	a.run("EXPOSE NODE 'node-4:1' TO DOMAIN crm USING POLICY card")
	b.count(1, containers)
	b.count(1, "FROM NODE AS n WHERE n.name='Petya' RETURN n._id")
	b.count(0, "FROM NODE AS n WHERE n.name='Vasya' RETURN n._id")
	b.domain = "hr"
	b.count(1, "FROM NODE AS n WHERE n.salary=100 RETURN n")
}

func TestSecurityLegacyAndAccountRotation(t *testing.T) {
	m := openQueryTestDatabase(t)
	defer m.Close()
	client := newQueryTestClient(t, &MetaDBService{Mdb: m})
	matrixQuery(t, client, "CREATE TYPE Legacy ON NODE EXPLICIT (label string)", nil, codes.OK)
	matrixQuery(t, client, "WRITE {CREATE NODE OF TYPE Legacy AS n SET label='old';}", nil, codes.OK)
	h, _ := security.Hash("user", "temporary")
	t.Setenv("BOOT_HASH", h)
	m.Config.Security = &config.SecurityConfig{Identities: config.SecurityMode{Mode: "catalog"}, AccessControl: config.SecurityMode{Mode: "catalog"}, BootstrapUser: "admin", BootstrapHashEnv: "BOOT_HASH"}
	svc, err := NewService(context.Background(), m)
	if err != nil {
		t.Fatal(err)
	}
	client = newQueryTestClient(t, svc)
	login := func(name, pass string, want codes.Code) context.Context {
		t.Helper()
		ctx := metadata.NewOutgoingContext(context.Background(), metadata.Pairs("authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(name+":"+pass))))
		res, err := client.Query(ctx, &pb.QueryRequest{Text: "LOGIN"})
		if status.Code(err) != want {
			t.Fatal(err)
		}
		if want != codes.OK {
			return nil
		}
		return metadata.NewOutgoingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+res.GetRows().Rows[0].Values[0].GetStringValue()))
	}
	admin := login("admin", "temporary", codes.OK)
	run := func(ctx context.Context, q string, want codes.Code) *pb.QueryResponse {
		t.Helper()
		r, err := client.Query(ctx, &pb.QueryRequest{Text: q})
		if status.Code(err) != want {
			t.Fatalf("%s: %v", q, err)
		}
		return r
	}
	run(admin, "CREATE USER alex PASSWORD 'oldpassword'", codes.OK)
	run(admin, "CREATE ROLE legacy_reader", codes.OK)
	run(admin, "GRANT legacy_reader TO alex", codes.OK)
	run(admin, "GRANT USAGE ON DOMAIN public TO legacy_reader", codes.OK)
	run(admin, "GRANT USAGE ON TYPE public.Legacy TO legacy_reader", codes.OK)
	run(admin, "GRANT READ, READ(label) ON OWNED TYPE public.Legacy TO legacy_reader", codes.OK)
	alex := login("alex", "oldpassword", codes.OK)
	const selectLegacy = "FROM TYPE(public.Legacy) AS n RETURN n.label"
	if got := run(alex, selectLegacy, codes.OK).GetRows().Rows; len(got) != 1 || got[0].Values[0].GetStringValue() != "old" {
		t.Fatal(got)
	}
	run(alex, "SHOW USERS", codes.PermissionDenied)
	run(alex, "EXPLAIN FROM NODE AS n RETURN n", codes.PermissionDenied)
	run(admin, "ALTER USER alex PASSWORD 'newpassword'", codes.OK)
	run(alex, selectLegacy, codes.Unauthenticated)
	login("alex", "oldpassword", codes.Unauthenticated)
	alex = login("alex", "newpassword", codes.OK)
	run(alex, selectLegacy, codes.OK)
	run(admin, "DROP USER alex", codes.OK)
	run(alex, selectLegacy, codes.Unauthenticated)
}
