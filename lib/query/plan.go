package query

import (
	"fmt"
	"strings"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/graphid"
)

const (
	MAX_TEXT_BYTES       = config.DefaultQueryTextBytes
	MAX_EXPRESSION_DEPTH = config.DefaultQueryExpressionDepth
	MAX_READ_IDS         = config.DefaultQueryReadIDs
)

type Op uint8

const (
	OP_PARAMETER Op = iota + 1
	OP_COLLECTION
	OP_VIEW
	OP_MAP_FIELD
	OP_WITH_SOURCE
	OP_BINDING
	OP_SEEK
	OP_MEMBERS
	OP_OCCURRENCES
	OP_FIELD_ID
	OP_FIELD_FRAGMENT
	OP_FIELD_DEPTH
	OP_SIZE
	OP_SUM
	OP_MIN
	OP_AVG
	OP_COUNT
	OP_COLLECT
	OP_COUNT_MATCH
	OP_MAX
	OP_SEEK_NODE
	OP_ID_LITERAL
	OP_SEEK_EDGE
	OP_ATTRIBUTE
	OP_NESTED_FRAGMENTS
	OP_CONTAINING_DIRECT
	OP_CONTAINING_TRANSITIVE
	OP_SEEK_ENTITIES
	OP_ENTITY_FIELD
	OP_PROPERTIES
	OP_SCAN_NODES
	OP_SCAN_EDGES
	OP_SCALAR_VALUE
	OP_SCAN_METAGRAPH
	OP_SCAN_FRAGMENTS
	OP_FRAGMENT_FUNCTION
	OP_FRAGMENT_STREAM
	OP_NODE_MEMBERS
	OP_EDGE_MEMBERS
	OP_CAST
	OP_COMPUTE
	OP_ROW_FIELD
	OP_PATH_FUNC
	OP_LAMBDA
	OP_OUTER
	OP_SUBQUERY
	OP_TYPES
)

type ValueType uint8

const (
	TYPE_GRAPH_ID ValueType = iota + 1
	TYPE_FRAGMENT
	TYPE_MEMBER
	TYPE_OCCURRENCE
	TYPE_INTEGER
	TYPE_MEMBERS
	TYPE_OCCURRENCES
	TYPE_NODE
	TYPE_PATH
	TYPE_EDGE
	TYPE_STRING
	TYPE_ATTRIBUTE_VALUE
	TYPE_ENTITY
	TYPE_ENTITIES
	TYPE_PROPERTIES
	TYPE_NULL
	TYPE_BOOL
	TYPE_FLOAT
	TYPE_DECIMAL
	TYPE_DATE
	TYPE_DATETIME
	TYPE_DURATION
	TYPE_BYTES
	TYPE_LIST
)

type Expr struct {
	entityTypes   []*Constraint
	itemType      ValueType
	withInput     *Plan
	function      *Expr
	fragmentDepth int
	keys          []string
	distinct      bool
	countMatch    *Predicate
	args          []*Expr
	conditions    []*Predicate
	kind          Op
	typ           ValueType
	input         *Expr
	id            graphid.GraphID
	ids           []graphid.GraphID
	scalar        InputValue
	name          string
	bindingIndex  int
	pos           int
	nullable      bool
}

func (e *Expr) Kind() Op                    { return e.kind }
func (e *Expr) Type() ValueType             { return e.typ }
func (e *Expr) Input() *Expr                { return e.input }
func (e *Expr) GraphID() graphid.GraphID    { return e.id }
func (e *Expr) GraphIDs() []graphid.GraphID { return append([]graphid.GraphID(nil), e.ids...) }
func (e *Expr) BindingIndex() int           { return e.bindingIndex }
func (e *Expr) Name() string                { return e.name }

func (e *Expr) EntityTypeCount() int         { return len(e.entityTypes) }
func (e *Expr) EntityType(i int) *Constraint { return e.entityTypes[i] }

func (e *Expr) Scalar() InputValue { return e.scalar }

type Column struct {
	Name string
	Expr *Expr
}

type SortKey struct {
	Expr       *Expr
	Descending bool
}

type Explanation struct {
	Logical  string
	Physical string
}

type Match struct {
	Path         *PathOptions
	Reachability bool
	Acyclic      bool
	MinDepth     int
	MaxDepth     int
	Distinct     bool
	Fixed        *FixedPattern
}

// A resolved empty catalog has version zero. It still needs a snapshot
// check, since a concurrent CREATE TYPE would change the result of TYPES.
func (p *Plan) CatalogResolved() bool  { return p.catalogResolved }
func (p *Plan) CatalogVersion() uint64 { return p.catalogVersion }

