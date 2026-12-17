package security

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"metagraph-db/lib/config"
)

func fixture(t *testing.T) (config.SecurityConfig, func(string, string)) {
	t.Helper()
	dir := t.TempDir()
	set := func(file, body string) {
		t.Helper()
		p := filepath.Join(dir, file)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TOKEN_HASH", strings.Repeat("a", 64))
	set("a/users.yaml", "users: [{name: ivan, kind: service, token_hash_env: TOKEN_HASH, enabled: true}]")
	set("a/roles.yaml", "roles: [{name: base},{name: manager, inherits: [base]}]")
	set("z/users.yaml", "users: [{name: ivan, roles: [manager]}]")
	set("z/roles.yaml", "roles: [{name: reader},{name: manager, inherits: [reader, base]}]")
	set("z/bindings.yaml", "bindings: [{role: manager, users: [ivan]}]")
	set("a/rules.json", `{"version":1,"rules":[{"id":"allow","role":"base","effect":"allow","resource":"node","actions":["read"],"priority":5}]}`)
	set("z/rules.json", `{"version":1,"rules":[{"id":"deny","user_regex":"iv.*","effect":"deny","resource":"node","actions":["read"],"priority":1}]}`)
	return config.SecurityConfig{ConfigDir: dir, Recursive: true, Identities: config.SecurityMode{Mode: "file"}, AccessControl: config.SecurityMode{Mode: "file"}}, set
}

func TestMergeRules(t *testing.T) {
	cfg, set := fixture(t)
	f, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	u := f.Users["ivan"]
	if !slices.Equal(u.Roles, []string{"manager"}) || len(f.Effective(u)) != 3 || len(f.Sources["binding:ivan:manager"]) != 2 {
		t.Fatal("incorrect merge")
	}
	s := Session{Catalog: NewCatalog(), Mode: "file", User: "ivan", Roles: f.Effective(u), Files: f}
	if s.Can("node", "", "read") || f.Rules[0].ID != "deny" {
		t.Fatal("priority")
	}
	set("b/users.yaml", "users: [{name: ivan, enabled: false}]")
	set("z/rules.json", `{"version":1,"rules":[]}`)
	next, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if next.Revision == f.Revision || *next.Users["ivan"].Enabled || !*u.Enabled {
		t.Fatal("revision isolation")
	}
	s.Files = next
	if !s.Can("node", "", "read") || s.Can("edge", "", "read") {
		t.Fatal("rule matching")
	}
	s.Mode = "combined"
	if s.Can("node", "", "read") {
		t.Fatal("missing grant")
	}
	s.Catalog.Grants = next.Rules
	if !s.Can("node", "", "read") {
		t.Fatal("combined")
	}
	cfg.Recursive = false
	if _, err := Load(cfg); err == nil {
		t.Fatal("missing rules")
	}
}

func TestRejectInvalidFiles(t *testing.T) {
	for _, tc := range []struct{ file, data string }{
		{"roles.yaml", "roles: [{name: base, inherits: [manager]}]"},
		{"users.yaml", "users: [{name: ivan, token_hash_env: TOKEN_HASH}]"},
		{"users.yaml", "users: [{name: other}]"},
		{"bindings.yaml", "bindings: [{role: missing, users: [ivan]}]"},
		{"bindings.yaml", "bindings: [{role: base, users: [missing]}]"},
		{"roles.yaml", "roles: [{name: other, extra: true}]"},
		{"rules.json", `{"version":1,"rules":[],"rules":[]}`},
		{"rules.json", `{"version":1,"rules":[{"id":"allow","effect":"allow","actions":["read"],"resource":"node"}]}`},
		{"rules.json", `{"version":1,"rules":[{"id":"x","effect":"allow","actions":["read_field"],"resource":"node"}]}`},
		{"rules.json", `{"version":1,"rules":[{"id":"x","effect":"allow","actions":["read"],"resource":"node","user_regex":"["}]}`},
		{"rules.json", `{"version":1,"rules":[],"invalid":1}`},
		{"rules.json", `{"version":1,"rules":[{"id":"x","effect":"allow","actions":["nonexistent"],"resource":"node"}]}`},
	} {
		cfg, set := fixture(t)
		set("bad/"+tc.file, tc.data)
		if _, err := Load(cfg); err == nil {
			t.Errorf("accepted %s", tc.data)
		}
	}
}

func TestDocumentedCRMPolicy(t *testing.T) {
	cfg, set := fixture(t)
	example, err := os.ReadFile("../../docs/domain-rules.example.json")
	if err != nil {
		t.Fatal(err)
	}
	set("crm/rules.json", string(example))
	set("a/rules.json", `{"version":1,"rules":[]}`)
	set("z/rules.json", `{"version":1,"rules":[]}`)
	set("crm/users.yaml", "users: [{name: ext_olga, kind: service, token_hash_env: TOKEN_HASH}]")
	set("crm/roles.yaml", "roles: [{name: crm_reader}]")
	set("crm/bindings.yaml", "bindings: [{role: crm_reader, users: [ivan, ext_olga]}]")
	f, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ivan", "ext_olga"} {
		s := Session{User: name, Domain: "crm", Mode: "file", Files: f, Catalog: NewCatalog(), Roles: f.Effective(f.Users[name])}
		card := Target{Resource: Resource{Resource: "node", Scope: "exposed", Owner: "mdm"}, Types: []string{"mdm.person"}}
		if !s.Can("domain", "crm", "usage") || !s.Can("type", "mdm.person", "usage") || !s.Check(card, "read", "") || !s.Check(card, "read_field", "name") || s.Check(card, "read_field", "phone") != (name == "ivan") || s.Check(card, "read_field", "salary") {
			t.Fatal(name)
		}
		if s.Allows(card, "read", "") {
			t.Fatal("file rule bypassed owner publication")
		}
	}
}
