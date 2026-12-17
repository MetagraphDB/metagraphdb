package queryexec

import (
	"context"
	"encoding/binary"
	"strings"

	db "metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/db/metastore"
	"metagraph-db/lib/query"
	sec "metagraph-db/lib/security"
)

func fullName(name string) string {
	if !strings.Contains(name, ".") {
		name = "public." + name
	}
	return strings.ToLower(name)
}

func HasDefinitions(tx *db.MetagraphDb, domain string) bool {
	c, err := loadCatalog(tx)
	if err != nil {
		return true
	}
	for _, entry := range c.Entries {
		if strings.HasPrefix(fullName(entry.Name), domain+".") {
			return true
		}
	}
	return false
}

func ExplicitKind(tx *db.MetagraphDb, name string) (string, bool) {
	c, err := loadCatalog(tx)
	if err != nil {
		return "", false
	}
	for _, entry := range c.Entries {
		if entry.TypeID != 0 && fullName(entry.Name) == name {
			rules, err := catalogRules(entry, tx.Config.Query.Effective())
			if err != nil {
				return "", false
			}
			return graphid.EntityTypeToString[rules[0].Kind], true
		}
	}
	return "", false
}

func (c catalog) typeNames() map[uint64]string {
	names := map[uint64]string{}
	for _, entry := range c.Entries {
		if entry.TypeID != 0 {
			names[entry.TypeID] = fullName(entry.Name)
		}
	}
	return names
}

func target(tx *db.MetagraphDb, s *sec.Session, id graphid.GraphID, names map[uint64]string) (sec.Target, error) {
	if len(names) == 0 {
		return s.Object(id, nil), nil
	}
	raw, err := tx.Metastore.Retrieve(metastore.EntityTypesKey(id))
	if err != nil {
		return sec.Target{}, err
	}
	var types []string
	if raw != nil {
		b, ok := raw.([]byte)
		if !ok || len(b)%8 != 0 {
			return sec.Target{}, ErrData
		}
		for len(b) > 0 {
			if name := names[binary.BigEndian.Uint64(b)]; name != "" {
				types = append(types, name)
			}
			b = b[8:]
		}
	}
	return s.Object(id, types), nil
}

func AccessTarget(tx *db.MetagraphDb, s *sec.Session, id graphid.GraphID) (sec.Target, error) {
	if id.EntityType == graphid.ENTITY_TYPE_NODE {
		if _, err := tx.NodeRepo.GetByID(id); err != nil {
			return sec.Target{}, err
		}
	} else if _, err := tx.EdgeRepo.GetByID(id); err != nil {
		return sec.Target{}, err
	}
	c, err := loadCatalog(tx)
	if err != nil {
		return sec.Target{}, err
	}
	return target(tx, s, id, c.typeNames())
}

func visibleDefinition(s *sec.Session, cmd query.CatalogCommand) bool {
	if s == nil {
		return true
	}
	kind := strings.ToLower(cmd.Object)
	a := map[string]string{"type": "usage", "view": "read", "function": "execute"}[kind]
	if a == "" {
		return s.Can("system", "", "manage_catalog")
	}
	return s.Can(kind, fullName(cmd.Name), a)
}

// Preserve legacy unqualified definitions as public. Add short aliases only
// while compiling the corresponding domain. Stored references resolve in
// their definition's domain, never in the caller's domain.
func namesIn[T any](source map[string]T, d string) map[string]T {
	out := make(map[string]T, len(source))
	for key, v := range source {
		full := strings.ToUpper(fullName(key))
		out[full] = v
		domain, name, _ := strings.Cut(full, ".")
		if strings.EqualFold(domain, d) {
			out[name] = v
		}
	}
	return out
}

func local(in query.Inputs, d string) query.Inputs {
	in.Functions = namesIn(in.Functions, d)
	in.EntityTypes = namesIn(in.EntityTypes, d)
	in.Views = namesIn(in.Views, d)
	return in
}

func authorizeCatalog(ctx context.Context, cmd *query.CatalogCommand) error {
	s := sec.Current(ctx)
	if s == nil || !cmd.Writes() {
		return nil
	}
	if !strings.Contains(cmd.Name, ".") {
		cmd.Name = strings.ToUpper(s.Domain) + "." + cmd.Name
	}
	domain, _, _ := strings.Cut(fullName(cmd.Name), ".")
	if !s.Catalog.Domains[domain] || !s.Can(strings.ToLower(cmd.Object), fullName(cmd.Name), strings.ToLower(cmd.Action)) {
		return sec.Denied
	}
	if domain != s.Domain && !s.Can("system", "", "manage_catalog") {
		return sec.Denied
	}
	if cmd.Action == "DROP" {
		for _, r := range s.Catalog.Grants {
			if r.Resource.Resource == strings.ToLower(cmd.Object) && r.Name == fullName(cmd.Name) {
				return ErrPrecondition
			}
		}
	}
	if cmd.Object == "TYPE" || cmd.Object == "CONSTRAINT" {
		if !s.Can("system", "", "manage_catalog") {
			return sec.Denied
		}
		if cmd.Action == "DROP" {
			for _, p := range s.Catalog.Policies {
				for _, r := range p.Rules {
					if r.Type == fullName(cmd.Name) {
						return ErrPrecondition
					}
				}
			}
			for _, r := range s.Catalog.Grants {
				if r.Type == fullName(cmd.Name) {
					return ErrPrecondition
				}
			}
		}
	}
	return nil
}
