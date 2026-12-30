package query

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/scalar"
)

const (
	MAX_WRITE_ROWS          = config.DefaultQueryWriteRows
	MAX_WRITE_STEPS         = config.DefaultQueryWriteSteps
	MAX_WRITE_REQUEST_BYTES = config.DefaultQueryWriteBytes
)

// CheckWriteRequestSize permits the transport to reject oversized DML before
// decoding its typed parameters. Read requests retain their existing limits.
func CheckWriteRequestSize(text string, wireBytes int) error {
	return CheckWriteRequestSizeWithLimit(text, wireBytes, MAX_WRITE_REQUEST_BYTES)
}

func CheckWriteRequestSizeWithLimit(text string, wireBytes, limit int) error {
	if wireBytes <= limit {
		return nil
	}
	lex := lexer{text: text}
	start := lex.next()
	if start.kind == tokenWord && strings.EqualFold(start.text, "EXPLAIN") {
		start = lex.next()
	}
	if start.kind == tokenWord && strings.EqualFold(start.text, "WRITE") {
		return writeRequestLimit(start)
	}
	return nil
}

type Inputs struct {
	sortedEntityTypes []*Constraint
	EntityTypes       map[string]*Constraint
	Views             map[string]*Plan
	CatalogVersion    uint64
	Functions         map[string]Function
	Lists             map[string][]InputValue
	Maps              map[string]map[string]InputValue
	Limits            config.QueryLimits
	NumericIDs        map[string]uint64
	TextIDs           map[string]string
	Scalars           map[string]InputValue
	Batches           map[string]InputBatch
	GraphIDLists      map[string][]graphid.GraphID
	WireBytes         int
}

// InputValue holds a scalar. String also carries canonical decimal, date and
// UTC datetime text or raw bytes. Duration uses Int64 nanoseconds.
type InputValue struct {
	Type    ValueType
	GraphID graphid.GraphID
	String  string
	Int64   int64
	Float64 float64
	Bool    bool
}

type InputColumn struct {
	Name string
	Type ValueType
}

type InputBatch struct {
	Columns []InputColumn
	Rows    [][]InputValue
}

type WriteOp uint8

const (
	WRITE_BIND WriteOp = iota + 1
	WRITE_CREATE_NODE
	WRITE_CREATE_EDGE
	WRITE_CREATE_FRAGMENT
	WRITE_ADD_MEMBERSHIP
	WRITE_REMOVE_MEMBERSHIP
	WRITE_SET_ATTRIBUTE
	WRITE_REMOVE_ATTRIBUTE
	WRITE_DELETE
	WRITE_MATCH
	WRITE_MERGE_NODE
	WRITE_MERGE_EDGE
	WRITE_REWIRE
	WRITE_COPY
	WRITE_ADD_TYPE
	WRITE_REMOVE_TYPE
	WRITE_CHECK_TYPE
)

func (op WriteOp) String() string {
	switch op {
	case WRITE_BIND:
		return "BindEntity"
	case WRITE_CREATE_NODE:
		return "CreateNode"
	case WRITE_CREATE_EDGE:
		return "CreateEdge"
	case WRITE_CREATE_FRAGMENT:
		return "CreateFragment"
	case WRITE_ADD_MEMBERSHIP:
		return "AddMembership"
	case WRITE_REMOVE_MEMBERSHIP:
		return "RemoveMembership"
	case WRITE_SET_ATTRIBUTE:
		return "SetAttribute"
	case WRITE_REMOVE_ATTRIBUTE:
		return "RemoveAttribute"
	case WRITE_DELETE:
		return "DeleteEntity"
	case WRITE_MATCH:
		return "MatchTargets"
	case WRITE_MERGE_NODE:
		return "MergeNode"
	case WRITE_MERGE_EDGE:
		return "MergeEdge"
	case WRITE_REWIRE:
		return "RewireEdge"
	case WRITE_COPY:
		return "CopyEntity"
	case WRITE_ADD_TYPE:
		return "AddType"
	case WRITE_REMOVE_TYPE:
		return "RemoveType"
	case WRITE_CHECK_TYPE:
		return "CheckType"
	default:
		return "UnknownWriteOp"
	}
}

type InputOperand struct {
	Expression *Expr
	Value      InputValue
	RowColumn  int
	FromRow    bool
}

type EntityRef struct {
	Kind graphid.EntityType
	Slot int
	ID   InputOperand
}