type Plan struct {
	correlated      bool
	viewDepth       int
	scopedCounts    bool
	catalogVersion  uint64
	catalogResolved bool
	profile         bool
	bindDepth       bool
	stages          []Stage
	sets            []SetOperation
	groupBy         []*Expr
	extraAggregates []Column
	having          *Predicate
	distinct        bool
	aggregate       bool
	source          *Expr
	sourceSeek      *Expr
	seekFilter      *Predicate
	fragmentScope   *Expr
	fragmentRows    *Expr
	columns         []Column
	explain         bool
	match           Match
	hasMatch        bool
	write           *WritePlan
	beforeMatch     *Predicate
	afterMatch      *Predicate
	limit           int64
	hasLimit        bool
	offset          int64
	hasOffset       bool
	order           []SortKey
}

func (p *Plan) Source() *Expr {
	if p.sourceSeek != nil {
		return p.sourceSeek
	}
	return p.source
}

func (p *Plan) FragmentScope() *Expr { return p.fragmentScope }
func (p *Plan) FragmentRows() *Expr  { return p.fragmentRows }
func (p *Plan) Columns() []Column    { return append([]Column(nil), p.columns...) }
func (p *Plan) IsProfile() bool      { return p.profile }
func (p *Plan) IsExplain() bool      { return p.explain }
func (p *Plan) Match() (Match, bool) { return p.match, p.hasMatch }
func (p *Plan) Write() *WritePlan    { return p.write }

func (p *Plan) BeforeMatch() *Predicate {
	if p.sourceSeek != nil {
		return p.seekFilter
	}
	return p.beforeMatch
}

func (p *Plan) AfterMatch() *Predicate { return p.afterMatch }
func (p *Plan) Limit() (int64, bool)   { return p.limit, p.hasLimit }
func (p *Plan) Offset() int64          { return p.offset }
func (p *Plan) Order() []SortKey       { return append([]SortKey(nil), p.order...) }
func (p *Plan) HasOrder() bool         { return len(p.order) != 0 }

// CompleteMetagraph guarantees that no entity was filtered out and its
// direct membership is available. Projections can include extra scalar fields.
func (p *Plan) CompleteMetagraph() bool {
	if p.aggregate || p.profile || p.HasStages() || len(p.sets) > 0 || p.source == nil || p.source.kind != OP_SCAN_METAGRAPH || p.beforeMatch != nil || p.hasMatch || p.fragmentRows != nil || p.hasLimit || p.offset != 0 {
		return false
	}
	for _, c := range p.columns {
		if c.Expr.kind == OP_BINDING && c.Expr.bindingIndex == 0 {
			return true
		}
	}
	return false
}

func (p *Plan) NeedsTargetDistinct() bool {
	return p.match.Distinct && (!p.match.Reachability || p.Source().kind == OP_SCAN_NODES)
}

// Explain описывает оба плана без доступа к базе и раскрытия значений параметров.
func (p *Plan) Explain() Explanation {
	return p.ExplainWithOrderedEntityKeys(false)
}

func (p *Plan) ExplainWithOrderedEntityKeys(enabled bool) Explanation {
	return Explanation{Logical: p.describe(true, false), Physical: p.describe(false, enabled)}
}

