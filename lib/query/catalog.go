package query

import (
	"strings"
	"unicode/utf8"

	"metagraph-db/lib/config"
)

// BindCatalog shares the resolved definitions with the request while keeping
// its parameters, limits, and wire size intact.
func (in *Inputs) BindCatalog(catalog Inputs) {
	in.CatalogVersion = catalog.CatalogVersion
	in.Functions = catalog.Functions
	in.Views = catalog.Views
	in.EntityTypes = catalog.EntityTypes
	in.sortedEntityTypes = catalog.sortedEntityTypes
}

// Catalog statements have a dedicated entry point. CREATE definitions are
// type-checked again against the locked, database-specific catalog.
type CatalogCommand struct {
	Action, Object, Name, Definition string
	// TypeID is assigned once by the catalog. A re-created explicit type
	// never inherits the previous definition's assignments.
	TypeID uint64 `json:",omitempty"`
}

func (c CatalogCommand) Writes() bool { return c.Action != "SHOW" }

func ParseCatalog(text string, limits config.QueryLimits) (*CatalogCommand, error) {
	p := compiler{lexer: lexer{text: text}, limits: limits.Effective()}
	p.advance()
	if !p.word("SHOW") && !p.word("CREATE") && !p.word("DROP") {
		return nil, nil
	}
	if len(text) > p.limits.TextMaxBytes {
		return nil, writeLimit(token{pos: p.limits.TextMaxBytes}, "размер текста превышает предел запроса")
	}
	if !utf8.ValidString(text) {
		return nil, problem(token{}, "запрос должен быть в UTF-8")
	}
	cmd := &CatalogCommand{Action: strings.ToUpper(p.current.text)}
	p.advance()
	cmd.Object = strings.ToUpper(p.current.text)
	if cmd.Action == "SHOW" {
		if !p.word("TYPES") && !p.word("FUNCTIONS") && !p.word("VIEWS") && !p.word("SCHEMA") && !p.word("CONSTRAINTS") && !p.word("PROPERTIES") {
			return nil, problem(p.current, "неизвестная команда SHOW")
		}
		p.advance()
		if cmd.Object == "PROPERTIES" && (p.word("NODE") || p.word("EDGE")) {
			cmd.Name = strings.ToUpper(p.current.text)
			p.advance()
		}
	} else {
		if !p.word("TYPE") && !p.word("VIEW") && !p.word("FUNCTION") && !p.word("CONSTRAINT") {
			return nil, problem(p.current, "ожидается TYPE, VIEW, FUNCTION или CONSTRAINT")
		}
		p.advance()
		name, err := p.catalogName(cmd.Object)
		if err != nil {
			return nil, err
		}
		cmd.Name = strings.ToUpper(name)
		if cmd.Action == "CREATE" {
			cmd.Definition = text
			if cmd.Object == "VIEW" {
				if err = p.requireWord("AS"); err != nil {
					return nil, err
				}
				if !p.word("FROM") && !p.word("MATCH") {
					return nil, problem(p.current, "представление требует запрос чтения FROM или MATCH")
				}
				cmd.Definition = text[p.current.pos:]
			}
			return cmd, nil
		}
	}
	if p.current.kind == tokenSemicolon {
		p.advance()
	}
	if p.current.kind != tokenEOF {
		return nil, problem(p.current, "ожидается конец запроса")
	}
	return cmd, nil
}

// PendingCatalog reports a name requiring server-side resolution and whether
// the enclosing statement may mutate data. It never classifies syntax errors
// as a successful compilation.
func PendingCatalog(text string, err error) (pending, write bool) {
	ce, ok := err.(*CompileError)
	if !ok || !ce.catalog {
		return false, false
	}
	p := compiler{lexer: lexer{text: text}}
	p.advance()
	return true, p.word("WRITE")
}

func (p *compiler) readView() (*Expr, error) {
	p.advance()
	if err := p.require(tokenOpen, "ожидается ( после VIEW"); err != nil {
		return nil, err
	}
	tok := p.current
	name, err := p.catalogName("VIEW")
	if err != nil {
		return nil, err
	}
	if err = p.require(tokenClose, "ожидается ) после имени представления"); err != nil {
		return nil, err
	}
	name = strings.ToUpper(name)
	plan := p.inputs.Views[name]
	if plan == nil {
		return nil, &CompileError{Offset: tok.pos, Message: "неизвестное представление", catalog: true}
	}
	if plan.Write() != nil || plan.IsExplain() || plan.IsProfile() {
		return nil, problem(tok, "ожидается представление для чтения")
	}
	if plan.viewDepth >= p.limits.ExpressionMaxDepth {
		return nil, writeLimit(tok, "превышена глубина вложенных представлений")
	}
	p.viewDepth = max(p.viewDepth, plan.viewDepth+1)
	return &Expr{kind: OP_VIEW, typ: TYPE_PROPERTIES, name: name, withInput: plan}, nil
}

// ORDER is unambiguous in a type-name position (e.g. Order BY is still a
// sorting clause elsewhere). Keep the existing rules for binding names.
func (p *compiler) catalogName(object string) (string, error) {
	if p.current.kind == tokenWord && p.followedBy(tokenDot) {
		domain := p.current.text
		p.advance()
		p.advance()
		if p.current.kind != tokenWord {
			return "", problem(p.current, "ожидается имя объекта домена")
		}
		name := p.current.text
		p.advance()
		return domain + "." + name, nil
	}
	if object == "TYPE" && p.word("ORDER") {
		name := p.current.text
		p.advance()
		return name, nil
	}
	return p.identifier()
}

// entityType consumes a type reference. A zero kind is used when the
// declaration itself determines the source kind or the operand is dynamic.
func (p *compiler) entityType(typ ValueType) (*Constraint, error) {
	start := p.current
	name, err := p.catalogName("TYPE")
	if err != nil {
		return nil, err
	}
	def := p.inputs.EntityTypes[strings.ToUpper(name)]
	if def == nil {
		return nil, &CompileError{Offset: start.pos, Message: "неизвестный тип сущности " + name, catalog: p.inputs.EntityTypes == nil}
	}
	if typ != 0 && typ != entityValueType(def.Kind) {
		return nil, problem(start, "тип "+name+" объявлен для другого вида сущности")
	}
	return def, nil
}

// IsExplainRequest also works while stored names are still unresolved.
func IsExplainRequest(text string) bool {
	p := compiler{lexer: lexer{text: text}}
	p.advance()
	if !p.word("EXPLAIN") {
		return false
	}
	p.advance()
	return !p.word("ANALYZE")
}
