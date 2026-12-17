package security

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"metagraph-db/lib/config"
)

func Load(c config.SecurityConfig) (*Files, error) {
	var admin *User
	if c.Identities.Mode == "file" {
		var err error
		admin, err = BootstrapIdentity(c)
		if err != nil {
			return nil, err
		}
	}
	return LoadWithAdmin(c, admin)
}

// LoadWithAdmin merges a process-local account into a fresh snapshot.
// YAML can assign roles, a default domain or disabled status to that user.
func LoadWithAdmin(c config.SecurityConfig, admin *User) (*Files, error) {
	f := &Files{Identities: NewIdentities(), Sources: map[string][]string{}}
	if admin != nil {
		if c.Identities.Mode != "file" {
			return nil, errors.New("unexpected file administrator")
		}
		u := *admin
		c.BootstrapUser = u.Name
		f.Users[u.Name] = &u
		f.origin("user:"+u.Name, "ENV")
	}
	var paths []string
	err := filepath.WalkDir(c.ConfigDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if !c.Recursive && path != c.ConfigDir {
				return filepath.SkipDir
			}
			return nil
		}
		switch d.Name() {
		case "users.yaml", "bindings.yaml", "roles.yaml":
			if c.Identities.Mode != "file" {
				return fmt.Errorf("identity file in catalog mode: %s", path)
			}
		case "rules.json":
			if c.AccessControl.Mode == "catalog" {
				return errors.New("rules file in catalog mode")
			}
		default:
			return nil
		}
		paths = append(paths, path)
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(paths)
	hash := sha256.New()
	var bindings []Binding
	hasRules := false
	ids := map[string]bool{}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		src, _ := filepath.Rel(c.ConfigDir, path)
		fmt.Fprintf(hash, "%d:%s:%d:", len(src), src, len(data))
		hash.Write(data)
		err = func() error {
			switch filepath.Base(path) {
			case "rules.json":
				hasRules = true
				var doc struct {
					Version int    `json:"version"`
					Rules   []Rule `json:"rules"`
				}
				if err := strictJSON(data, &doc); err != nil {
					return err
				}
				if doc.Version != 1 || doc.Rules == nil {
					return errors.New("expected version 1 and rules array")
				}
				for j := range doc.Rules {
					r := &doc.Rules[j]
					r.Source = src
					if ids[r.ID] {
						return fmt.Errorf("duplicate rule %s", r.ID)
					}
					ids[r.ID] = true
					if err := r.compile(); err != nil {
						return fmt.Errorf("rule %q: %w", r.ID, err)
					}
					f.Rules = append(f.Rules, *r)
				}
			case "users.yaml":
				var doc struct{ Users []User }
				if err := decodeYAML(data, &doc); err != nil || doc.Users == nil {
					return errors.New("invalid users.yaml")
				}
				for _, u := range doc.Users {
					dst := f.Users[u.Name]
					if dst == nil {
						dst = &User{Name: u.Name}
						f.Users[u.Name] = dst
					}
					if u.PasswordHashEnv != "" || u.TokenHashEnv != "" {
						if dst.Hash != "" || dst.TokenHashEnv != "" || dst.PasswordHashEnv != "" || u.TokenHashEnv != "" && u.PasswordHashEnv != "" {
							return fmt.Errorf("multiple credentials for %s", u.Name)
						}
						dst.PasswordHashEnv = u.PasswordHashEnv
						dst.TokenHashEnv = u.TokenHashEnv
					}
					if !merge(&dst.Kind, u.Kind) || !merge(&dst.DefaultDomain, u.DefaultDomain) {
						return fmt.Errorf("conflicting user %s", u.Name)
					}
					if u.Enabled != nil && (dst.Enabled == nil || !*u.Enabled) {
						dst.Enabled = u.Enabled
					}
					dst.Roles = append(dst.Roles, u.Roles...)
					f.origin("user:"+u.Name, src)
					for _, role := range u.Roles {
						f.origin("binding:"+u.Name+":"+role, src)
					}
				}
			case "roles.yaml":
				var doc struct{ Roles []Role }
				if err := decodeYAML(data, &doc); err != nil || doc.Roles == nil {
					return errors.New("invalid roles.yaml")
				}
				for _, r := range doc.Roles {
					dst := f.Roles[r.Name]
					if dst == nil {
						dst = &Role{Name: r.Name}
						f.Roles[r.Name] = dst
					}
					if !merge(&dst.Description, r.Description) {
						return fmt.Errorf("conflicting role %s", r.Name)
					}
					dst.Inherits = append(dst.Inherits, r.Inherits...)
					f.origin("role:"+r.Name, src)
				}
			case "bindings.yaml":
				var doc struct{ Bindings []Binding }
				if err := decodeYAML(data, &doc); err != nil || doc.Bindings == nil {
					return errors.New("invalid bindings.yaml")
				}
				for _, b := range doc.Bindings {
					for _, u := range b.Users {
						f.origin("binding:"+u+":"+b.Role, src)
					}
				}
				bindings = append(bindings, doc.Bindings...)
			}
			return nil
		}()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", src, err)
		}
	}
	if !hasRules && c.AccessControl.Mode != "catalog" {
		return nil, errors.New("missing rules.json")
	}
	for _, b := range bindings {
		if f.Roles[b.Role] == nil || len(b.Users) == 0 {
			return nil, fmt.Errorf("invalid binding to %s", b.Role)
		}
		for _, n := range b.Users {
			u := f.Users[n]
			if u == nil {
				return nil, fmt.Errorf("unresolved user %s", n)
			}
			u.Roles = append(u.Roles, b.Role)
		}
	}
	for _, r := range f.Roles {
		slices.Sort(r.Inherits)
		r.Inherits = slices.Compact(r.Inherits)
	}
	for _, u := range f.Users {
		slices.Sort(u.Roles)
		u.Roles = slices.Compact(u.Roles)
		if u.Kind == "" {
			u.Kind = "user"
		}
		if u.DefaultDomain != "" && !Identifier.MatchString(u.DefaultDomain) {
			return nil, errors.New("invalid default domain")
		}
		u.DefaultDomain = strings.ToLower(u.DefaultDomain)
		key := u.PasswordHashEnv
		if u.Kind == "service" {
			key = u.TokenHashEnv
		} else if u.Kind != "user" {
			return nil, errors.New("unknown user kind")
		}
		if u.Hash == "" {
			u.Hash = os.Getenv(key)
		}
		if !validHash(u.Kind, u.Hash) {
			return nil, fmt.Errorf("missing or invalid hash for %s", u.Name)
		}
	}
	if err := f.Validate(); err != nil {
		return nil, err
	}
	if c.Identities.Mode == "file" {
		if c.AccessControl.Mode != "file" && (c.BootstrapUser == "" || f.Users[c.BootstrapUser] == nil) {
			return nil, errors.New("file identities with catalog grants require an existing bootstrap_user")
		}
		for _, r := range f.Rules {
			if r.Role != "" && f.Roles[r.Role] == nil || r.User != "" && f.Users[r.User] == nil {
				return nil, fmt.Errorf("unknown principal in %s", r.ID)
			}
		}
	}
	sort.SliceStable(f.Rules, func(i, j int) bool { return f.Rules[i].Priority < f.Rules[j].Priority })
	f.Revision = fmt.Sprintf("%x", hash.Sum(nil))
	return f, nil
}

