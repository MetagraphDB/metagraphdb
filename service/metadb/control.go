package metadb

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	log "github.com/sirupsen/logrus"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	db "metagraph-db/lib/db/dataaccess/database"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/db/queryexec"
	"metagraph-db/lib/query"
	sec "metagraph-db/lib/security"
	"metagraph-db/service/metadb/pb"
)

var badControl = status.Error(codes.InvalidArgument, "invalid security statement or dependency")

type control struct {
	tokens []string
	err    error
	s      *sec.Session
	i      sec.Identities
	file   bool
	output []string
}

func (p *control) peek() string {
	if len(p.tokens) == 0 {
		return ""
	}
	return p.tokens[0]
}

func (p *control) take() string {
	v := p.peek()
	if v == "" {
		p.err = badControl
	} else {
		p.tokens = p.tokens[1:]
	}
	return v
}

func (p *control) eat(w string) bool {
	if strings.EqualFold(p.peek(), w) {
		p.take()
		return true
	}
	return false
}

func (p *control) need(w string) {
	if !p.eat(w) {
		p.err = badControl
	}
}

func (p *control) id() string {
	v := p.take()
	if !sec.Identifier.MatchString(v) {
		p.err = badControl
	}
	return v
}

func (p *control) name() string {
	n := strings.ToLower(p.id())
	if p.eat(".") {
		return n + "." + strings.ToLower(p.id())
	}
	return p.s.Domain + "." + n
}

func (p *control) rights() []sec.Rule {
	var rules []sec.Rule
	for {
		a := strings.ToLower(p.id())
		if a == "alter" && p.eat("structure") {
			a = "alter_structure"
		}
		if a == "assign" && p.eat("type") {
			a = "assign_type"
		}
		r := sec.Rule{Actions: []string{a}}
		if p.eat("(") {
			if a != "read" && a != "update" {
				p.err = badControl
			}
			r.Actions[0] = a + "_field"
			for {
				r.Fields = append(r.Fields, p.id())
				if !p.eat(",") {
					break
				}
			}
			p.need(")")
		}
		if len(r.Fields) == 0 {
			if a == "read_field" || a == "update_field" {
				p.err = badControl
			}
			rules = append(rules, r)
		} else {
			// One grant per field makes revocation independent of grouping.
			for _, field := range r.Fields {
				r.Fields = []string{field}
				rules = append(rules, r)
			}
		}
		if !p.eat(",") {
			return rules
		}
	}
}

func updateList(list []string, v string, add bool) []string {
	list = slices.DeleteFunc(list, func(x string) bool { return x == v })
	if add {
		return append(list, v)
	}
	return list
}

func (p *control) changeRole(add bool, role, target string) error {
	if p.file {
		return sec.Denied
	}
	action := "grant_role"
	if !add {
		action = "revoke_role"
	}
	if !p.s.Can("role", role, action) || role == target || (p.s.User == target && !p.s.Can("system", "", "manage_catalog")) {
		return sec.Denied
	}
	if p.i.Roles[role] == nil {
		return badControl
	}
	if u := p.i.Users[target]; u != nil {
		u.Roles = updateList(u.Roles, role, add)
	} else if r := p.i.Roles[target]; r != nil {
		r.Inherits = updateList(r.Inherits, role, add)
	} else {
		return badControl
	}
	if p.i.Validate() != nil {
		return badControl
	}
	return nil
}

