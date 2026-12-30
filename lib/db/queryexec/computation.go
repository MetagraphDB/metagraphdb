package queryexec

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"metagraph-db/lib/query"
	"metagraph-db/lib/scalar"
)

// Keep evaluation of conditional branches lazy. In particular a failing
// conversion or arithmetic operation in an unused branch must not abort WRITE.
func (e *execution) compute(expr *query.Expr, row bindings) (value, error) {
	if err := e.charge(); err != nil {
		return value{}, err
	}
	null := value{Cell: Cell{Type: expr.Type(), Null: true}}
	if body := expr.FunctionBody(); body != nil {
		if err := e.chargeWork(expr.ArgCount()); err != nil {
			return value{}, err
		}
		args := make(bindings, expr.ArgCount())
		for i := range args {
			v, err := e.scalar(expr.Arg(i), row)
			if err != nil {
				return value{}, err
			}
			args[i] = v
		}
		return e.scalar(body, args)
	}
	op := expr.Name()
	if op == "CASE" || op == "COALESCE" {
		for i := 0; i < expr.ArgCount(); i++ {
			if err := e.charge(); err != nil {
				return value{}, err
			}
			if pred := expr.Condition(i); pred != nil {
				ok, err := e.accepts(pred, row, e.countScope)
				if err != nil {
					return value{}, err
				}
				if !ok {
					continue
				}
			}
			v, err := e.scalar(expr.Arg(i), row)
			if err != nil || op == "CASE" || !v.Null {
				return v, err
			}
		}
		return null, nil
	}
	left, err := e.scalar(expr.Arg(0), row)
	if err != nil || left.Null {
		return null, err
	}
	var right value
	if expr.ArgCount() == 2 {
		right, err = e.scalar(expr.Arg(1), row)
		if err != nil {
			return value{}, err
		}
		if op == "NULLIF" {
			if err := scalarOperands(op, left.Cell, right.Cell); err != nil {
				return value{}, err
			}
			if !right.Null && left.Type == right.Type && compareSortCells(left.Cell, right.Cell) == 0 {
				return null, nil
			}
			return left, nil
		}
		if right.Null {
			return null, nil
		}
		if op != "ROUND" && left.Type != right.Type {
			return value{}, calculationError(op, "разные типы операндов")
		}
	}
	if size := len(left.String) + len(right.String); size > 0 {
		cost := 1 + size/256
		// Decimal operations parse and normalize arbitrary-precision digits.
		// Account for both operands before allocating the intermediates.
		if left.Type == query.TYPE_DECIMAL {
			cost = size
		}
		if err = e.chargeWork(cost); err != nil {
			return value{}, err
		}
	}
	cell, err := evaluateComputation(op, left.Cell, right.Cell)
	return value{Cell: cell}, err
}

func calculationError(op, reason string) error {
	return fmt.Errorf("%w в %s: %s", query.ErrConversion, op, reason)
}

func evaluateComputation(op string, left, right Cell) (Cell, error) {
	var err error
	switch op {
	case "LENGTH":
		var n int
		switch left.Type {
		case query.TYPE_PATH:
			if left.Path == nil {
				return Cell{}, ErrData
			}
			n = len(left.Path.Edges)
		case query.TYPE_LIST:
			n = len(left.List)
		case query.TYPE_BYTES:
			n = len(left.String)
		case query.TYPE_STRING:
			n = utf8.RuneCountInString(left.String)
		default:
			return Cell{}, calculationError(op, "ожидается строка, байты, список или путь")
		}
		return Cell{Type: query.TYPE_INTEGER, Int64: int64(n)}, nil
	case "LOWER", "UPPER":
		if left.Type != query.TYPE_STRING {
			return Cell{}, calculationError(op, "ожидается строка")
		}
		if op == "LOWER" {
			left.String = strings.ToLower(left.String)
		} else {
			left.String = strings.ToUpper(left.String)
		}
		return left, nil
	case "YEAR", "MONTH", "DAY", "HOUR", "MINUTE", "SECOND":
		return datePart(op, left)
	case "ROUND":
		if right.Type != 0 && right.Type != query.TYPE_INTEGER || right.Int64 < 0 || right.Int64 > 308 {
			return Cell{}, calculationError(op, "точность должна быть целым числом от 0 до 308")
		}
	}
	switch left.Type {
	case query.TYPE_INTEGER:
		left.Int64, err = integerArithmetic(op, left.Int64, right.Int64)
	case query.TYPE_FLOAT:
		left.Float64, err = floatArithmetic(op, left.Float64, right.Float64, int(right.Int64))
	case query.TYPE_DECIMAL:
		switch op {
		case "ABS":
			left.String = strings.TrimPrefix(left.String, "-")
		case "NEGATE":
			if strings.HasPrefix(left.String, "-") {
				left.String = left.String[1:]
			} else if left.String != "0" {
				left.String = "-" + left.String
			}
		case "ROUND":
			x, ok := new(big.Rat).SetString(left.String)
			if !ok {
				return Cell{}, ErrData
			}
			left.String, err = scalar.Decimal(x.FloatString(int(right.Int64)))
		default:
			left.String, err = decimalArithmetic(op, left.String, right.String)
		}
	default:
		return Cell{}, calculationError(op, "ожидается число")
	}
	return left, err
}