type WriteStep struct {
	ByOwner     bool // Other names the owner instead of a fragment for membership mutations.
	Op          WriteOp
	Target      EntityRef
	Other       EntityRef
	End         EntityRef
	Selection   *WriteSelection
	EntityType  *Constraint
	Conditional bool
	OutSlot     int
	Attribute   string
	members     []graphid.GraphID
	Value       InputOperand
	Cascade     bool
	Offset      int
}

func (step WriteStep) MemberIDs() []graphid.GraphID { return slices.Clone(step.members) }

type WritePlan struct {
	steps               []WriteStep
	rows                [][]InputValue
	slots               int
	batchName           string
	stepLimit, rowLimit int
}

func (p *WritePlan) Steps() []WriteStep { return slices.Clone(p.steps) }
func (p *WritePlan) SlotCount() int     { return p.slots }
func (p *WritePlan) RowCount() int      { return len(p.rows) }

func (p *WritePlan) Input(row int, operand InputOperand) InputValue {
	if operand.FromRow {
		return p.rows[row][operand.RowColumn]
	}
	return operand.Value
}

func (p *WritePlan) describe(logical bool, columns []Column) string {
	ops := make([]string, 0, len(p.steps)+1)
	for _, step := range p.steps {
		op := step.Op.String()
		if step.ByOwner {
			op += "ByOwner"
		}
		if step.EntityType != nil {
			op += "(" + step.EntityType.Name + ")"
		}
		if step.Selection != nil {
			op += "(" + step.Selection.describe(logical) + ")"
		}
		if step.Conditional {
			op = "Conditional(" + op + ")"
		}
		ops = append(ops, op)
	}
	if len(columns) != 0 {
		ops = append(ops, "Project")
	}
	block := "Write(" + strings.Join(ops, " -> ") + ")"
	if p.batchName != "" {
		block = "ForRows($" + p.batchName + ", " + block + ")"
	}
	if !logical {
		if len(p.rows) == 0 {
			return "EmptyBatch(" + block + ")"
		}
		block = "BeginIndexedBatch -> " + block + " -> ValidateResult -> Commit(sync)"
	}
	return block
}

type writeCompiler struct {
	plan          *WritePlan
	modifications int
	bindings      map[string]EntityRef
	rowName       string
	columns       map[string]int
	columnList    []InputColumn
	idKinds       map[int]graphid.EntityType
	matched       bool
}

func (p *compiler) compileWrite(plan *Plan) (*Plan, error) {
	if p.inputs.WireBytes > p.limits.WriteRequestMaxBytes {
		return nil, writeRequestLimit(p.current)
	}
	p.advance()
	p.write = &writeCompiler{plan: &WritePlan{rows: [][]InputValue{nil}, stepLimit: p.limits.WriteMaxSteps, rowLimit: p.limits.WriteMaxRows}, bindings: make(map[string]EntityRef)}
	if p.word("FOR") {
		if err := p.writeBatch(); err != nil {
			return nil, err
		}
	}
	if err := p.require(tokenBraceOpen, "ожидается { после WRITE"); err != nil {
		return nil, err
	}
	for !p.word("RETURN") && p.current.kind != tokenBraceClose {
		if p.write.matched {
			return nil, problem(p.current, "после записи по MATCH допускается только RETURN")
		}
		if err := p.writeCommand(); err != nil {
			return nil, err
		}
		if err := p.require(tokenSemicolon, "ожидается ; после команды"); err != nil {
			return nil, err
		}
	}
	if p.write.modifications == 0 {
		return nil, problem(p.current, "WRITE требует хотя бы одну операцию записи")
	}
	if p.word("RETURN") {
		p.advance()
		var err error
		plan.columns, err = p.projections(nil)
		if err != nil {
			return nil, err
		}
		if p.current.kind == tokenSemicolon {
			p.advance()
		}
	}
	if err := p.require(tokenBraceClose, "ожидается } после блока WRITE"); err != nil {
		return nil, err
	}
	if p.current.kind == tokenSemicolon {
		p.advance()
	}
	if p.current.kind != tokenEOF {
		return nil, problem(p.current, "ожидается конец запроса")
	}
	plan.write = p.write.plan
	return plan, nil
}