func (p *control) grant(add bool, tx *db.MetagraphDb) error {
	pre := "to"
	if !add {
		pre = "from"
	}
	if len(p.tokens) > 1 && strings.EqualFold(p.tokens[1], pre) {
		role := p.id()
		p.take()
		return p.changeRole(add, role, p.id())
	}
	if p.s.Mode == "file" {
		return sec.Denied
	}
	rules := p.rights()
	p.need("on")
	res := sec.Resource{Domain: p.s.Domain}
	if p.eat("owned") {
		res.Scope = "owned"
	} else if p.eat("exposed") {
		res.Scope = "exposed"
	}
	resource := strings.ToLower(p.id())
	kinds := []string{resource}
	switch resource {
	case "domain":
		res.Domain = strings.ToLower(p.id())
		if len(rules) != 1 || rules[0].Actions[0] != "usage" {
			kinds = []string{"node", "edge"}
		}
	case "system":
		res.Domain = ""
	case "user", "role":
		res.Name = p.id()
	case "node", "edge", "entities":
		if resource == "entities" {
			kinds = []string{"node", "edge"}
		}
		if p.eat("type") {
			res.Type = p.name()
		}
	case "type", "view", "function", "policy", "constraint":
		name := p.name()
		if resource == "type" && (res.Scope != "" || rules[0].Actions[0] != "usage") {
			res.Type = name
			kinds = []string{"node", "edge"}
		} else {
			res.Name = name
			res.Domain = ""
		}
	default:
		return badControl
	}
	if res.Type != "" {
		kind, ok := queryexec.ExplicitKind(tx, res.Type)
		if !ok || !slices.Contains(kinds, kind) {
			return badControl
		}
		kinds = []string{kind}
	}
	if p.eat("in") {
		p.need("domain")
		res.Domain = strings.ToLower(p.id())
	}
	if res.Domain != "" && !p.s.Catalog.Domains[res.Domain] {
		return badControl
	}
	p.need(pre)
	role := p.id()
	if p.i.Roles[role] == nil {
		return badControl
	}
	c := p.s.Catalog
	for _, k := range kinds {
		for _, r := range rules {
			r.Resource = res
			r.Resource.Resource = k
			r.Role = role
			if res.Scope == "exposed" && !slices.Contains([]string{"read", "read_field", "expand", "references", "traverse"}, r.Actions[0]) {
				return badControl
			}
			if !sec.ValidAction(k, r.Actions[0]) {
				if k == "node" && len(kinds) == 2 && r.Actions[0] == "traverse" {
					continue
				}
				return badControl
			}
			action := "grant"
			if !add {
				action = "revoke"
			}
			if !p.s.Admin() {
				t := sec.Target{Resource: r.Resource, Types: []string{r.Type}}
				if !p.s.Check(t, action, "") {
					return sec.Denied
				}
				// Only a trusted security administrator can redistribute rights.
				if !p.s.Can("system", "", "manage_catalog") {
					return sec.Denied
				}
			}
			c.Grants = slices.DeleteFunc(c.Grants, func(old sec.Rule) bool { return reflect.DeepEqual(old, r) })
			if add {
				c.Grants = append(c.Grants, r)
			}
		}
	}
	return nil
}

