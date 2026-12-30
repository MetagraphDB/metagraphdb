// Package security evaluates one immutable catalog and file revision per request.
package security

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"metagraph-db/lib/db/graphid"
)

var Denied = errors.New("access denied")
var Identifier = regexp.MustCompile("^[a-zA-Z_][a-zA-Z0-9_]{0,127}$")

type User struct {
	Name            string
	Kind            string
	PasswordHashEnv string `yaml:"password_hash_env"`
	TokenHashEnv    string `yaml:"token_hash_env"`
	DefaultDomain   string `yaml:"default_domain"`
	Enabled         *bool
	Roles           []string
	Hash            string `yaml:"-"`
}

type Role struct {
	Name, Description string
	Inherits          []string
}

type Binding struct {
	Role  string
	Users []string
}

type Identities struct {
	Users map[string]*User
	Roles map[string]*Role
}

type Resource struct {
	Domain   string `json:"domain,omitempty"`
	Resource string `json:"resource"`
	Scope    string `json:"scope,omitempty"`
	Owner    string `json:"owner,omitempty"`
	Type     string `json:"type,omitempty"`
	Name     string `json:"name,omitempty"`
}

type Rule struct {
	Resource
	ID        string   `json:"id,omitempty"`
	Priority  int      `json:"priority,omitempty"`
	Effect    string   `json:"effect,omitempty"`
	User      string   `json:"user,omitempty"`
	UserRegex string   `json:"user_regex,omitempty"`
	Role      string   `json:"role,omitempty"`
	Actions   []string `json:"actions"`
	Fields    []string `json:"fields,omitempty"`
	Source    string   `json:"-"`
	rx        *regexp.Regexp
}

type Target struct {
	Resource
	Types []string
	ID    graphid.GraphID
}

type Policy struct {
	Domain string
	Rules  []Rule
}

type Catalog struct {
	Identities
	Admin     string
	Domains   map[string]bool
	Grants    []Rule
	Policies  map[string]Policy
	Owners    map[uint64]string
	Exposures map[uint64]map[string]string
}

type Files struct {
	Identities
	Rules    []Rule
	Revision string
	Sources  map[string][]string
}

type Session struct {
	FileAdmin *string
	User      string
	Domain    string
	Roles     map[string]bool
	Mode      string
	Files     *Files
	Catalog   *Catalog
}

func NewIdentities() Identities { return Identities{map[string]*User{}, map[string]*Role{}} }
func NewCatalog() *Catalog {
	return &Catalog{Identities: NewIdentities(), Domains: map[string]bool{"public": true}, Owners: map[uint64]string{}, Exposures: map[uint64]map[string]string{}, Policies: map[string]Policy{}}
}

func (i Identities) Validate() error {
	state := map[string]int{}
	var visit func(string) error
	visit = func(name string) error {
		r := i.Roles[name]
		if !Identifier.MatchString(name) || r == nil {
			return fmt.Errorf("unknown or invalid role %q", name)
		}
		if state[name] == 1 {
			return fmt.Errorf("role cycle at %s", name)
		}
		if state[name] == 2 {
			return nil
		}
		state[name] = 1
		for _, n := range r.Inherits {
			if err := visit(n); err != nil {
				return err
			}
		}
		state[name] = 2
		return nil
	}
	for name := range i.Roles {
		if err := visit(name); err != nil {
			return err
		}
	}
	for n, u := range i.Users {
		if !Identifier.MatchString(n) || u.Hash == "" {
			return fmt.Errorf("invalid user or missing credentials for %q", n)
		}
		for _, name := range u.Roles {
			if err := visit(name); err != nil {
				return err
			}
		}
	}
	return nil
}

func (i Identities) Effective(u *User) map[string]bool {
	seen := map[string]bool{}
	var add func(string)
	add = func(n string) {
		if seen[n] {
			return
		}
		seen[n] = true
		for _, p := range i.Roles[n].Inherits {
			add(p)
		}
	}
	for _, n := range u.Roles {
		add(n)
	}
	return seen
}

func (r Rule) Matches(s *Session, t Target, action, field string) bool {
	if r.Resource.Resource != t.Resource.Resource || !slices.Contains(r.Actions, action) || r.Role != "" && !s.Roles[r.Role] || r.User != "" && r.User != s.User || r.rx != nil && !r.rx.MatchString(s.User) {
		return false
	}
	if r.Domain != "" && r.Domain != t.Domain || r.Owner != "" && r.Owner != t.Owner || r.Scope != "" && r.Scope != t.Scope || r.Name != "" && !strings.EqualFold(r.Name, t.Name) {
		return false
	}
	if (r.Resource.Resource == "user" || r.Resource.Resource == "role") && r.Name != "" && r.Name != t.Name {
		return false
	}
	if r.Type != "" && !slices.ContainsFunc(t.Types, func(n string) bool { return strings.EqualFold(n, r.Type) }) {
		return false
	}
	return len(r.Fields) == 0 || slices.Contains(r.Fields, field)
}

func (s *Session) AdminName() string {
	if s.FileAdmin != nil {
		return *s.FileAdmin
	}
	return s.Catalog.Admin
}

func (s *Session) Admin() bool {
	return s.AdminName() != "" && s.User == s.AdminName() && s.Mode == "catalog"
}

func (s *Session) Check(t Target, action, field string) bool {
	if t.Domain == "" {
		t.Domain = s.Domain
	}
	if s.Mode != "file" && s.User != s.AdminName() && !slices.ContainsFunc(s.Catalog.Grants, func(r Rule) bool { return r.Matches(s, t, action, field) }) {
		return false
	}
	if s.Mode == "catalog" {
		return true
	}
	for _, r := range s.Files.Rules {
		if r.Matches(s, t, action, field) {
			return r.Effect == "allow"
		}
	}
	return false
}

func (s *Session) Object(id graphid.GraphID, types []string) Target {
	owner := s.Catalog.Owners[id.Marshall()]
	if owner == "" {
		owner = "public"
	}
	scope := "owned"
	if owner != s.Domain {
		scope = "exposed"
	}
	return Target{Resource: Resource{Domain: s.Domain, Resource: graphid.EntityTypeToString[id.EntityType], Scope: scope, Owner: owner}, ID: id, Types: types}
}

func (s *Session) Allows(t Target, action, field string) bool {
	if t.Scope == "exposed" {
		switch action {
		case "read", "read_field", "expand", "traverse", "references":
		default:
			return false
		}
		key := s.Catalog.Exposures[t.ID.Marshall()][s.Domain]
		p, ok := s.Catalog.Policies[key]
		if !ok || p.Domain != t.Owner || !slices.ContainsFunc(p.Rules, func(r Rule) bool { return r.Matches(s, t, action, field) }) {
			return false
		}
	}
	return s.Check(t, action, field)
}

// CanUpdateField covers modifications on existing entities. Creation
// authorizes initial values separately, after type assignment.
func (s *Session) CanUpdateField(t Target, field string) bool {
	return s.Allows(t, "read", "") && s.Allows(t, "read_field", field) && s.Allows(t, "update_field", field)
}

func (s *Session) Can(resource, name, action string) bool {
	return s.Check(Target{Resource: Resource{Resource: resource, Name: name}}, action, "")
}
