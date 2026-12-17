package queryexec

import (
	"time"
	"unicode/utf8"

	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
)

func scalarCell(v query.InputValue) Cell {
	return Cell{Type: v.Type, GraphID: v.GraphID, Int64: v.Int64, String: v.String, Bool: v.Bool, Float64: v.Float64, Null: v.Type == query.TYPE_NULL}
}

func (c Cell) scalarValue() query.InputValue {
	if c.Null {
		return query.InputValue{Type: query.TYPE_NULL}
	}
	return query.InputValue{Type: c.Type, GraphID: c.GraphID, Int64: c.Int64, String: c.String, Bool: c.Bool, Float64: c.Float64}
}

// All attribute reads, including batch projections, use the same conversion.
func attributeCell(kind entities.AttributeType, v any) (Cell, error) {
	switch kind {
	case entities.AttributeTypeString:
		s := v.(string)
		if !utf8.ValidString(s) {
			return Cell{}, ErrData
		}
		return Cell{Type: query.TYPE_STRING, String: s}, nil
	case entities.AttributeTypeInt:
		return Cell{Type: query.TYPE_INTEGER, Int64: v.(int64)}, nil
	case entities.AttributeTypeBool:
		return Cell{Type: query.TYPE_BOOL, Bool: v.(bool)}, nil
	case entities.AttributeTypeFloat:
		return Cell{Type: query.TYPE_FLOAT, Float64: v.(float64)}, nil
	case entities.AttributeTypeDecimal:
		return Cell{Type: query.TYPE_DECIMAL, String: v.(string)}, nil
	case entities.AttributeTypeDate:
		return Cell{Type: query.TYPE_DATE, String: v.(string)}, nil
	case entities.AttributeTypeDateTime:
		return Cell{Type: query.TYPE_DATETIME, String: v.(string)}, nil
	case entities.AttributeTypeDuration:
		return Cell{Type: query.TYPE_DURATION, Int64: int64(v.(time.Duration))}, nil
	case entities.AttributeTypeGraphID:
		return Cell{Type: query.TYPE_GRAPH_ID, GraphID: v.(graphid.GraphID)}, nil
	case entities.AttributeTypeBytes:
		return Cell{Type: query.TYPE_BYTES, String: string(v.([]byte))}, nil
	case entities.AttributeTypeNull:
		return Cell{Type: query.TYPE_NULL, Null: true}, nil
	}
	return Cell{}, ErrData
}

func (e *execution) writeAttributeValue(operand query.InputOperand, slots bindings) (entities.AttributeType, any, error) {
	var v query.InputValue
	if operand.Expression != nil {
		var result value
		err := e.projected(func() error { var err error; result, err = e.scalar(operand.Expression, slots); return err })
		if err != nil {
			return 0, nil, err
		}
		// Dynamically typed projections (for example a map field in a
		// scalar subquery) can contain a list despite their static type.
		if !result.Null && !result.Type.IsScalar() {
			return 0, nil, calculationError("SET", "ожидается скалярное значение")
		}
		v = result.scalarValue()
	} else {
		v = e.writePlan.Input(e.writeRow, operand)
	}
	switch v.Type {
	case query.TYPE_STRING:
		return entities.AttributeTypeString, v.String, nil
	case query.TYPE_INTEGER:
		return entities.AttributeTypeInt, v.Int64, nil
	case query.TYPE_BOOL:
		return entities.AttributeTypeBool, v.Bool, nil
	case query.TYPE_FLOAT:
		return entities.AttributeTypeFloat, v.Float64, nil
	case query.TYPE_DECIMAL:
		return entities.AttributeTypeDecimal, v.String, nil
	case query.TYPE_DATE:
		return entities.AttributeTypeDate, v.String, nil
	case query.TYPE_DATETIME:
		return entities.AttributeTypeDateTime, v.String, nil
	case query.TYPE_DURATION:
		return entities.AttributeTypeDuration, time.Duration(v.Int64), nil
	case query.TYPE_GRAPH_ID:
		return entities.AttributeTypeGraphID, v.GraphID, nil
	case query.TYPE_BYTES:
		return entities.AttributeTypeBytes, []byte(v.String), nil
	case query.TYPE_NULL:
		return entities.AttributeTypeNull, nil, nil
	}
	return 0, nil, ErrData
}