func (p *control) account(action, kind, name string) error {
	resource := kind
	if kind == "service" {
		resource = "user"
	}
	if p.file || !p.s.Can(resource, name, action) || (action == "alter" && p.s.User != name && !p.s.Can("system", "", "manage_catalog")) || name == p.s.AdminName() && p.s.User != name {
		return sec.Denied
	}
	u, r := p.i.Users[name], p.i.Roles[name]
	switch action {
	case "drop":
		if name == p.s.AdminName() {
			return sec.Denied
		}
		if (kind == "user" || kind == "service") && u != nil {
			delete(p.i.Users, name)
		} else if kind == "role" && r != nil {
			delete(p.i.Roles, name)
			p.s.Catalog.Grants = slices.DeleteFunc(p.s.Catalog.Grants, func(g sec.Rule) bool { return g.Role == name })
		} else {
			return badControl
		}
		if p.i.Validate() != nil {
			return badControl
		}
		// Drop delegated administration of this specific principal too.
		p.s.Catalog.Grants = slices.DeleteFunc(p.s.Catalog.Grants, func(g sec.Rule) bool { return g.Resource.Resource == resource && g.Name == name })
		return nil
	case "create":
		if u != nil || r != nil {
			return badControl
		}
		if kind == "role" {
			p.i.Roles[name] = &sec.Role{Name: name}
			return nil
		}
		u = &sec.User{Name: name, Kind: "user"}
		p.i.Users[name] = u
	case "alter":
		if u == nil || (kind != "user" && kind != "service") {
			return badControl
		}
	}
	if len(p.tokens) == 0 {
		return badControl
	}
	for len(p.tokens) > 0 {
		switch {
		case strings.EqualFold(p.peek(), "password") || strings.EqualFold(p.peek(), "token"):
			isToken := p.eat("token")
			if !isToken {
				p.need("password")
			}
			if isToken != (kind == "service" || u.Kind == "service") {
				return badControl
			}
			secret := p.take()
			if !strings.HasPrefix(secret, "'") {
				return badControl
			}
			if isToken {
				u.Kind = "service"
			}
			h, err := sec.Hash(u.Kind, secret[1:])
			if err != nil {
				return badControl
			}
			u.Hash = h
		case p.eat("default"):
			p.need("domain")
			u.DefaultDomain = strings.ToLower(p.id())
			if !p.s.Catalog.Domains[u.DefaultDomain] {
				return badControl
			}
		case p.eat("enable"):
			b := true
			u.Enabled = &b
		case p.eat("disable"):
			if name == p.s.AdminName() {
				return sec.Denied
			}
			b := false
			u.Enabled = &b
		default:
			return badControl
		}
	}
	if p.i.Validate() != nil {
		return badControl
	}
	return nil
}

func (p *control) ddl(action string, tx *db.MetagraphDb) error {
	kind := strings.ToLower(p.id())
	if kind == "service" {
		p.need("account")
	}
	if kind == "user" || kind == "role" || kind == "service" {
		return p.account(action, kind, p.id())
	}
	c := p.s.Catalog
	if kind == "domain" {
		n := strings.ToLower(p.id())
		if !p.s.Can(kind, n, action) {
			return sec.Denied
		}
		switch action {
		case "create":
			if c.Domains[n] {
				return badControl
			}
			c.Domains[n] = true
		case "drop":
			p.eat("restrict")
			if n == "public" || !c.Domains[n] {
				return badControl
			}
			for _, v := range c.Owners {
				if v == n {
					return badControl
				}
			}
			for _, v := range c.Exposures {
				if v[n] != "" {
					return badControl
				}
			}
			for _, v := range c.Policies {
				if v.Domain == n {
					return badControl
				}
			}
			for _, v := range c.Grants {
				if v.Domain == n {
					return badControl
				}
			}
			for _, u := range p.i.Users {
				if u.DefaultDomain == n {
					return badControl
				}
			}
			if queryexec.HasDefinitions(tx, n) {
				return badControl
			}
			delete(c.Domains, n)
		default:
			return badControl
		}
		return nil
	}
	name := p.name()
	d, _, _ := strings.Cut(name, ".")
	if kind != "policy" || (d != p.s.Domain && !p.s.Can("system", "", "manage_catalog")) || !c.Domains[d] || !p.s.Can("policy", name, action) {
		return sec.Denied
	}
	_, exists := c.Policies[name]
	if action == "drop" {
		for _, ex := range c.Exposures {
			for _, v := range ex {
				if v == name {
					return badControl
				}
			}
		}
		if !exists {
			return badControl
		}
		c.Grants = slices.DeleteFunc(c.Grants, func(g sec.Rule) bool { return g.Resource.Resource == "policy" && g.Name == name })
		delete(c.Policies, name)
		return nil
	}
	if exists != (action == "alter") {
		return badControl
	}
	p.need("on")
	res := sec.Resource{}
	if p.eat("type") {
		res.Type = p.name()
		k, ok := queryexec.ExplicitKind(tx, res.Type)
		if !ok {
			return badControl
		}
		res.Resource = k
	} else {
		res.Resource = strings.ToLower(p.id())
		if res.Resource != "node" && res.Resource != "edge" {
			return badControl
		}
	}
	p.need("allow")
	rules := p.rights()
	for j := range rules {
		rules[j].Resource = res
		switch rules[j].Actions[0] {
		case "read", "read_field", "references", "expand":
		case "traverse":
			if res.Resource != "edge" {
				return badControl
			}
		default:
			return badControl
		}
	}
	c.Policies[name] = sec.Policy{Domain: d, Rules: rules}
	return nil
}