func (p *compiler) writeBatch() error {
	p.advance()
	name, err := p.identifier()
	if err != nil {
		return err
	}
	if err := p.requireWord("IN"); err != nil {
		return err
	}
	param := p.current
	if err := p.require(tokenParameter, "ожидается параметр пакета"); err != nil {
		return err
	}
	batch, ok := p.inputs.Batches[param.text]
	if !ok {
		return problem(param, "ожидается типизированный пакет строк")
	}
	if len(batch.Rows) > p.limits.WriteMaxRows {
		return writeLimit(param, "слишком много входных строк")
	}
	w := p.write
	w.rowName, w.plan.batchName = name, param.text
	w.columns = make(map[string]int, len(batch.Columns))
	w.columnList = batch.Columns
	w.idKinds = make(map[int]graphid.EntityType)
	for index, column := range batch.Columns {
		if _, found := w.columns[column.Name]; found {
			return problem(param, "повтор имени столбца пакета")
		}
		if !validInputColumn(column) {
			return problem(param, "неверное имя или тип столбца пакета")
		}
		w.columns[column.Name] = index
	}
	w.plan.rows = make([][]InputValue, len(batch.Rows))
	for index, row := range batch.Rows {
		if len(row) != len(batch.Columns) {
			return problem(param, fmt.Sprintf("строка %d не соответствует схеме пакета", index+1))
		}
		for column, value := range row {
			if (value.Type != batch.Columns[column].Type && value.Type != TYPE_NULL) || !validInput(value) {
				return problem(param, fmt.Sprintf("неверное значение входной строки %d, столбец %d", index+1, column+1))
			}
		}
		w.plan.rows[index] = slices.Clone(row)
	}
	return nil
}

func validInputColumn(column InputColumn) bool {
	if len(column.Name) == 0 || !isLetter(column.Name[0]) {
		return false
	}
	for i := 1; i < len(column.Name); i++ {
		if !isLetter(column.Name[i]) && !isDigit(column.Name[i]) {
			return false
		}
	}
	return column.Type.IsScalar()
}

func validInput(value InputValue) bool {
	switch value.Type {
	case TYPE_GRAPH_ID:
		canonical, err := graphid.Unmarshall(value.GraphID.Marshall())
		return err == nil && canonical == value.GraphID && graphid.EntityTypeToString[canonical.EntityType] != ""
	case TYPE_STRING:
		return utf8.ValidString(value.String)
	case TYPE_INTEGER, TYPE_BOOL, TYPE_NULL, TYPE_BYTES, TYPE_DURATION:
		return true
	case TYPE_FLOAT:
		return !math.IsNaN(value.Float64) && !math.IsInf(value.Float64, 0)
	case TYPE_DECIMAL, TYPE_DATE, TYPE_DATETIME:
		var text string
		var err error
		switch value.Type {
		case TYPE_DECIMAL:
			text, err = scalar.Decimal(value.String)
		case TYPE_DATE:
			text, err = scalar.Date(value.String)
		case TYPE_DATETIME:
			text, err = scalar.DateTime(value.String)
		}
		return err == nil && text == value.String
	default:
		return false
	}
}

func writeLimit(tok token, message string) error {
	return &CompileError{Offset: tok.pos, Message: message, Limit: true}
}

func writeRequestLimit(tok token) error {
	return writeLimit(tok, "размер запроса записи превышает предел")
}

