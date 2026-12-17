// Package queryinput decodes the gRPC parameter types for the MDB compiler.
// The Workspace gateway and the database use the same validation rules.
package queryinput

import (
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"metagraph-db/lib/config"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
	"metagraph-db/service/metadb/pb"
)

// Decode validates scalar, GraphID, list and row batch parameters.
func Decode(req *pb.QueryRequest, wireBytes int, limits config.QueryLimits) (query.Inputs, error) {
	inputs := query.Inputs{
		Limits:     limits,
		NumericIDs: make(map[string]uint64, len(req.GetParameters())),
		TextIDs:    make(map[string]string, len(req.GetTypedParameters())),
		WireBytes:  wireBytes,
	}
	for name, id := range req.GetParameters() {
		inputs.NumericIDs[name] = id.GetEntityId()
	}
	for name, parameter := range req.GetTypedParameters() {
		if _, exists := inputs.NumericIDs[name]; exists {
			return query.Inputs{}, status.Errorf(codes.InvalidArgument, "параметр %q задан дважды", name)
		}
		switch value := parameter.GetValue().(type) {
		case *pb.QueryParameter_List:
			if value == nil || value.List == nil {
				break
			}
			if len(value.List.Values) > limits.ReadMaxIDs {
				return query.Inputs{}, status.Errorf(codes.ResourceExhausted, "слишком много элементов в %q", name)
			}
			list := make([]query.InputValue, len(value.List.Values))
			for i, cell := range value.List.Values {
				v, ok := queryInputValue(cell)
				if !ok {
					return query.Inputs{}, status.Errorf(codes.InvalidArgument, "ошибка в параметре %q на позиции %d", name, i+1)
				}
				list[i] = v
			}
			if inputs.Lists == nil {
				inputs.Lists = make(map[string][]query.InputValue)
			}
			inputs.Lists[name] = list
			continue
		case *pb.QueryParameter_MapValue:
			if value == nil || value.MapValue == nil {
				break
			}
			if len(value.MapValue.Values) > limits.ReadMaxIDs {
				return query.Inputs{}, status.Errorf(codes.ResourceExhausted, "слишком много элементов в %q", name)
			}
			m := make(map[string]query.InputValue, len(value.MapValue.Values))
			for k, cell := range value.MapValue.Values {
				v, ok := queryInputValue(cell)
				if !ok {
					return query.Inputs{}, status.Errorf(codes.InvalidArgument, "ошибка в параметре %q в поле %q", name, k)
				}
				m[k] = v
			}
			if inputs.Maps == nil {
				inputs.Maps = make(map[string]map[string]query.InputValue)
			}
			inputs.Maps[name] = m
			continue
		case *pb.QueryParameter_GraphId:
			if value == nil {
				break
			}
			inputs.TextIDs[name] = value.GraphId
			continue
		case *pb.QueryParameter_RowBatch:
			if value == nil {
				break
			}
			batch, err := decodeQueryBatch(value.RowBatch, limits.WriteMaxRows)
			if err != nil {
				return query.Inputs{}, status.Errorf(status.Code(err), "параметр %q: %s", name, status.Convert(err).Message())
			}
			if inputs.Batches == nil {
				inputs.Batches = make(map[string]query.InputBatch)
			}
			inputs.Batches[name] = batch
			continue
		case *pb.QueryParameter_GraphIds:
			if value == nil || value.GraphIds == nil {
				break
			}
			raw := value.GraphIds.GetIds()
			if len(raw) > limits.WriteMaxSteps {
				return query.Inputs{}, status.Errorf(codes.ResourceExhausted, "слишком много GraphID в параметре %q", name)
			}
			ids := make([]graphid.GraphID, len(raw))
			for i, text := range raw {
				id, err := graphid.Parse(text)
				if err != nil {
					return query.Inputs{}, status.Errorf(codes.InvalidArgument, "параметр %q: неверный GraphID на позиции %d", name, i+1)
				}
				ids[i] = id
			}
			if inputs.GraphIDLists == nil {
				inputs.GraphIDLists = make(map[string][]graphid.GraphID)
			}
			inputs.GraphIDLists[name] = ids
			continue
		default:
			if scalar, ok := inputValue(value); ok {
				if inputs.Scalars == nil {
					inputs.Scalars = make(map[string]query.InputValue)
				}
				inputs.Scalars[name] = scalar
				continue
			}
		}
		return query.Inputs{}, status.Errorf(codes.InvalidArgument, "не задан тип параметра %q", name)
	}
	return inputs, nil
}