func (p *Plan) describe(logical, orderedKeys bool) string {
	if p.write != nil {
		return p.write.describe(logical, p.columns)
	}
	columns := make([]string, 0, len(p.columns))
	for _, col := range p.columns {
		columns = append(columns, col.Name+"="+col.Expr.describe(logical))
	}
	result := "Project(" + strings.Join(columns, ", ") + ")"
	if p.having != nil {
		result += " <- Having(" + p.having.describe(logical) + ")"
	}
	if p.aggregate {
		result += " <- Aggregate"
		if len(p.groupBy) > 0 {
			keys := make([]string, len(p.groupBy))
			for i, key := range p.groupBy {
				keys[i] = key.describe(logical)
			}
			result += "(" + strings.Join(keys, ", ") + ")"
		}
	}
	if p.distinct {
		if logical || p.DistinctRows() {
			result = "Distinct <- " + result
		} else if p.NeedsTargetDistinct() {
			result += " <- DistinctTargets"
		}
	}
	for i := len(p.stages) - 1; i >= 0; i-- {
		result += " <- " + p.stages[i].describe(logical)
	}
	var seek, intersection *Expr
	if !logical {
		seek, intersection = p.MemberSeek(), p.MemberIntersection()
	}
	if p.afterMatch != nil && seek == nil && intersection == nil {
		result += " <- Filter(" + p.afterMatch.describe(logical) + ")"
	}
	if p.hasMatch {
		result += " <- " + p.match.describe(logical)
	}

	if p.fragmentScope != nil {
		name := "CheckFragmentMembership"
		if logical {
			name = "InFragment"
		}
		if depth := p.fragmentScope.fragmentDepth; depth != 0 {
			name += "Transitively"
			if depth > 0 {
				name += fmt.Sprintf("[maxDepth=%d]", depth)
			}
		}
		result += " <- " + name + "(" + p.fragmentScope.describe(logical) + ")"
	}
	if p.fragmentRows != nil {
		switch {
		case seek != nil:
			result += " <- SeekMember(" + p.fragmentRows.input.describe(false) + ", " + seek.describe(false) + ")"
		case intersection != nil:
			result += " <- IntersectMembers(" + p.fragmentRows.input.describe(false) + ", " + intersection.describe(false) + ")"
		case !logical && p.BatchMemberProperties():
			result += " <- BatchMemberProperties(" + p.fragmentRows.input.describe(false) + ")"
		default:
			result += " <- " + p.fragmentRows.describe(logical)
		}
	}
	input, filter := p.source, p.beforeMatch
	if !logical {
		input, filter = p.Source(), p.BeforeMatch()
	}
	if filter != nil {
		result += " <- Filter(" + filter.describe(logical) + ")"
	}
	_, after, ordered := p.OrderedEntityScan()
	ordered = ordered && orderedKeys
	if len(p.order) != 0 && !ordered {
		keys := make([]string, 0, len(p.order))
		for _, key := range p.order {
			direction := " ASC"
			if key.Descending {
				direction = " DESC"
			}
			keys = append(keys, key.Expr.describe(logical)+direction)
		}
		operator := "OrderBy"
		if !logical {
			operator = "Sort"
			if p.hasLimit && !p.aggregate && !p.DistinctRows() {
				operator = "TopK"
			}
		}
		result = operator + "(" + strings.Join(keys, ", ") + ") <- " + result
	}
	if p.hasOffset {
		result = "Offset <- " + result
	}
	if p.hasLimit {
		result = "Limit <- " + result
	}
	source := input.describe(logical)
	if ordered {
		source = "OrderedEntityScan(" + sourceBindingName(input.kind)
		if p.order[0].Descending {
			source += ", DESC"
			if after != nil {
				source += ", before " + after.describe(false)
			}
		} else if after != nil {
			source += ", after " + after.describe(false)
		}
		source += ")"
	} else if !logical {
		if _, ok := p.AttributeScan(); ok {
			source = "ScanAttributes(" + sourceBindingName(p.source.kind) + ")"
		}
	}
	result += " <- " + source
	for _, op := range p.sets {
		result = "(" + result + ") " + op.Name + " (" + op.Right.describe(logical, orderedKeys) + ")"
	}
	return result
}

func sourceBindingName(op Op) string {
	if op == OP_SCAN_EDGES {
		return "EDGE"
	}
	return "NODE"
}

func (m Match) describe(logical bool) string {
	if m.Path != nil {
		return m.describePath(logical)
	}
	if m.Fixed != nil {
		return m.Fixed.describe(logical)
	}
	if m.Acyclic {
		name := "BoundedDFS"
		if logical {
			name = "AcyclicPaths"
		}
		return fmt.Sprintf("%s(%d,%d,ACYCLIC)", name, m.MinDepth, m.MaxDepth)
	}
	if !m.Reachability {
		if logical {
			return "MatchOutbound"
		}
		return "ExpandOutbound"
	}
	name := "BoundedBFS"
	if logical {
		name = "Reachable"
	}
	return fmt.Sprintf("%s(0,%d)", name, m.MaxDepth)
}