func (p *compiler) writeCommand() error {
	tok := p.current
	if tok.kind != tokenWord {
		return problem(tok, "ожидается команда WRITE")
	}
	p.advance()
	step := WriteStep{Offset: tok.pos}
	var err error
	switch strings.ToUpper(tok.text) {
	case "LET":
		step.Op = WRITE_BIND
		name := p.current
		if _, err = p.identifier(); err != nil {
			return err
		}
		if err = p.require(tokenEqual, "ожидается ="); err != nil {
			return err
		}
		if step.Target, err = p.writeLookup(); err == nil {
			step.OutSlot, err = p.bindWriteSlot(name, step.Target.Kind)
		}
	case "CREATE":
		return p.writeCreate(&step)
	case "MATCH":
		return p.writeMatch(step)
	case "MERGE":
		return p.writeMerge(step)
	case "MOVE":
		return p.writeMove(step)
	case "COPY":
		return p.writeCopy(step)
	case "REWIRE":
		return p.writeRewire(step)
	case "UPDATE":
		if err := p.ifExists(&step, false); err != nil {
			return err
		}
		target, err := p.writeMetaEntity()
		if err != nil {
			return err
		}
		return p.writeSet(target, step.Conditional)
	case "ADD":
		if err := p.ifExists(&step, true); err != nil {
			return err
		}
		if p.typeMutation("TO") {
			return p.writeTypeMutation(step, WRITE_ADD_TYPE, "TO")
		}
		step.Op = WRITE_ADD_MEMBERSHIP
		if p.writeObjectStart() {
			return p.writePair(step, false)
		}
		step.Target, step.Other, err = p.writeMembership("TO")
	case "REMOVE":
		if err := p.ifExists(&step, false); err != nil {
			return err
		}
		if p.typeMutation("FROM") {
			return p.writeTypeMutation(step, WRITE_REMOVE_TYPE, "FROM")
		}
		if p.writeObjectStart() {
			step.Op = WRITE_REMOVE_MEMBERSHIP
			return p.writePair(step, false)
		}
		err = p.writeRemove(&step)
	case "DELETE":
		if err := p.ifExists(&step, false); err != nil {
			return err
		}
		step.Op = WRITE_DELETE
		step.Target, err = p.writeReference()
		if err == nil && p.word("CASCADE") {
			step.Cascade = true
			p.advance()
		}
	default:
		err = problem(tok, "неизвестная команда WRITE")
	}
	if err != nil {
		return err
	}
	return p.appendWriteStep(step)
}

func (p *compiler) writeCreate(step *WriteStep) error {
	var kind graphid.EntityType
	var err error
	switch {
	case p.word("NODE"):
		kind, step.Op = graphid.ENTITY_TYPE_NODE, WRITE_CREATE_NODE
	case p.word("EDGE"):
		kind, step.Op = graphid.ENTITY_TYPE_EDGE, WRITE_CREATE_EDGE
	case p.word("FRAGMENT"):
		kind, step.Op = graphid.ENTITY_TYPE_FRAGMENT, WRITE_CREATE_FRAGMENT
		p.advance()
		if err := p.ifExists(step, true); err != nil {
			return err
		}
		if err := p.requireWord("FOR"); err != nil {
			return err
		}
		if step.Target, err = p.writeMetaEntity(); err != nil {
			return err
		}
		if p.word("WITH") {
			p.advance()
			if err := p.requireWord("MEMBERS"); err != nil {
				return err
			}
			if p.current.kind == tokenBraceOpen {
				p.advance()
				if err := p.requireWord("MATCH"); err != nil {
					return err
				}
				var name token
				step.Selection, name, err = p.selectWriteTargets(nil)
				if err != nil {
					return err
				}
				if step.Selection.Kind == graphid.ENTITY_TYPE_FRAGMENT {
					return problem(name, "участник должен быть узлом или ребром")
				}
				if err = p.require(tokenBraceClose, "ожидается } после выборки участников"); err != nil {
					return err
				}
			} else {
				step.members, err = p.graphIDsParam(p.limits.WriteMaxSteps - 1)
			}
			if err != nil {
				return err
			}
			for _, id := range step.members {
				if id.EntityType != graphid.ENTITY_TYPE_NODE && id.EntityType != graphid.ENTITY_TYPE_EDGE {
					return problem(p.current, "участник должен быть узлом или ребром")
				}
			}
		}
		return p.writeOutput(step, kind)
	default:
		return problem(p.current, "ожидается NODE, EDGE или FRAGMENT")
	}
	p.advance()
	types, err := p.createTypeList(entityValueType(kind))
	if err != nil {
		return err
	}
	if kind == graphid.ENTITY_TYPE_EDGE {
		if step.Target, step.Other, err = p.writeEndpoints(); err != nil {
			return err
		}
	}
	var owner EntityRef
	if p.word("IN") {
		p.advance()
		if owner, err = p.writeMetaEntity(); err != nil {
			return err
		}
	}
	if err = p.writeOutput(step, kind); err != nil {
		return err
	}
	// Check computed membership against the freshly created entity after
	// its inline SET. Each named type consumes a separate write step.
	for _, ref := range types {
		op := WRITE_CHECK_TYPE
		if ref.typ.Explicit {
			op = WRITE_ADD_TYPE
		}
		target := EntityRef{Kind: kind, Slot: step.OutSlot}
		if err = p.appendWriteStep(WriteStep{Op: op, Target: target, EntityType: ref.typ, Offset: ref.offset}); err != nil {
			return err
		}
	}
	if owner.Kind != 0 {
		return p.appendWriteStep(WriteStep{Op: WRITE_ADD_MEMBERSHIP, ByOwner: true, Other: owner, Target: EntityRef{Kind: kind, Slot: step.OutSlot}, Offset: step.Offset})
	}
	return nil
}