func (f *Files) origin(key, src string) { f.Sources[key] = append(f.Sources[key], src) }
func merge(dst *string, s string) bool {
	if s == "" {
		return true
	}
	if *dst != "" && *dst != s {
		return false
	}
	*dst = s
	return true
}

func decodeYAML(data []byte, out any) error {
	d := yaml.NewDecoder(bytes.NewReader(data))
	d.KnownFields(true)
	if err := d.Decode(out); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("extra YAML document")
	}
	return nil
}

func strictJSON(data []byte, out any) error {
	d := json.NewDecoder(bytes.NewReader(data))
	var visit func(int) error
	visit = func(depth int) error {
		if depth > 8 {
			return errors.New("nested rules")
		}
		t, err := d.Token()
		if err != nil {
			return err
		}
		if t == nil || t == "" {
			return errors.New("empty rule value")
		}
		if t != json.Delim('{') && t != json.Delim('[') {
			return nil
		}
		seen := map[string]bool{}
		for d.More() {
			if t == json.Delim('{') {
				key, err := d.Token()
				if err != nil {
					return err
				}
				k, ok := key.(string)
				if !ok || seen[k] || k != strings.ToLower(k) {
					return errors.New("invalid or duplicate JSON key")
				}
				seen[k] = true
			}
			if err := visit(depth + 1); err != nil {
				return err
			}
		}
		_, err = d.Token()
		return err
	}
	if err := visit(0); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return errors.New("trailing JSON")
	}
	d = json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	return d.Decode(out)
}

func ValidAction(resource, action string) bool {
	var actions string
	switch resource {
	case "node", "edge":
		actions = "read read_field update_field create delete expand references include exclude alter_structure assign_type expose unexpose grant revoke"
		if resource == "edge" {
			actions += " traverse"
		}
	case "system":
		actions = "monitor audit manage_catalog"
	case "user", "role":
		actions = "create alter drop"
		if resource == "role" {
			actions += " grant_role revoke_role"
		}
	case "domain", "type", "view", "function", "constraint", "policy":
		actions = "create alter drop grant revoke"
		switch resource {
		case "type", "domain":
			actions += " usage"
		case "view":
			actions += " read"
		case "function":
			actions += " execute"
		}
	}
	return slices.Contains(strings.Fields(actions), action)
}

func (r *Rule) compile() error {
	bad := errors.New("invalid action or selector")
	if strings.TrimSpace(r.ID) == "" || len(r.Actions) == 0 || r.Effect != "allow" && r.Effect != "deny" || r.User != "" && r.UserRegex != "" {
		return bad
	}
	if r.Scope != "" && r.Scope != "owned" && r.Scope != "exposed" {
		return bad
	}
	if r.Domain != "" && !Identifier.MatchString(r.Domain) || r.Owner != "" && !Identifier.MatchString(r.Owner) || r.User != "" && !Identifier.MatchString(r.User) || r.Role != "" && !Identifier.MatchString(r.Role) {
		return bad
	}
	r.Domain = strings.ToLower(r.Domain)
	r.Owner = strings.ToLower(r.Owner)
	if r.Type != "" {
		d, n, ok := strings.Cut(r.Type, ".")
		if !ok || !Identifier.MatchString(d) || !Identifier.MatchString(n) {
			return bad
		}
	}
	entity := r.Resource.Resource == "node" || r.Resource.Resource == "edge"
	if !entity && (r.Type != "" || r.Scope != "" || r.Owner != "") || entity && r.Name != "" || r.Resource.Resource == "system" && r.Name != "" {
		return bad
	}
	if r.Fields != nil && len(r.Fields) == 0 {
		return bad
	}
	for _, a := range r.Actions {
		field := a == "read_field" || a == "update_field"
		if !ValidAction(r.Resource.Resource, a) || field && r.Effect == "allow" && len(r.Fields) == 0 || !field && len(r.Fields) != 0 {
			return bad
		}
	}
	if r.UserRegex != "" {
		rx, err := regexp.Compile("\\A(?:" + r.UserRegex + ")\\z")
		if err != nil {
			return err
		}
		r.rx = rx
	}
	return nil
}