func (p *control) graphID(req *pb.QueryRequest) (graphid.GraphID, error) {
	v := p.take()
	if key, ok := strings.CutPrefix(v, "$"); ok {
		if raw := req.Parameters[key]; raw != nil {
			return graphid.Unmarshall(raw.EntityId)
		}
		return graphid.Parse(req.TypedParameters[key].GetGraphId())
	}
	if id, ok := strings.CutPrefix(v, "'"); ok {
		return graphid.Parse(id)
	}
	return graphid.GraphID{}, badControl
}

func (p *control) expose(add bool, req *pb.QueryRequest, tx *db.MetagraphDb) error {
	kind := strings.ToLower(p.id())
	id, err := p.graphID(req)
	if err != nil || graphid.EntityTypeToString[id.EntityType] != kind || kind != "node" && kind != "edge" {
		return badControl
	}
	action := "expose"
	if add {
		p.need("to")
	} else {
		action = "unexpose"
		p.need("from")
	}
	p.need("domain")
	dest := strings.ToLower(p.id())
	c := p.s.Catalog
	t, err := queryexec.AccessTarget(tx, p.s, id)
	if err != nil || t.Scope != "owned" || !p.s.Check(t, action, "") {
		return sec.Denied
	}
	if dest == t.Owner || !c.Domains[dest] {
		return badControl
	}
	key := id.Marshall()
	if !add {
		if c.Exposures[key][dest] == "" {
			return badControl
		}
		delete(c.Exposures[key], dest)
		return nil
	}
	p.need("using")
	p.need("policy")
	name := p.name()
	pol, ok := c.Policies[name]
	if !ok || pol.Domain != t.Owner || c.Exposures[key][dest] != "" {
		return badControl
	}
	if len(pol.Rules) == 0 || pol.Rules[0].Resource.Resource != kind || pol.Rules[0].Type != "" && !slices.Contains(t.Types, pol.Rules[0].Type) {
		return badControl
	}
	if c.Exposures[key] == nil {
		c.Exposures[key] = map[string]string{}
	}
	c.Exposures[key][dest] = name
	return nil
}

func (p *control) show() error {
	what := strings.ToLower(p.take())
	if what == "available" {
		p.need("domains")
		candidate := *p.s
		for domain := range p.s.Catalog.Domains {
			candidate.Domain = domain
			if candidate.Can("domain", domain, "usage") {
				p.output = append(p.output, domain)
			}
		}
		return nil
	}
	if what == "current" {
		switch strings.ToLower(p.take()) {
		case "user":
			p.output = []string{p.s.User}
		case "domain":
			p.output = []string{p.s.Domain}
		case "privileges":
			// Only report catalog grants for this principal in the active
			// domain. File policies can narrow grants in combined mode.
			if p.s.Mode != "file" {
				for _, rule := range p.s.Catalog.Grants {
					if p.s.Roles[rule.Role] && (rule.Domain == "" || rule.Domain == p.s.Domain) {
						data, _ := json.Marshal(rule)
						p.output = append(p.output, string(data))
					}
				}
			}
		case "roles":
			for n := range p.s.Roles {
				p.output = append(p.output, n)
			}
		default:
			return badControl
		}
		return nil
	}
	if !p.s.Can("system", "", "manage_catalog") && !p.s.Can("system", "", "audit") {
		return sec.Denied
	}
	switch what {
	case "exposures", "incoming":
		if what == "incoming" {
			p.need("exposures")
		}
		for key, destinations := range p.s.Catalog.Exposures {
			id, err := graphid.Unmarshall(key)
			if err != nil {
				return err
			}
			owner := p.s.Object(id, nil).Owner
			for dest, policy := range destinations {
				if what == "incoming" && dest != p.s.Domain || what == "exposures" && owner != p.s.Domain {
					continue
				}
				data, _ := json.Marshal(map[string]string{"id": id.Text(), "owner": owner, "domain": dest, "policy": policy})
				p.output = append(p.output, string(data))
			}
		}
	case "users":
		for n := range p.i.Users {
			p.output = append(p.output, n)
		}
	case "roles":
		for n := range p.i.Roles {
			p.output = append(p.output, n)
		}
	case "domains":
		for n := range p.s.Catalog.Domains {
			p.output = append(p.output, n)
		}
	case "policies":
		for n := range p.s.Catalog.Policies {
			p.output = append(p.output, n)
		}
	case "grants", "effective":
		if what == "effective" {
			p.need("privileges")
		}
		p.need("for")
		n := p.id()
		roles := map[string]bool{n: true}
		if u := p.i.Users[n]; u != nil {
			roles = p.i.Effective(u)
		}
		for _, r := range p.s.Catalog.Grants {
			if roles[r.Role] {
				b, _ := json.Marshal(r)
				p.output = append(p.output, string(b))
			}
		}
	default:
		return badControl
	}
	return nil
}