type createTypeRef struct {
	typ    *Constraint
	offset int
}

func (p *compiler) createTypeList(kind ValueType) ([]createTypeRef, error) {
	if !p.word("OF") {
		return nil, nil
	}
	if err := p.words("OF", "TYPE"); err != nil {
		return nil, err
	}
	var types []createTypeRef
	seen := make(map[string]bool)
	for {
		start := p.current
		typ, err := p.entityType(kind)
		if err != nil {
			return nil, err
		}
		if seen[typ.Name] {
			return nil, problem(start, "повтор имени типа в OF TYPE")
		}
		seen[typ.Name] = true
		types = append(types, createTypeRef{typ: typ, offset: start.pos})
		if p.current.kind != tokenComma {
			return types, nil
		}
		p.advance()
	}
}

// TYPE remains a valid alias in ADD type TO f and REMOVE type.property.
func (p *compiler) typeMutation(separator string) bool {
	if !p.word("TYPE") {
		return false
	}
	look := p.lexer
	name, sep := look.next(), look.next()
	return name.kind == tokenWord && sep.kind == tokenWord && strings.EqualFold(sep.text, separator) && look.next().kind == tokenWord
}

func (p *compiler) typeMutationHeader(step *WriteStep, op WriteOp, separator string) error {
	if err := p.requireWord("TYPE"); err != nil {
		return err
	}
	start := p.current
	typ, err := p.entityType(0)
	if err != nil {
		return err
	}
	if !typ.Explicit {
		return problem(start, "назначать и снимать можно только тип EXPLICIT")
	}
	if err = p.requireWord(separator); err != nil {
		return err
	}
	step.Op, step.EntityType = op, typ
	return nil
}

func (p *compiler) writeTypeMutation(step WriteStep, op WriteOp, separator string) error {
	if err := p.typeMutationHeader(&step, op, separator); err != nil {
		return err
	}
	var err error
	if step.Target, err = p.writeRefOf(step.EntityType.Kind); err != nil {
		return err
	}
	return p.appendWriteStep(step)
}

func (p *compiler) writeOutput(step *WriteStep, kind graphid.EntityType) error {
	var err error
	if err := p.requireWord("AS"); err != nil {
		return err
	}
	name := p.current
	if _, err := p.identifier(); err != nil {
		return err
	}
	step.OutSlot, err = p.bindWriteSlot(name, kind)
	if err != nil {
		return err
	}
	if err := p.appendWriteStep(*step); err != nil {
		return err
	}
	if kind != graphid.ENTITY_TYPE_FRAGMENT && p.word("SET") {
		return p.writeSet(p.write.bindings[name.text], false)
	}
	return nil
}

func (p *compiler) bindWriteSlot(name token, kind graphid.EntityType) (int, error) {
	if _, exists := p.write.bindings[name.text]; exists || name.text == p.write.rowName {
		return 0, problem(name, "имя уже связано в WRITE")
	}
	slot := p.write.plan.slots
	p.write.plan.slots++
	p.write.bindings[name.text] = EntityRef{Kind: kind, Slot: slot}
	return slot, nil
}

func (p *compiler) writeReference() (EntityRef, error) {
	start := p.current
	if p.word("FRAGMENT") {
		p.advance()
		return p.lookupID(start)
	}
	if _, err := p.identifier(); err != nil {
		return EntityRef{}, err
	}
	if p.current.kind == tokenOpen {
		return p.lookupID(start)
	}
	if ref, ok := p.write.bindings[start.text]; ok {
		return ref, nil
	}
	return EntityRef{}, problem(start, "неизвестное имя сущности")
}

func (p *compiler) writeRefOf(kind graphid.EntityType) (EntityRef, error) {
	start := p.current
	ref, err := p.writeReference()
	if err == nil && ref.Kind != kind {
		err = problem(start, "ожидается сущность типа "+graphid.EntityTypeToString[kind])
	}
	return ref, err
}