func datePart(op string, v Cell) (Cell, error) {
	layout := time.RFC3339Nano
	if v.Type == query.TYPE_DATE && (op == "YEAR" || op == "MONTH" || op == "DAY") {
		layout = time.DateOnly
	} else if v.Type != query.TYPE_DATETIME {
		return Cell{}, calculationError(op, "ожидается дата или момент времени")
	}
	t, err := time.Parse(layout, v.String)
	if err != nil {
		return Cell{}, ErrData
	}
	t = t.UTC()
	var n int
	switch op {
	case "YEAR":
		n = t.Year()
	case "MONTH":
		n = int(t.Month())
	case "DAY":
		n = t.Day()
	case "HOUR":
		n = t.Hour()
	case "MINUTE":
		n = t.Minute()
	case "SECOND":
		n = t.Second()
	}
	return Cell{Type: query.TYPE_INTEGER, Int64: int64(n)}, nil
}

func integerArithmetic(op string, x, y int64) (int64, error) {
	switch op {
	case "ROUND":
		return x, nil
	case "ABS":
		if x >= 0 {
			return x, nil
		}
		fallthrough
	case "NEGATE":
		if x != math.MinInt64 {
			return -x, nil
		}
	case "+":
		z := x + y
		if (x^z)&(y^z) >= 0 {
			return z, nil
		}
	case "-":
		z := x - y
		if (x^z)&(x^y) >= 0 {
			return z, nil
		}
	case "*":
		if x == 0 || y == 0 {
			return 0, nil
		}
		// MinInt64 / -1 wraps in Go. Check that case before dividing back.
		if x == -1 && y == math.MinInt64 {
			break
		}
		z := x * y
		if z/x == y {
			return z, nil
		}
	case "/", "%":
		if y == 0 {
			return 0, calculationError(op, "деление на ноль")
		}
		if op == "%" {
			return x % y, nil
		}
		if x != math.MinInt64 || y != -1 {
			return x / y, nil
		}
	default:
		return 0, calculationError(op, "неизвестная операция")
	}
	return 0, calculationError(op, "переполнение Int64")
}

func floatArithmetic(op string, x, y float64, digits int) (float64, error) {
	switch op {
	case "ABS":
		x = math.Abs(x)
	case "NEGATE":
		x = -x
	case "ROUND":
		if digits == 0 {
			x = math.Round(x)
		} else if x != math.Trunc(x) {
			// Scaling a Float64 can fabricate an exact half (2.675 * 100).
			// Round the exact binary input, then convert only the final result.
			r := new(big.Rat).SetFloat64(x)
			if r == nil {
				return 0, calculationError(op, "нечисловое значение Float64")
			}
			rounded, err := strconv.ParseFloat(r.FloatString(digits), 64)
			if err != nil {
				return 0, calculationError(op, "переполнение Float64")
			}
			x = math.Copysign(rounded, x)
		}
	case "+":
		x += y
	case "-":
		x -= y
	case "*":
		x *= y
	case "/":
		if y == 0 {
			return 0, calculationError(op, "деление на ноль")
		}
		x /= y
	default:
		return 0, calculationError(op, "неподдерживаемая операция для Float64")
	}
	if math.IsInf(x, 0) || math.IsNaN(x) {
		return 0, calculationError(op, "переполнение Float64")
	}
	return x, nil
}

func decimalArithmetic(op, left, right string) (string, error) {
	x, ok := new(big.Rat).SetString(left)
	if !ok {
		return "", ErrData
	}
	y, ok := new(big.Rat).SetString(right)
	if !ok {
		return "", ErrData
	}
	_, a, _ := strings.Cut(left, ".")
	_, b, _ := strings.Cut(right, ".")
	scale := max(len(a), len(b))
	switch op {
	case "+":
		x.Add(x, y)
	case "-":
		x.Sub(x, y)
	case "*":
		x.Mul(x, y)
		scale = len(a) + len(b)
	case "/":
		if y.Sign() == 0 {
			return "", calculationError(op, "деление на ноль")
		}
		x.Quo(x, y)
		scale = 18
	default:
		return "", calculationError(op, "неподдерживаемая операция для Decimal")
	}
	return scalar.Decimal(x.FloatString(scale))
}
