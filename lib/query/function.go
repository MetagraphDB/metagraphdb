package query

import (
	"sort"
	"strings"
	"unicode/utf8"

	"metagraph-db/lib/config"
)

// Function is the persisted source definition. A query only compiles functions
// it actually calls. Bodies cannot capture request parameters or graph bindings.
type Function struct {
	// Catalog definitions capture only their direct dependencies by local name.
	Bound        map[string]Function
	Name         string
	Params       []string
	Body         string
	Dependencies []string
}

// Reusing a previously compiled body deeper in the expression tree would
// bypass the expression depth limit. Cache each distinct call depth separately.
type compiledFunction struct {
	compiling bool
	bodies    map[int]*Expr
}

func (e *Expr) FunctionBody() *Expr { return e.function }

func ParseFunction(text string, available map[string]Function) (*Function, error) {
	return ParseFunctionWithLimits(text, available, config.QueryLimits{})
}

func ParseFunctionWithLimits(text string, available map[string]Function, limits config.QueryLimits) (*Function, error) {
	limits = limits.Effective()
	if len(text) > limits.TextMaxBytes {
		return nil, writeLimit(token{pos: limits.TextMaxBytes}, "размер текста превышает предел запроса")
	}
	if !utf8.ValidString(text) {
		return nil, problem(token{}, "текст функции должен быть в UTF-8")
	}
	p := compiler{lexer: lexer{text: text}, inputs: Inputs{Functions: available}, limits: limits}
	p.advance()
	if err := p.words("CREATE", "FUNCTION"); err != nil {
		return nil, err
	}
	nameToken := p.current
	name, err := p.catalogName("FUNCTION")
	if err != nil {
		return nil, err
	}
	fn := &Function{Name: strings.ToUpper(name)}
	if _, found := available[fn.Name]; found || builtinFunctionName(fn.Name) {
		return nil, problem(nameToken, "имя функции уже занято")
	}
	if err = p.require(tokenOpen, "ожидается ( после имени функции"); err != nil {
		return nil, err
	}
	p.fixedBindings = make(map[string]patternBinding)
	if p.current.kind != tokenClose {
		for {
			start := p.current
			param, err := p.identifier()
			if err != nil {
				return nil, err
			}
			if _, found := p.fixedBindings[param]; found {
				return nil, problem(start, "повтор имени аргумента")
			}
			if len(fn.Params) >= limits.ReadMaxIDs {
				return nil, writeLimit(start, "слишком много аргументов функции")
			}
			p.fixedBindings[param] = patternBinding{typ: TYPE_ATTRIBUTE_VALUE, slot: len(fn.Params)}
			fn.Params = append(fn.Params, param)
			if p.current.kind != tokenComma {
				break
			}
			p.advance()
		}
	}
	if err = p.require(tokenClose, "ожидается ) после списка аргументов"); err != nil {
		return nil, err
	}
	if err = p.requireWord("AS"); err != nil {
		return nil, err
	}
	start := p.current.pos
	p.defining = map[string]bool{}
	if _, err = p.valueExpression(0); err != nil {
		return nil, err
	}
	fn.Body = strings.TrimSpace(text[start:p.current.pos])
	if p.current.kind == tokenSemicolon {
		p.advance()
	}
	if p.current.kind != tokenEOF {
		return nil, problem(p.current, "ожидается конец определения функции")
	}
	for dependency := range p.defining {
		fn.Dependencies = append(fn.Dependencies, dependency)
	}
	sort.Strings(fn.Dependencies)
	return fn, nil
}

func builtinFunctionName(name string) bool {
	if knownLambda(name) || knownComputation(name) || constructors[strings.ToLower(name)] != 0 {
		return true
	}
	if _, ok := fragmentFunctions[name]; ok {
		return true
	}
	switch name {
	case "NODE", "EDGE", "FRAGMENT", "FRAGMENT_BY_ID", "MEMBERS", "FRAGMENT_OCCURRENCES", "ENTITIES", "SIZE", "METAGRAPH", "VIEW",
		"DEGREE", "IN_DEGREE", "OUT_DEGREE", "COST", "NODES", "EDGES", "NULLABLE", "AVG", "COLLECT", "HAS_PROPERTY", "CASE":
		return true
	}
	return false
}

func (p *compiler) userCall(depth int, name token, fn Function) (*Expr, error) {
	if depth >= p.limits.ExpressionMaxDepth {
		return nil, writeLimit(name, "глубина вызовов превышает предел запроса")
	}
	key := strings.ToUpper(name.text)
	if p.defining != nil {
		p.defining[key] = true
	}
	p.advance() // (
	e := &Expr{kind: OP_COMPUTE, pos: name.pos, name: key}
	if p.current.kind != tokenClose {
		for {
			if len(e.args) >= len(fn.Params) {
				return nil, problem(p.current, "слишком много аргументов функции")
			}
			arg, err := p.valueExpression(depth + 1)
			if err != nil {
				return nil, err
			}
			e.args = append(e.args, arg)
			if p.current.kind != tokenComma {
				break
			}
			p.advance()
		}
	}
	if len(e.args) != len(fn.Params) {
		return nil, problem(name, "недостаточно аргументов функции")
	}
	if err := p.require(tokenClose, "ожидается ) после аргументов"); err != nil {
		return nil, err
	}
	if p.compiledFunctions == nil {
		p.compiledFunctions = map[string]*compiledFunction{}
	}
	if fn.Bound != nil {
		key = fn.Name
	}
	program := p.compiledFunctions[key]
	if program == nil {
		program = &compiledFunction{bodies: make(map[int]*Expr)}
		p.compiledFunctions[key] = program
	}
	if program.compiling {
		return nil, problem(name, "рекурсивный вызов функции")
	}
	body := program.bodies[depth]
	if body == nil {
		if len(fn.Body) > p.limits.TextMaxBytes || len(fn.Params) > p.limits.ReadMaxIDs {
			return nil, writeLimit(name, "определение функции превышает предел запроса")
		}
		// An in-progress marker also detects indirect recursion in imported definitions.
		program.compiling = true
		functions := p.inputs.Functions
		if fn.Bound != nil {
			functions = fn.Bound
		}
		inner := compiler{lexer: lexer{text: fn.Body}, limits: p.limits, inputs: Inputs{Functions: functions},
			compiledFunctions: p.compiledFunctions, defining: map[string]bool{}, fixedBindings: map[string]patternBinding{}}
		for i, param := range fn.Params {
			inner.fixedBindings[param] = patternBinding{typ: TYPE_ATTRIBUTE_VALUE, slot: i}
		}
		inner.advance()
		var err error
		body, err = inner.valueExpression(depth + 1)
		if err != nil {
			return nil, err
		}
		if inner.current.kind != tokenEOF {
			return nil, problem(name, "некорректное выражение функции")
		}
		program.bodies[depth] = body
		program.compiling = false
	}
	e.function = body
	e.typ = body.typ
	return e, nil
}