func (m *MetaDBService) control(ctx context.Context, s *sec.Session, r *pb.QueryRequest) (*pb.QueryResponse, bool, error) {
	tokens, ok, err := query.SecurityTokens(r.Text)
	if !ok {
		return nil, false, nil
	}
	if err != nil {
		return nil, true, badControl
	}
	if r.GraphIdFormat != pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_TEXT && r.GraphIdFormat != pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_UNSPECIFIED {
		return nil, true, badControl
	}
	for key := range r.TypedParameters {
		if _, ok := r.Parameters[key]; ok {
			return nil, true, badControl
		}
	}
	if len(metadata.ValueFromIncomingContext(ctx, "metagraph-min-position")) != 0 {
		return nil, true, badControl
	}
	p := control{tokens: tokens, s: s, i: s.Catalog.Identities, file: m.Mdb.Config.Security.Identities.Mode == "file"}
	if p.file {
		p.i = s.Files.Identities
	}
	op := strings.ToLower(p.take())
	var subject string
	if (op == "alter" || op == "drop") && len(p.tokens) > 1 {
		if strings.EqualFold(p.tokens[0], "user") {
			subject = p.tokens[1]
		} else if strings.EqualFold(p.tokens[0], "service") && len(p.tokens) > 2 {
			subject = p.tokens[2]
		}
	}
	write := op != "show" && op != "explain" && op != "login" && op != "logout"
	var out *pb.QueryResponse
	err = m.Mdb.WithStorageRequest(ctx, write, func(tx *db.MetagraphDb) error {
		var e error
		switch op {
		case "login", "logout":
			if len(p.tokens) > 0 {
				return badControl
			}
			auth := metadata.ValueFromIncomingContext(ctx, "authorization")[0]
			if op == "login" {
				if !strings.Contains(auth, ":") && strings.HasPrefix(auth, "Bearer ") {
					return sec.Denied
				}
				raw, err := m.access.issue(p.i.Users[s.User])
				if err != nil {
					return err
				}
				p.output = []string{raw}
			} else {
				delete(m.access.sessions, sha256.Sum256([]byte(strings.TrimPrefix(auth, "Bearer "))))
				p.output = []string{"logout"}
			}
		case "explain":
			e = p.explain(tx, r)
		case "grant", "revoke":
			e = p.grant(op == "grant", tx)
		case "create", "alter", "drop":
			e = p.ddl(op, tx)
		case "expose", "unexpose":
			e = p.expose(op == "expose", r, tx)
		case "show":
			e = p.show()
		default:
			return badControl
		}
		if e != nil {
			return e
		}
		if p.err != nil || len(p.tokens) > 0 {
			return badControl
		}
		if write {
			if e := s.Catalog.Save(tx.Metastore); e != nil {
				return badControl
			}
			p.output = []string{op}
		}
		slices.Sort(p.output)
		result := queryexec.Result{Columns: []string{"result"}}
		for _, v := range p.output {
			result.Rows = append(result.Rows, []queryexec.Cell{{Type: query.TYPE_STRING, String: v}})
		}
		rows, e := encodeQueryRows(ctx, result, r.GraphIdFormat)
		if e != nil {
			return e
		}
		out = &pb.QueryResponse{Result: &pb.QueryResponse_Rows{Rows: rows}}
		if proto.Size(out) > m.queryResultLimit() {
			return status.Error(codes.ResourceExhausted, "result too large")
		}
		return nil
	})
	if err == nil && subject != "" {
		m.access.revoke(subject)
	}
	log.WithFields(log.Fields{"action": op, "actor": s.User, "success": err == nil}).Info("access control")
	if err != nil {
		if _, ok := status.FromError(err); !ok && err != sec.Denied {
			err = status.Error(codes.Internal, fmt.Sprintf("%s failed", op))
		}
	}
	return out, true, err
}