func (p *compiler) writeMetaEntity() (EntityRef, error) {
	start := p.current
	ref, err := p.writeReference()
	if err == nil && ref.Kind != graphid.ENTITY_TYPE_NODE && ref.Kind != graphid.ENTITY_TYPE_EDGE {
		err = problem(start, "ожидается узел или ребро")
	}
	return ref, err
}

func (p *compiler) writeLookup() (EntityRef, error) {
	tok := p.current
	if p.word("FRAGMENT") {
		p.advance()
		return p.lookupID(tok)
	}
	if _, err := p.identifier(); err != nil {
		return EntityRef{}, err
	}
	return p.lookupID(tok)
}

func (p *compiler) lookupID(start token) (EntityRef, error) {
	var kind graphid.EntityType
	switch strings.ToUpper(start.text) {
	case "NODE":
		kind = graphid.ENTITY_TYPE_NODE
	case "EDGE":
		kind = graphid.ENTITY_TYPE_EDGE
	case "FRAGMENT", "FRAGMENT_BY_ID":
		kind = graphid.ENTITY_TYPE_FRAGMENT
	default:
		return EntityRef{}, problem(start, "ожидается NODE, EDGE или FRAGMENT")
	}
	if err := p.require(tokenOpen, "ожидается ("); err != nil {
		return EntityRef{}, err
	}
	value, err := p.writeOperand(kind)
	if err != nil {
		return EntityRef{}, err
	}
	return EntityRef{Kind: kind, Slot: -1, ID: value}, p.require(tokenClose, "ожидается )")
}

func (p *compiler) writeMembership(separator string) (EntityRef, EntityRef, error) {
	target, err := p.writeMetaEntity()
	if err != nil {
		return target, EntityRef{}, err
	}
	return p.membershipAfterTarget(target, separator)
}

func (p *compiler) membershipAfterTarget(target EntityRef, separator string) (EntityRef, EntityRef, error) {
	if err := p.requireWord(separator); err != nil {
		return target, EntityRef{}, err
	}
	fragment, err := p.writeRefOf(graphid.ENTITY_TYPE_FRAGMENT)
	return target, fragment, err
}

func (p *compiler) writeRemove(step *WriteStep) error {
	start := p.current
	target, err := p.writeMetaEntity()
	if err != nil {
		return err
	}
	step.Target = target
	if p.current.kind == tokenDot {
		if target.Slot < 0 {
			return problem(start, "для удаления атрибута нужен псевдоним")
		}
		p.advance()
		step.Op = WRITE_REMOVE_ATTRIBUTE
		step.Attribute, err = p.writeAttributeName()
		return err
	}
	step.Op = WRITE_REMOVE_MEMBERSHIP
	_, step.Other, err = p.membershipAfterTarget(target, "FROM")
	return err
}

// Keep every assignment in the plan so EXPLAIN, Workspace and the write
// budget count inline and standalone updates in exactly the same way.
func (p *compiler) appendWriteStep(step WriteStep) error {
	w := p.write
	if step.Op != WRITE_BIND && step.Op != WRITE_MATCH {
		w.modifications += 1 + len(step.members)
		if rows := w.plan.RowCount(); rows != 0 && w.modifications > p.limits.WriteMaxSteps/rows {
			return writeLimit(token{pos: step.Offset}, "слишком много операций записи")
		}
	}
	w.plan.steps = append(w.plan.steps, step)
	return nil
}

func (p *compiler) writeSet(target EntityRef, conditional bool) error {
	if err := p.requireWord("SET"); err != nil {
		return err
	}
	if p.current.kind == tokenBraceOpen || p.current.kind == tokenParameter {
		return p.writeMap(target, conditional)
	}
	names := make(map[string]struct{})
	for {
		start := p.current
		if start.kind == tokenWord {
			look := p.lexer
			if look.next().kind == tokenDot {
				ref, ok := p.write.bindings[start.text]
				if !ok || target.Slot < 0 || ref.Slot != target.Slot {
					return problem(start, "псевдоним в SET должен совпадать с целью записи")
				}
				p.advance()
				p.advance()
			}
		}
		name, err := p.writeAttributeName()
		if err != nil {
			return err
		}
		if _, seen := names[name]; seen {
			return problem(start, "повтор имени атрибута в SET")
		}
		names[name] = struct{}{}
		if err := p.require(tokenEqual, "ожидается = перед значением атрибута"); err != nil {
			return err
		}
		value, err := p.writeOperand(0)
		if err != nil {
			return err
		}
		if err := p.appendWriteStep(WriteStep{Op: WRITE_SET_ATTRIBUTE, Conditional: conditional, Target: target, Attribute: name, Value: value, Offset: start.pos}); err != nil {
			return err
		}
		if p.current.kind != tokenComma {
			return nil
		}
		p.advance()
	}
}

