package query

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/scalar"
)

var constructors = map[string]ValueType{
	"string": TYPE_STRING, "int": TYPE_INTEGER, "int64": TYPE_INTEGER,
	"bool": TYPE_BOOL, "float": TYPE_FLOAT, "float64": TYPE_FLOAT,
	"decimal": TYPE_DECIMAL, "date": TYPE_DATE, "datetime": TYPE_DATETIME,
	"duration": TYPE_DURATION, "graph_id": TYPE_GRAPH_ID, "bytes": TYPE_BYTES,
}

func (t ValueType) IsScalar() bool {
	switch t {
	case TYPE_STRING, TYPE_INTEGER, TYPE_GRAPH_ID, TYPE_NULL, TYPE_BOOL, TYPE_FLOAT,
		TYPE_DECIMAL, TYPE_DATE, TYPE_DATETIME, TYPE_DURATION, TYPE_BYTES:
		return true
	}
	return false
}

var ErrConversion = errors.New("невозможно преобразовать значение")

func (v InputValue) text() string {
	switch v.Type {
	case TYPE_INTEGER:
		return strconv.FormatInt(v.Int64, 10)
	case TYPE_BOOL:
		return strconv.FormatBool(v.Bool)
	case TYPE_FLOAT:
		return strconv.FormatFloat(v.Float64, 'g', -1, 64)
	case TYPE_GRAPH_ID:
		return v.GraphID.Text()
	case TYPE_DURATION:
		return time.Duration(v.Int64).String()
	default:
		return v.String
	}
}

// Convert is used both for constant folding and for row-dependent expressions.
func Convert(v InputValue, target ValueType) (InputValue, error) {
	if !target.IsScalar() || !validInput(v) {
		return InputValue{}, ErrConversion
	}
	if v.Type == TYPE_NULL || v.Type == target {
		return v, nil
	}
	if target == TYPE_STRING {
		text := v.text()
		if utf8.ValidString(text) {
			return InputValue{Type: target, String: text}, nil
		}
		return InputValue{}, ErrConversion
	}
	if v.Type == TYPE_DATETIME && target == TYPE_DATE {
		return InputValue{Type: target, String: v.String[:10]}, nil
	}
	if v.Type == TYPE_DATE && target == TYPE_DATETIME {
		return InputValue{Type: target, String: v.String + "T00:00:00Z"}, nil
	}
	if v.Type == TYPE_INTEGER && target == TYPE_DURATION {
		return InputValue{Type: target, Int64: v.Int64}, nil
	}
	if v.Type == TYPE_DURATION && target == TYPE_INTEGER {
		return InputValue{Type: target, Int64: v.Int64}, nil
	}
	if v.Type == TYPE_FLOAT && target == TYPE_INTEGER && v.Float64 >= math.MinInt64 && v.Float64 < -float64(math.MinInt64) && math.Trunc(v.Float64) == v.Float64 {
		return InputValue{Type: target, Int64: int64(v.Float64)}, nil
	}
	if v.Type == TYPE_FLOAT && target == TYPE_DECIMAL {
		return ParseScalar(target, strconv.FormatFloat(v.Float64, 'f', -1, 64))
	}
	if v.Type == TYPE_STRING || (v.Type == TYPE_INTEGER && (target == TYPE_FLOAT || target == TYPE_DECIMAL || target == TYPE_BOOL)) ||
		(v.Type == TYPE_DECIMAL && (target == TYPE_INTEGER || target == TYPE_FLOAT)) {
		return ParseScalar(target, v.text())
	}
	return InputValue{}, ErrConversion
}

