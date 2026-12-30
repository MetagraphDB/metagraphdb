package metadb

import (
	"context"
	"errors"
	"strconv"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/db/queryexec"
	"metagraph-db/lib/query"
	"metagraph-db/lib/security"
	"metagraph-db/lib/storage"
	"metagraph-db/service/metadb/pb"
	"metagraph-db/service/metadb/queryinput"
)

func (m *MetaDBService) query(ctx context.Context, req *pb.QueryRequest) (_ *pb.QueryResponse, err error) {
	limits := m.queryLimits()
	ctx, cancel := context.WithTimeout(ctx, limits.Timeout())
	defer cancel()

	started := time.Now()
	stage := "request"
	wireBytes := 0
	textBytes := len(req.GetText())
	var budget *queryexec.BudgetError
	defer func() {
		if err != nil {
			err = logQueryFailure(err, stage, wireBytes, textBytes, time.Since(started), budget)
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	wireBytes = proto.Size(req)
	if err := query.CheckWriteRequestSizeWithLimit(req.GetText(), wireBytes, limits.WriteRequestMaxBytes); err != nil {
		budget = &queryexec.BudgetError{Reason: "request_wire_bytes", Limit: limits.WriteRequestMaxBytes, Requested: wireBytes}
		return nil, err
	}
	format := req.GetGraphIdFormat()
	if format != pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_UNSPECIFIED && format != pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_TEXT {
		return nil, status.Errorf(codes.InvalidArgument, "неизвестный формат GraphID: %d", format)
	}
	// Never reuse a plan that could contain another request's bindings.
	var inputs query.Inputs
	var plan *query.Plan
	cacheable := textBytes <= 1024 && len(req.GetParameters()) == 0 && len(req.GetTypedParameters()) == 0 && security.Current(ctx) == nil
	if cacheable {
		plan = m.points.lookup(req.GetText(), limits)
	}
	simplePoint := plan != nil
	if plan == nil {
		stage = "parameters"
		inputs, err = queryinput.Decode(req, wireBytes, limits)
		if err != nil {
			return nil, err
		}
	}
	stage = "compile"
	repl := m.Mdb.Replication()
	tokens := metadata.ValueFromIncomingContext(ctx, "metagraph-min-position")
	wait := func(write, explain bool) error {
		if repl != nil && write && repl.Role() == config.Slave {
			return storage.ErrReadOnlyReplica
		}
		if len(tokens) == 0 {
			return nil
		}
		if len(tokens) != 1 || repl == nil || write || explain {
			return status.Error(codes.InvalidArgument, "metagraph-min-position requires a replicated read")
		}
		return repl.Wait(ctx, tokens[0])
	}
	waited := false
	var cmd *query.CatalogCommand
	if plan == nil {
		cmd, err = query.ParseCatalog(req.GetText(), limits)
	}
	if plan == nil && err == nil && cmd == nil {
		plan, err = query.CompileRequest(req.GetText(), inputs)
		if cacheable && err == nil {
			simplePoint = m.points.remember(req.GetText(), limits, plan)
		}
		if pending, mutation := query.PendingCatalog(req.GetText(), err); pending && m.Mdb != nil && m.Mdb.Metastore != nil {
			// A stored name may first exist at the requested LSN.
			if err := wait(mutation, query.IsExplainRequest(req.GetText())); err != nil {
				return nil, err
			}
			waited = true
			if err = queryexec.ResolveCatalog(ctx, m.Mdb, &inputs); err == nil {
				plan, err = query.CompileRequest(req.GetText(), inputs)
			}
		}
	}
	if contextErr := ctx.Err(); contextErr != nil {
		return nil, contextErr
	}
	if err != nil {
		if textBytes > limits.TextMaxBytes {
			budget = &queryexec.BudgetError{Reason: "request_text_bytes", Limit: limits.TextMaxBytes, Requested: textBytes}
		}
		return nil, err
	}

	write := cmd != nil && cmd.Writes() || plan != nil && plan.Write() != nil && !plan.IsExplain()
	if !waited || write || plan != nil && plan.IsExplain() {
		if err := wait(write, plan != nil && plan.IsExplain()); err != nil {
			return nil, err
		}
	}
	if s := security.Current(ctx); s != nil && plan != nil && (plan.IsProfile() || plan.IsExplain()) && !s.Can("system", "", "monitor") {
		return nil, security.Denied
	}
	if write {
		m.writers.Add(1)
		defer m.writers.Add(-1)
	} else if m.writers.Load() > 0 {
		// Queue before taking a snapshot, after any causal wait. Neither a
		// writer nor an inner subplan ever needs a slot to make progress.
		if simplePoint {
			if err := m.points.acquire(ctx); err != nil {
				return nil, err
			}
			defer m.points.release()
		} else if kind := plan.MemberRead(); kind != query.NoMemberRead {
			slots := &m.members
			if kind == query.ShortMemberRead {
				slots = &m.shortMembers
			}
			stage = "read_admission"
			if err := slots.acquire(ctx, 1); err != nil {
				return nil, err
			}
			defer slots.release()
		}
	}
	response := &pb.QueryResponse{}
	limit := m.queryResultLimit()
	checkSize := func() error {
		size := proto.Size(response)
		if err := ctx.Err(); err != nil {
			return err
		}
		if size > limit {
			budget = &queryexec.BudgetError{Reason: "response_wire_bytes", Operator: "protobuf", Limit: limit, Requested: size, Rows: len(response.GetRows().GetRows())}
			if write {
				return budget
			}
			return status.Error(codes.ResourceExhausted, "encoded response exceeds the query byte limit")
		}
		return nil
	}
	encode := func(result queryexec.Result) error {
		stage = "encode_response"
		rows, err := encodeQueryRows(ctx, result, format)
		if err != nil {
			return err
		}
		rows.CompleteMetagraph = plan != nil && plan.CompleteMetagraph()
		response.Result = &pb.QueryResponse_Rows{Rows: rows}
		return checkSize()
	}
	switch {
	case cmd != nil:
		stage = "catalog"
		err = queryexec.ExecuteCatalog(ctx, m.Mdb, cmd, func(result queryexec.Result) error {
			if err := encode(result); err != nil {
				return err
			}
			_, err := proto.Marshal(response)
			return err
		})
	case plan.IsExplain():
		stage = "encode_response"
		explanation := plan.ExplainWithOrderedEntityKeys(m.Mdb.HasOrderedEntityKeys())
		response.Result = &pb.QueryResponse_Explanation{Explanation: &pb.QueryExplanation{
			Logical: explanation.Logical, Physical: explanation.Physical,
		}}
		err = checkSize()
	case plan.Write() != nil:
		stage = "execute_write"
		var timing *storage.WriteTiming
		if values := metadata.ValueFromIncomingContext(ctx, "metagraph-write-timing"); len(values) == 1 && values[0] == "1" {
			ctx, timing = storage.WithWriteTiming(ctx)
		}
		_, err = queryexec.ExecutePlanChecked(ctx, m.Mdb, plan, func(result queryexec.Result) error {
			if err := encode(result); err != nil {
				return err
			}
			// Validate the wire encoding while a failure can still roll back the write.
			_, err := proto.Marshal(response)
			stage = "commit_write"
			return err
		})
		if err == nil && timing != nil && timing.Commit > 0 {
			_ = grpc.SetTrailer(ctx, metadata.Pairs(
				"metagraph-write-execute-ns", strconv.FormatInt(timing.Execute.Nanoseconds(), 10),
				"metagraph-write-commit-ns", strconv.FormatInt(timing.Commit.Nanoseconds(), 10),
				"metagraph-write-commit-wait-ns", strconv.FormatInt(timing.CommitWait.Nanoseconds(), 10),
				"metagraph-write-attempts", strconv.Itoa(timing.Attempts),
				"metagraph-write-storage-ns", strconv.FormatInt(timing.StorageTotal.Nanoseconds(), 10),
				"metagraph-write-finalize-ns", strconv.FormatInt(timing.Finalize.Nanoseconds(), 10),
				"metagraph-write-publication-ns", strconv.FormatInt(timing.Publication.Nanoseconds(), 10),
				"metagraph-write-admission-wait-ns", strconv.FormatInt(timing.AdmissionWait.Nanoseconds(), 10),
				"metagraph-write-release-ns", strconv.FormatInt(timing.Release.Nanoseconds(), 10),
				"metagraph-write-release-wait-ns", strconv.FormatInt(timing.ReleaseWait.Nanoseconds(), 10),
			))
		}
	default:
		stage = "execute_read"
		for attempt := 0; ; attempt++ {
			if !plan.IsProfile() && len(plan.Sets()) == 0 {
				builder := newRowBuilder(plan, format, limit)
				err = queryexec.ExecuteReadRows(ctx, m.Mdb, plan, builder.add)
				var exceeded *queryexec.BudgetError
				if errors.As(err, &exceeded) && exceeded.Reason == "response_wire_bytes" {
					budget = exceeded
					stage = "encode_response"
					err = status.Error(codes.ResourceExhausted, "encoded response exceeds the query byte limit")
				}
				if err == nil {
					response.Result = &pb.QueryResponse_Rows{Rows: builder.rows}
					stage = "encode_response"
					err = checkSize()
				}
			} else {
				var result queryexec.Result
				result, err = queryexec.ExecutePlan(ctx, m.Mdb, plan)
				if err == nil {
					err = encode(result)
				}
			}
			// A concurrent DDL can commit between resolution and opening the read
			// snapshot. Retry only a version mismatch before execution starts.
			if attempt != 0 || len(tokens) == 0 || !errors.Is(err, queryexec.ErrCatalogChanged) {
				break
			}
			if err = queryexec.ResolveCatalog(ctx, m.Mdb, &inputs); err != nil {
				break
			}
			if plan, err = query.CompileRequest(req.GetText(), inputs); err != nil {
				break
			}
		}
	}
	if err != nil {
		return nil, err
	}
	if repl != nil && write {
		// A concurrently completed commit may raise the watermark. Waiting for
		// this prefix still guarantees visibility of the calling transaction.
		_ = grpc.SetTrailer(ctx, metadata.Pairs("metagraph-position", repl.Position().Token()))
	}
	return response, nil
}

func encodeQueryRows(ctx context.Context, result queryexec.Result, format pb.QueryGraphIdFormat) (*pb.QueryRows, error) {
	rows := &pb.QueryRows{Columns: result.Columns, Rows: make([]*pb.QueryRow, 0, len(result.Rows))}
	for _, row := range result.Rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		values := make([]*pb.QueryValue, 0, len(row))
		for _, cell := range row {
			value := encodeCell(cell, format)
			if value == nil {
				return nil, errors.New("unexpected query result type")
			}
			values = append(values, value)
		}
		rows.Rows = append(rows.Rows, &pb.QueryRow{Values: values})
	}
	return rows, nil
}

func encodeCell(cell queryexec.Cell, format pb.QueryGraphIdFormat) *pb.QueryValue {
	if cell.Null {
		return encodeScalar(cell, format)
	}
	if cell.Type == query.TYPE_LIST {
		row := &pb.QueryRow{Values: make([]*pb.QueryValue, len(cell.List))}
		for i, item := range cell.List {
			row.Values[i] = encodeCell(item, format)
			if row.Values[i] == nil {
				return nil
			}
		}
		return &pb.QueryValue{Value: &pb.QueryValue_List{List: row}}
	}
	value := &pb.QueryValue{}
	switch {
	case cell.Entity != nil && cell.Type == query.TYPE_NODE:
		value.Value = &pb.QueryValue_Node{Node: &pb.QueryNode{
			Id: cell.GraphID.Text(), Properties: encodeProperties(cell.Properties),
			FragmentId: cell.Entity.Fragment, MemberOfId: cell.Entity.MemberOf,
		}}
	case cell.Entity != nil && cell.Type == query.TYPE_EDGE:
		value.Value = &pb.QueryValue_Edge{Edge: &pb.QueryEdge{
			Id: cell.GraphID.Text(), FromId: cell.Entity.From, ToId: cell.Entity.To,
			Properties: encodeProperties(cell.Properties), FragmentId: cell.Entity.Fragment,
			MemberOfId: cell.Entity.MemberOf,
		}}
	case cell.Entity != nil && cell.Type == query.TYPE_FRAGMENT:
		value.Value = &pb.QueryValue_Fragment{Fragment: &pb.QueryFragment{
			Id: cell.GraphID.Text(), OwnerId: cell.Entity.Owner, Depth: cell.Entity.Depth,
			MatchedMemberId: cell.Entity.MatchedMember, ParentId: cell.Entity.Parent,
			MemberIds: cell.Entity.MemberIDs,
		}}
	case cell.Type == query.TYPE_PROPERTIES && cell.Properties != nil:
		value.Value = &pb.QueryValue_Properties{Properties: encodeProperties(cell.Properties)}
	case cell.Type == query.TYPE_PATH && cell.Path != nil:
		if len(cell.Path.Nodes) != len(cell.Path.Edges)+1 || len(cell.Path.Reversed) != len(cell.Path.Edges) {
			return nil
		}
		directions := make([]pb.QueryPath_Direction, len(cell.Path.Reversed))
		for i, reversed := range cell.Path.Reversed {
			directions[i] = pb.QueryPath_FORWARD
			if reversed {
				directions[i] = pb.QueryPath_REVERSE
			}
		}
		value.Value = &pb.QueryValue_Path{Path: &pb.QueryPath{
			Directions: directions,
			NodeIds:    encodePathIDs(cell.Path.Nodes),
			EdgeIds:    encodePathIDs(cell.Path.Edges),
		}}
	default:
		value = encodeScalar(cell, format)
		if value == nil {
			return nil
		}
	}
	return value
}

func encodeScalar(cell queryexec.Cell, format pb.QueryGraphIdFormat) *pb.QueryValue {
	value := &pb.QueryValue{}
	switch {
	case cell.Null:
		value.Value = &pb.QueryValue_Null{Null: true}
	case cell.Type == query.TYPE_GRAPH_ID && format == pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_TEXT:
		value.Value = &pb.QueryValue_GraphIdText{GraphIdText: cell.GraphID.Text()}
	case cell.Type == query.TYPE_GRAPH_ID:
		value.Value = &pb.QueryValue_GraphId{GraphId: cell.GraphID.Marshall()}
	case cell.Type == query.TYPE_INTEGER:
		value.Value = &pb.QueryValue_Integer{Integer: cell.Int64}
	case cell.Type == query.TYPE_STRING:
		value.Value = &pb.QueryValue_StringValue{StringValue: cell.String}

	case cell.Type == query.TYPE_BOOL:
		value.Value = &pb.QueryValue_BoolValue{BoolValue: cell.Bool}
	case cell.Type == query.TYPE_FLOAT:
		value.Value = &pb.QueryValue_FloatValue{FloatValue: cell.Float64}
	case cell.Type == query.TYPE_DECIMAL:
		value.Value = &pb.QueryValue_DecimalValue{DecimalValue: cell.String}
	case cell.Type == query.TYPE_DATE:
		value.Value = &pb.QueryValue_DateValue{DateValue: cell.String}
	case cell.Type == query.TYPE_DATETIME:
		value.Value = &pb.QueryValue_DatetimeValue{DatetimeValue: cell.String}
	case cell.Type == query.TYPE_DURATION:
		value.Value = &pb.QueryValue_DurationValue{DurationValue: time.Duration(cell.Int64).String()}
	case cell.Type == query.TYPE_BYTES:
		value.Value = &pb.QueryValue_BytesValue{BytesValue: []byte(cell.String)}
	default:
		return nil
	}
	return value
}

func encodeProperties(input *queryexec.Properties) *pb.QueryProperties {
	properties := make(map[string]*pb.QueryValue, len(input.Values))
	for name, v := range input.Values {
		properties[name] = encodeCell(v, pb.QueryGraphIdFormat_QUERY_GRAPH_ID_FORMAT_TEXT)
	}
	return &pb.QueryProperties{Values: properties}
}

func encodePathIDs(ids []graphid.GraphID) []string {
	text := make([]string, len(ids))
	for i, id := range ids {
		text[i] = id.Text()
	}
	return text
}

func queryStatus(err error) error {
	var invalid *query.CompileError
	var write *queryexec.WriteError
	var conflict *storage.ConflictError
	message := func(public string) string {
		if errors.As(err, &write) {
			return write.Location() + ": " + public
		}
		return public
	}
	switch {
	case errors.Is(err, security.Denied):
		return status.Error(codes.PermissionDenied, "access denied")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return status.FromContextError(err).Err()
	case errors.Is(err, storage.ErrReadOnlyReplica), errors.Is(err, storage.ErrHistory):
		return status.Error(codes.FailedPrecondition, err.Error())
	case errors.Is(err, storage.ErrReplicaLoading):
		return status.Error(codes.Unavailable, err.Error())
	case errors.Is(err, storage.ErrReplicationSize):
		return status.Error(codes.ResourceExhausted, err.Error())
	case errors.Is(err, queryexec.ErrCatalogChanged):
		return status.Error(codes.Aborted, err.Error())
	case errors.As(err, &conflict):
		return status.Error(codes.Aborted, "transaction conflict, retry the write")
	case errors.Is(err, query.ErrConversion):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.As(err, &invalid):
		if invalid.Limit {
			return status.Error(codes.ResourceExhausted, invalid.Error())
		}
		return status.Error(codes.InvalidArgument, invalid.Error())
	case errors.Is(err, queryexec.ErrBudget):
		return status.Error(codes.ResourceExhausted, message(queryexec.ErrBudget.Error()))
	case errors.Is(err, queryexec.ErrData):
		return status.Error(codes.DataLoss, message("query encountered missing or invalid data"))
	case errors.Is(err, queryexec.ErrWriteTarget):
		return status.Error(codes.NotFound, err.Error())
	case errors.Is(err, queryexec.ErrPrecondition):
		return status.Error(codes.FailedPrecondition, err.Error())
	default:
		return status.Error(codes.Internal, message("query execution failed"))
	}
}
