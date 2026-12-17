package queryinput

import (
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
	"metagraph-db/service/metadb/pb"
)

func decodeQueryBatch(request *pb.QueryRowBatch, maxRows int) (query.InputBatch, error) {
	if request == nil {
		return query.InputBatch{}, status.Error(codes.InvalidArgument, "не задан пакет строк")
	}
	if len(request.Rows) > maxRows {
		return query.InputBatch{}, status.Error(codes.ResourceExhausted, "слишком много входных строк")
	}
	batch := query.InputBatch{
		Columns: make([]query.InputColumn, len(request.Columns)),
		Rows:    make([][]query.InputValue, len(request.Rows)),
	}
	for i, column := range request.Columns {
		batch.Columns[i].Name = column.GetName()
		switch column.GetType() {
		case pb.QueryInputType_QUERY_INPUT_TYPE_GRAPH_ID:
			batch.Columns[i].Type = query.TYPE_GRAPH_ID
		case pb.QueryInputType_QUERY_INPUT_TYPE_STRING:
			batch.Columns[i].Type = query.TYPE_STRING
		case pb.QueryInputType_QUERY_INPUT_TYPE_INT64:
			batch.Columns[i].Type = query.TYPE_INTEGER
		case pb.QueryInputType_QUERY_INPUT_TYPE_FLOAT:
			batch.Columns[i].Type = query.TYPE_FLOAT
		case pb.QueryInputType_QUERY_INPUT_TYPE_BOOL:
			batch.Columns[i].Type = query.TYPE_BOOL
		case pb.QueryInputType_QUERY_INPUT_TYPE_DECIMAL:
			batch.Columns[i].Type = query.TYPE_DECIMAL
		case pb.QueryInputType_QUERY_INPUT_TYPE_DATE:
			batch.Columns[i].Type = query.TYPE_DATE
		case pb.QueryInputType_QUERY_INPUT_TYPE_DATETIME:
			batch.Columns[i].Type = query.TYPE_DATETIME
		case pb.QueryInputType_QUERY_INPUT_TYPE_DURATION:
			batch.Columns[i].Type = query.TYPE_DURATION
		case pb.QueryInputType_QUERY_INPUT_TYPE_BYTES:
			batch.Columns[i].Type = query.TYPE_BYTES
		case pb.QueryInputType_QUERY_INPUT_TYPE_NULL:
			batch.Columns[i].Type = query.TYPE_NULL
		default:
			return query.InputBatch{}, status.Errorf(codes.InvalidArgument, "неверный тип столбца %d", i+1)
		}
	}
	for i, row := range request.Rows {
		if len(row.GetValues()) != len(batch.Columns) {
			return query.InputBatch{}, status.Errorf(codes.InvalidArgument, "строка %d не соответствует схеме пакета", i+1)
		}
		batch.Rows[i] = make([]query.InputValue, len(batch.Columns))
		for j, cell := range row.GetValues() {
			value, ok := queryInputValue(cell)
			if !ok || value.Type != batch.Columns[j].Type && value.Type != query.TYPE_NULL {
				return query.InputBatch{}, status.Errorf(codes.InvalidArgument, "неверное значение в строке %d, столбце %d", i+1, j+1)
			}
			batch.Rows[i][j] = value
		}
	}
	return batch, nil
}

func queryInputValue(cell *pb.QueryInputValue) (query.InputValue, bool) {
	return inputValue(cell.GetValue())
}

func inputValue(raw any) (query.InputValue, bool) {
	switch value := raw.(type) {
	case *pb.QueryInputValue_GraphId:
		if value != nil {
			id, err := graphid.Parse(value.GraphId)
			return query.InputValue{Type: query.TYPE_GRAPH_ID, GraphID: id}, err == nil
		}
	case *pb.QueryInputValue_StringValue:
		if value != nil {
			return query.InputValue{Type: query.TYPE_STRING, String: value.StringValue}, true
		}
	case *pb.QueryParameter_StringValue:
		if value != nil {
			return query.InputValue{Type: query.TYPE_STRING, String: value.StringValue}, true
		}
	case *pb.QueryInputValue_IntegerValue:
		if value != nil {
			return query.InputValue{Type: query.TYPE_INTEGER, Int64: value.IntegerValue}, true
		}
	case *pb.QueryParameter_IntegerValue:
		if value != nil {
			return query.InputValue{Type: query.TYPE_INTEGER, Int64: value.IntegerValue}, true
		}
	case *pb.QueryInputValue_BoolValue:
		if value != nil {
			return query.InputValue{Type: query.TYPE_BOOL, Bool: value.BoolValue}, true
		}
	case *pb.QueryParameter_BoolValue:
		if value != nil {
			return query.InputValue{Type: query.TYPE_BOOL, Bool: value.BoolValue}, true
		}
	case *pb.QueryInputValue_FloatValue:
		if value != nil {
			return query.InputValue{Type: query.TYPE_FLOAT, Float64: value.FloatValue}, true
		}
	case *pb.QueryParameter_FloatValue:
		if value != nil {
			return query.InputValue{Type: query.TYPE_FLOAT, Float64: value.FloatValue}, true
		}
	case *pb.QueryInputValue_BytesValue:
		if value != nil {
			return query.InputValue{Type: query.TYPE_BYTES, String: string(value.BytesValue)}, true
		}
	case *pb.QueryParameter_BytesValue:
		if value != nil {
			return query.InputValue{Type: query.TYPE_BYTES, String: string(value.BytesValue)}, true
		}
	case *pb.QueryInputValue_Null:
		if value != nil && value.Null {
			return query.InputValue{Type: query.TYPE_NULL}, true
		}
	case *pb.QueryParameter_Null:
		if value != nil && value.Null {
			return query.InputValue{Type: query.TYPE_NULL}, true
		}
	case *pb.QueryInputValue_DecimalValue:
		if value != nil {
			v, err := query.ParseScalar(query.TYPE_DECIMAL, value.DecimalValue)
			return v, err == nil
		}
	case *pb.QueryParameter_DecimalValue:
		if value != nil {
			v, err := query.ParseScalar(query.TYPE_DECIMAL, value.DecimalValue)
			return v, err == nil
		}
	case *pb.QueryInputValue_DateValue:
		if value != nil {
			v, err := query.ParseScalar(query.TYPE_DATE, value.DateValue)
			return v, err == nil
		}
	case *pb.QueryParameter_DateValue:
		if value != nil {
			v, err := query.ParseScalar(query.TYPE_DATE, value.DateValue)
			return v, err == nil
		}
	case *pb.QueryInputValue_DatetimeValue:
		if value != nil {
			v, err := query.ParseScalar(query.TYPE_DATETIME, value.DatetimeValue)
			return v, err == nil
		}
	case *pb.QueryParameter_DatetimeValue:
		if value != nil {
			v, err := query.ParseScalar(query.TYPE_DATETIME, value.DatetimeValue)
			return v, err == nil
		}
	case *pb.QueryInputValue_DurationValue:
		if value != nil {
			v, err := query.ParseScalar(query.TYPE_DURATION, value.DurationValue)
			return v, err == nil
		}
	case *pb.QueryParameter_DurationValue:
		if value != nil {
			v, err := query.ParseScalar(query.TYPE_DURATION, value.DurationValue)
			return v, err == nil
		}

	}
	return query.InputValue{}, false
}