// ParseScalar validates external text and returns its canonical representation.
func ParseScalar(target ValueType, text string) (InputValue, error) {
	v := InputValue{Type: target}
	var err error
	switch target {
	case TYPE_STRING, TYPE_BYTES:
		if target == TYPE_STRING && !utf8.ValidString(text) {
			return InputValue{}, ErrConversion
		}
		v.String = text
	case TYPE_INTEGER:
		v.Int64, err = strconv.ParseInt(text, 10, 64)
	case TYPE_FLOAT:
		v.Float64, err = strconv.ParseFloat(text, 64)
	case TYPE_BOOL:
		switch strings.ToLower(text) {
		case "true", "1":
			v.Bool = true
		case "false", "0":
		default:
			err = ErrConversion
		}
	case TYPE_DECIMAL:
		v.String, err = scalar.Decimal(text)
	case TYPE_DATE:
		v.String, err = scalar.Date(text)
	case TYPE_DATETIME:
		v.String, err = scalar.DateTime(text)
	case TYPE_DURATION:
		var d time.Duration
		d, err = time.ParseDuration(text)
		v.Int64 = int64(d)
	case TYPE_GRAPH_ID:
		v.GraphID, err = graphid.Parse(text)
	default:
		err = ErrConversion
	}
	if err != nil || target == TYPE_FLOAT && (math.IsNaN(v.Float64) || math.IsInf(v.Float64, 0)) {
		return InputValue{}, ErrConversion
	}
	return v, nil
}

func (p *compiler) constructor(depth int, name token, target ValueType) (*Expr, error) {
	if depth >= p.limits.ExpressionMaxDepth {
		return nil, writeLimit(name, "глубина выражения превышает предел запроса")
	}
	p.advance() // (
	outer := p.nullable
	if target == 0 {
		p.nullable = true
	}
	arg, err := p.constructorArgument(depth+1, target)
	p.nullable = outer
	if err != nil {
		return nil, err
	}
	if err = p.require(tokenClose, "конструктор принимает ровно один аргумент"); err != nil {
		return nil, err
	}
	// nullable only changes casts inside its argument.
	if target == 0 {
		return arg, nil
	}
	expr := &Expr{kind: OP_CAST, typ: target, name: strings.ToLower(name.text), input: arg, nullable: outer, pos: name.pos}
	// A cast inside a conditional branch must run only if that branch is selected.
	if p.lazy {
		return expr, nil
	}
	var v InputValue
	switch arg.kind {
	case OP_SCALAR_VALUE:
		v = arg.scalar
	case OP_ID_LITERAL, OP_PARAMETER:
		v = InputValue{Type: TYPE_GRAPH_ID, GraphID: arg.id}
	default:
		return expr, nil
	}
	result, err := expr.Cast(v)
	if err != nil {
		return nil, problem(name, err.Error())
	}
	if result.Type == TYPE_GRAPH_ID {
		return &Expr{kind: OP_ID_LITERAL, typ: TYPE_GRAPH_ID, id: result.GraphID, pos: name.pos}, nil
	}
	return &Expr{kind: OP_SCALAR_VALUE, typ: result.Type, scalar: result, pos: name.pos}, nil
}

func (e *Expr) Cast(v InputValue) (InputValue, error) {
	out, err := Convert(v, e.typ)
	if err != nil {
		if e.nullable {
			return InputValue{Type: TYPE_NULL}, nil
		}
		return InputValue{}, fmt.Errorf("%w в %s", ErrConversion, e.name)
	}
	return out, nil
}

// Keep the original digits of decimal(1.23), including values outside int64.
// Only numeric constructors consume an unquoted fractional literal.
func (p *compiler) constructorArgument(depth int, target ValueType) (*Expr, error) {
	if (target == TYPE_DECIMAL || target == TYPE_FLOAT) && (p.current.kind == tokenInteger || p.current.kind == tokenDash) {
		saved := *p
		negative := p.current.kind == tokenDash
		if negative {
			p.advance()
		}
		if p.current.kind != tokenInteger {
			*p = saved
			return p.valueExpression(depth)
		}
		digits := p.current.text
		p.advance()
		if p.current.kind == tokenDot {
			p.advance()
			if p.current.kind != tokenInteger {
				return nil, problem(p.current, "ожидается дробная часть")
			}
			digits += "." + p.current.text
			p.advance()
		}
		if p.current.kind != tokenClose {
			*p = saved
			return p.valueExpression(depth)
		}
		if negative {
			digits = "-" + digits
		}

		return &Expr{kind: OP_SCALAR_VALUE, typ: TYPE_STRING, scalar: InputValue{Type: TYPE_STRING, String: digits}}, nil
	}
	return p.filterValue(depth)
}