func (p *compiler) writeAttributeName() (string, error) {
	tok := p.current
	if tok.kind != tokenWord && tok.kind != tokenString || tok.text == graphIDField {
		return "", problem(tok, "ожидается имя пользовательского атрибута")
	}
	p.advance()
	return tok.text, nil
}

func (p *compiler) writeOperand(kind graphid.EntityType) (InputOperand, error) {
	tok := p.current
	expr, err := p.filterValue(0)
	if err != nil {
		return InputOperand{}, err
	}
	var v InputValue
	switch expr.kind {
	case OP_SCALAR_VALUE:
		v = expr.scalar
	case OP_PARAMETER, OP_ID_LITERAL:
		v = InputValue{Type: TYPE_GRAPH_ID, GraphID: expr.id}
	case OP_ROW_FIELD:
		if kind != 0 {
			if err := p.checkRowGraphIDs(tok, expr.bindingIndex, kind); err != nil {
				return InputOperand{}, err
			}
		}
		return InputOperand{FromRow: true, RowColumn: expr.bindingIndex}, nil
	case OP_COMPUTE, OP_LAMBDA, OP_SUBQUERY, OP_CAST, OP_FIELD_ID, OP_ATTRIBUTE:
		if kind != 0 {
			return InputOperand{}, problem(tok, "ожидается постоянный GraphID")
		}
		base := expr
		for base.kind == OP_CAST {
			base = base.input
		}
		switch base.kind {
		case OP_COMPUTE, OP_LAMBDA, OP_SUBQUERY, OP_ROW_FIELD:
			return InputOperand{Expression: expr}, nil
		case OP_FIELD_ID, OP_ATTRIBUTE:
			if base.input.kind == OP_BINDING {
				return InputOperand{Expression: expr}, nil
			}
		}
		return InputOperand{}, problem(tok, "ожидается значение, поле строки или связанной сущности")
	default:
		return InputOperand{}, problem(tok, "ожидается значение")
	}
	if kind != 0 {
		if tok.kind == tokenString {
			v, err = Convert(v, TYPE_GRAPH_ID)
		}
		if err != nil || v.Type != TYPE_GRAPH_ID || v.GraphID.EntityType != kind {
			return InputOperand{}, problem(tok, "ожидается GraphID типа "+graphid.EntityTypeToString[kind])
		}
	}
	return InputOperand{Value: v}, nil
}

func (p *compiler) writeRowField() (*Expr, error) {
	if err := p.require(tokenDot, "ожидается поле строки"); err != nil {
		return nil, err
	}
	field := p.current
	if field.kind != tokenWord {
		return nil, problem(field, "ожидается имя поля строки")
	}
	p.advance()
	slot, ok := p.write.columns[field.text]
	if !ok {
		return nil, problem(field, "неизвестный столбец пакета")
	}
	col := p.write.columnList[slot]
	return &Expr{kind: OP_ROW_FIELD, typ: col.Type, name: col.Name, bindingIndex: slot}, nil
}

func (p *compiler) checkRowGraphIDs(field token, column int, kind graphid.EntityType) error {
	w := p.write
	if w.columnList[column].Type != TYPE_GRAPH_ID {
		return problem(field, "поле строки должно иметь тип GraphID")
	}
	if previous, ok := w.idKinds[column]; ok {
		if previous != kind {
			return problem(field, "столбец использован для разных видов GraphID")
		}
		return nil
	}
	for index, row := range w.plan.rows {
		if row[column].Type != TYPE_GRAPH_ID || row[column].GraphID.EntityType != kind {
			return problem(field, fmt.Sprintf("неподходящий вид GraphID в строке %d", index+1))
		}
	}
	w.idKinds[column] = kind
	return nil
}

func entityValueType(kind graphid.EntityType) ValueType {
	switch kind {
	case graphid.ENTITY_TYPE_NODE:
		return TYPE_NODE
	case graphid.ENTITY_TYPE_EDGE:
		return TYPE_EDGE
	case graphid.ENTITY_TYPE_FRAGMENT:
		return TYPE_FRAGMENT
	default:
		return 0
	}
}
