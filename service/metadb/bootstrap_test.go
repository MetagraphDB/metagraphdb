package metadb

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"metagraph-db/lib/config"
	"metagraph-db/lib/security"
	"metagraph-db/service/metadb/pb"
)

func adminContext(name, password string) context.Context {
	return metadata.NewOutgoingContext(context.Background(), metadata.Pairs("authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(name+":"+password))))
}

func TestBootstrapAdminModes(t *testing.T) {
	for _, identities := range []string{"catalog", "file"} {
		for _, access := range []string{"catalog", "file", "combined"} {
			t.Run(identities+"/"+access, func(t *testing.T) {
				m := openQueryTestDatabase(t)
				defer m.Close()
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				cfg := &config.SecurityConfig{BootstrapUser: "ops", Identities: config.SecurityMode{Mode: identities}, AccessControl: config.SecurityMode{Mode: access}, RefreshPeriod: time.Hour}
				if cfg.Files() {
					cfg.ConfigDir = t.TempDir()
				}
				write := func(name, body string) {
					t.Helper()
					if err := os.WriteFile(filepath.Join(cfg.ConfigDir, name), []byte(body), 0600); err != nil {
						t.Fatal(err)
					}
				}
				if access != "catalog" {
					write("rules.json", `{"version":1,"rules":[{"id":"enter","user":"ops","resource":"domain","domain":"public","actions":["usage"],"effect":"allow"},{"id":"inspect","user":"ops","resource":"system","actions":["audit"],"effect":"allow"}]}`)
				}
				const pass = "тест $with spaces:ok"
				t.Setenv("MDB_ADMIN_PASSWORD", pass)
				m.Config.Security = cfg
				svc, err := NewService(ctx, m)
				if err != nil {
					t.Fatal(err)
				}
				client := newQueryTestClient(t, svc)
				query := func(ctx context.Context, q string, want codes.Code) *pb.QueryRows {
					t.Helper()
					res, err := client.Query(ctx, &pb.QueryRequest{Text: q})
					if status.Code(err) != want {
						t.Fatalf("%s: got %v want %v", q, err, want)
					}
					return res.GetRows()
				}
				auth := adminContext("ops", pass)
				query(adminContext("ops", "wrong"), "SHOW CURRENT USER", codes.Unauthenticated)
				query(context.Background(), "SHOW CURRENT USER", codes.Unauthenticated)
				if rows := query(auth, "SHOW USERS", codes.OK); len(rows.Rows) != 1 || rows.Rows[0].Values[0].GetStringValue() != "ops" {
					t.Fatal(rows)
				}
				session := query(auth, "LOGIN", codes.OK).Rows[0].Values[0].GetStringValue()
				bearer := metadata.NewOutgoingContext(ctx, metadata.Pairs("authorization", "Bearer "+session))
				if access == "catalog" {
					query(bearer, "CREATE DOMAIN extra", codes.OK)
				} else {
					query(bearer, "CREATE DOMAIN extra", codes.PermissionDenied)
				}
				if identities == "file" {
					query(bearer, "CREATE ROLE forbidden", codes.PermissionDenied)
					write("roles.yaml", "roles: [{name: reader}]")
					write("bindings.yaml", "bindings: [{role: reader, users: [ops]}]")
					if err := svc.access.reload(*cfg); err != nil {
						t.Fatal(err)
					}
					if got := query(bearer, "SHOW CURRENT ROLES", codes.OK); len(got.Rows) != 1 || got.Rows[0].Values[0].GetStringValue() != "reader" {
						t.Fatal(got)
					}
					write("users.yaml", "users: [{name: ops, enabled: false}]")
					if err := svc.access.reload(*cfg); err != nil {
						t.Fatal(err)
					}
					query(bearer, "SHOW CURRENT USER", codes.Unauthenticated)
					query(auth, "SHOW CURRENT USER", codes.Unauthenticated)
					write("users.yaml", "users: [{name: ops, password_hash_env: SECRET}]")
					if err := svc.access.reload(*cfg); err == nil {
						t.Fatal("duplicate credential accepted")
					}
					query(auth, "SHOW CURRENT USER", codes.Unavailable)
				}
				c, err := security.Read(m.Metastore)
				if err != nil {
					t.Fatal(err)
				}
				if identities == "file" {
					if len(c.Users) != 0 || c.Admin != "" {
						t.Fatal("file admin persisted in catalog")
					}
				} else {
					u := c.Users["ops"]
					if u == nil || !strings.HasPrefix(u.Hash, "$argon2id$") || strings.Contains(u.Hash, pass) {
						t.Fatal("expected only a password hash")
					}
					t.Setenv("MDB_ADMIN_PASSWORD", "replacement")
					cfg.BootstrapUser = "other"
					cancel()
					restarted, err := NewService(ctxForTest(t), m)
					if err != nil {
						t.Fatal(err)
					}
					client = newQueryTestClient(t, restarted)
					query(auth, "SHOW CURRENT USER", codes.OK)
					query(adminContext("other", "replacement"), "SHOW CURRENT USER", codes.Unauthenticated)
				}
			})
		}
	}
}

func ctxForTest(t *testing.T) context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return ctx
}

func TestBootstrapRejectsAmbiguousSecrets(t *testing.T) {
	for _, mode := range []string{"catalog", "file"} {
		t.Run(mode, func(t *testing.T) {
			m := openQueryTestDatabase(t)
			defer m.Close()
			m.Config.Security = &config.SecurityConfig{Identities: config.SecurityMode{Mode: mode}, AccessControl: config.SecurityMode{Mode: "catalog"}, BootstrapUser: "root", RefreshPeriod: time.Hour, ConfigDir: t.TempDir()}
			t.Setenv("MDB_ADMIN_PASSWORD", "")
			if _, err := NewService(ctxForTest(t), m); err == nil {
				t.Fatal("empty password accepted")
			}
			t.Setenv("MDB_ADMIN_PASSWORD", "sensitive")
			m.Config.Security.BootstrapHashEnv = "MDB_ADMIN_HASH"
			t.Setenv("MDB_ADMIN_HASH", "unusable")
			if _, err := NewService(ctxForTest(t), m); err == nil || strings.Contains(err.Error(), "sensitive") || strings.Contains(err.Error(), "unusable") {
				t.Fatal("expected sanitized conflict error")
			}
			if c, err := security.Read(m.Metastore); err != nil || c != nil {
				t.Fatal("unexpected catalog after failed startup")
			}
		})
	}
}

func TestBootstrapFileCredentials(t *testing.T) {
	dir := t.TempDir()
	cfg := config.SecurityConfig{ConfigDir: dir, BootstrapUser: "ops", Identities: config.SecurityMode{Mode: "file"}, AccessControl: config.SecurityMode{Mode: "catalog"}}
	legacy, err := security.Hash("user", "old")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MDB_ADMIN_HASH", legacy)
	if err := os.WriteFile(filepath.Join(dir, "users.yaml"), []byte("users: [{name: ops, password_hash_env: MDB_ADMIN_HASH}]"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := security.Load(cfg)
	if err != nil || f.Users["ops"].Hash != legacy || len(f.Users) != 1 {
		t.Fatalf("legacy file login: %v", err)
	}
	cfg.BootstrapUser = ""
	cfg.BootstrapPasswordEnv = "MY_LOCAL_PASSWORD"
	t.Setenv("MY_LOCAL_PASSWORD", "test1")
	f, err = security.Load(cfg)
	if err != nil || f.Users["admin"] == nil || f.Users["ops"].Hash != legacy {
		t.Fatalf("bootstrap with custom env: %v", err)
	}
	cfg.BootstrapPasswordEnv = ""
	cfg.BootstrapHashEnv = "STATIC_HASH"
	t.Setenv("STATIC_HASH", legacy)
	f, err = security.Load(cfg)
	if err != nil || f.Users["admin"].Hash != legacy {
		t.Fatalf("bootstrap hash: %v", err)
	}
}