// EXPLAIN ACCESS FOR user READ ON NODE 'node-1:1' runs the same object
// checks as a query. Only auditors may inspect another principal.
func (p *control) explain(tx *db.MetagraphDb, r *pb.QueryRequest) error {
	if !p.s.Can("system", "", "audit") {
		return sec.Denied
	}
	p.need("access")
	p.need("for")
	u := p.i.Users[p.id()]
	if u == nil {
		return badControl
	}
	s := *p.s
	s.User = u.Name
	s.Roles = p.i.Effective(u)
	rights := p.rights()
	if len(rights) != 1 || len(rights[0].Fields) > 1 {
		return badControl
	}
	a := rights[0].Actions[0]
	field := ""
	if len(rights[0].Fields) > 0 {
		field = rights[0].Fields[0]
	}
	p.need("on")
	kind := strings.ToLower(p.id())
	id, err := p.graphID(r)
	if err != nil || graphid.EntityTypeToString[id.EntityType] != kind || (kind != "node" && kind != "edge") || !sec.ValidAction(kind, a) {
		return badControl
	}
	t, err := queryexec.AccessTarget(tx, &s, id)
	if err != nil {
		return badControl
	}
	allowed := (u.Enabled == nil || *u.Enabled) && s.Can("domain", s.Domain, "usage")
	if a == "update_field" {
		allowed = allowed && s.CanUpdateField(t, field)
	} else {
		allowed = allowed && s.Allows(t, "read", "") && s.Allows(t, a, field)
	}
	if allowed && kind == "edge" {
		edge, err := tx.EdgeRepo.GetByID(id)
		if err != nil {
			return badControl
		}
		for _, end := range []graphid.GraphID{edge.GetFromId(), edge.GetToId()} {
			node, err := queryexec.AccessTarget(tx, &s, end)
			if err != nil || !s.Allows(node, "read", "") {
				allowed = false
			}
		}
	}
	p.output = []string{fmt.Sprintf("allowed=%t domain=%s owner=%s mode=%s", allowed, s.Domain, t.Owner, s.Mode)}
	if t.Scope == "exposed" {
		p.output = append(p.output, "policy="+s.Catalog.Exposures[id.Marshall()][s.Domain])
	}
	if s.Mode != "catalog" {
		rule := "no match"
		for _, x := range s.Files.Rules {
			if x.Matches(&s, t, a, field) {
				rule = x.ID + " " + x.Effect + " " + x.Source
				break
			}
		}
		p.output = append(p.output, "revision="+s.Files.Revision, "rule="+rule)
	}
	if s.Mode != "file" {
		for _, x := range s.Catalog.Grants {
			if x.Matches(&s, t, a, field) {
				p.output = append(p.output, "role="+x.Role)
			}
		}
	}
	return nil
}