func (e *Expr) describe(logical bool) string {
	var name string
	switch e.kind {
	case OP_COMPUTE:
		args := make([]string, 0, len(e.args))
		for i, arg := range e.args {
			if i < len(e.conditions) {
				args = append(args, e.conditions[i].describe(logical))
			}
			args = append(args, arg.describe(logical))
		}
		return e.name + "(" + strings.Join(args, ", ") + ")"
	case OP_CAST:
		name = e.name
		if e.nullable {
			return "nullable(" + name + "(" + e.input.describe(logical) + "))"
		}
	case OP_TYPES:
		name = "Types"
	case OP_PATH_FUNC:
		name = e.name
	case OP_WITH_SOURCE:
		return "With(" + e.withInput.describe(logical, false) + ")"
	case OP_VIEW:
		return "View(" + e.name + ")"
	case OP_MAP_FIELD:
		return "Field(" + e.name + ", " + e.input.describe(logical) + ")"
	case OP_LAMBDA:
		return e.describeLambda(logical)
	case OP_OUTER:
		return "Outer(" + e.input.describe(logical) + ")"
	case OP_SUBQUERY:
		return e.name + "{" + e.withInput.describe(logical, false) + "}"
	case OP_COLLECTION:
		if e.typ == TYPE_LIST {
			return "List"
		}
		return "Map"
	case OP_ROW_FIELD:
		return "RowField(" + e.name + ")"
	case OP_PARAMETER:
		return "$" + e.name
	case OP_SCAN_FRAGMENTS:
		return "ScanFragments"
	case OP_FRAGMENT_FUNCTION, OP_FRAGMENT_STREAM:
		var args []string
		for _, arg := range e.args {
			args = append(args, arg.describe(logical))
		}
		return e.name + "(" + strings.Join(args, ", ") + ")"
	case OP_NODE_MEMBERS:
		name = "NodeMembers"
	case OP_EDGE_MEMBERS:
		name = "EdgeMembers"
	case OP_SCAN_METAGRAPH:
		return "ScanMetagraph"
	case OP_SCAN_NODES:
		return "ScanNodes"
	case OP_SCAN_EDGES:
		return "ScanEdges"
	case OP_SCALAR_VALUE:
		if e.name != "" {
			return "$" + e.name
		}
		return "Literal"
	case OP_ID_LITERAL:
		return "GraphIDLiteral"
	case OP_SEEK_ENTITIES:
		return "SeekEntities($" + e.name + ")"
	case OP_BINDING:
		if e.bindingIndex != 0 {
			return fmt.Sprintf("Binding(%d)", e.bindingIndex)
		}
		return "Binding"
	case OP_SEEK:
		name = "Seek"
		if logical {
			name = "FragmentByID"
		}
	case OP_SEEK_NODE:
		name = "SeekNode"
		if logical {
			name = "NodeByID"
		}
	case OP_SEEK_EDGE:
		name = "SeekEdge"
		if logical {
			name = "EdgeByID"
		}
	case OP_ATTRIBUTE:
		name = "ReadAttribute"
	case OP_ENTITY_FIELD:
		return "ReadEntityField(" + e.name + ", " + e.input.describe(logical) + ")"
	case OP_PROPERTIES:
		name = "ReadProperties"
	case OP_MEMBERS:
		name = "Members"
	case OP_OCCURRENCES:
		name = "NestedFragments"
		if logical {
			name = "FragmentOccurrences"
		}
	case OP_NESTED_FRAGMENTS:
		name = "UniqueNestedFragments"
	case OP_CONTAINING_DIRECT, OP_CONTAINING_TRANSITIVE:
		name = "ReverseFragmentIndex"
		if logical {
			name = "ContainingFragments"
		}
		mode := "DIRECTLY"
		if e.kind == OP_CONTAINING_TRANSITIVE {
			mode = "TRANSITIVELY"
		}
		if e.fragmentDepth > 0 {
			mode += fmt.Sprintf(" MAX DEPTH %d", e.fragmentDepth)
		}
		return name + "(" + mode + ", " + e.input.describe(logical) + ")"
	case OP_FIELD_ID:
		name = "FieldID"
	case OP_FIELD_FRAGMENT:
		name = "FieldFragment"
	case OP_FIELD_DEPTH:
		name = "FieldDepth"
	case OP_SIZE:
		name = "Size"
	case OP_COUNT_MATCH:
		return "CountMatch(" + e.countMatch.describe(logical) + ")"
	case OP_SUM, OP_MAX, OP_MIN, OP_COUNT, OP_AVG, OP_COLLECT:
		name = map[Op]string{OP_SUM: "Sum", OP_MAX: "Max", OP_MIN: "Min", OP_COUNT: "Count", OP_AVG: "Avg", OP_COLLECT: "Collect"}[e.kind]
		if e.input == nil {
			return name + "(*)"
		}
		if e.distinct {
			return name + "(DISTINCT " + e.input.describe(logical) + ")"
		}
	}
	if e.fragmentDepth > 0 && (e.kind == OP_OCCURRENCES || e.kind == OP_NESTED_FRAGMENTS) {
		name += fmt.Sprintf("[maxDepth=%d]", e.fragmentDepth)
	}
	return name + "(" + e.input.describe(logical) + ")"
}

type CompileError struct {
	catalog bool
	Offset  int
	Message string
	Limit   bool
}

func (e *CompileError) Error() string {
	return fmt.Sprintf("позиция %d: %s", e.Offset+1, e.Message)
}
