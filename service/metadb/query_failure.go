package metadb

import (
	"errors"
	"strconv"
	"strings"
	"time"

	log "github.com/sirupsen/logrus"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"metagraph-db/lib/db/queryexec"
	"metagraph-db/lib/query"
	"metagraph-db/lib/storage"
)

func logQueryFailure(err error, stage string, requestBytes, textBytes int, elapsed time.Duration, budget *queryexec.BudgetError) error {
	public, ok := status.FromError(err)
	if !ok {
		public = status.Convert(queryStatus(err))
	}
	reason := "query_" + strings.ToLower(public.Code().String())
	if budget == nil {
		errors.As(err, &budget)
	}
	if budget == nil && errors.Is(err, storage.ErrAttributeRecordLimit) {
		budget = &queryexec.BudgetError{Reason: "attribute_record_bytes", Limit: storage.MAX_ATTRIBUTE_RECORD_BYTES}
		var sizeError *storage.AttributeRecordSizeError
		if errors.As(err, &sizeError) {
			budget.Limit, budget.Requested = sizeError.Limit, sizeError.Size
		}
	}
	fields := log.Fields{
		"stage": stage, "code": public.Code().String(),
		"request_bytes": requestBytes, "query_text_bytes": textBytes, "elapsed_ms": elapsed.Milliseconds(),
	}
	details := map[string]string{"stage": stage}
	if budget != nil {
		reason = budget.Reason
		fields["limit"], fields["used"], fields["requested"] = budget.Limit, budget.Used, budget.Requested
		if budget.Operator != "" {
			fields["operator"] = budget.Operator
		}
		if budget.Work > 0 {
			fields["work"] = budget.Work
		}
		if strings.HasPrefix(reason, "response_") || reason == "work_budget" {
			fields["rows"] = budget.Rows
		}
		details["limit"], details["used"], details["requested"] = strconv.Itoa(budget.Limit), strconv.Itoa(budget.Used), strconv.Itoa(budget.Requested)
	}
	var compilation *query.CompileError
	if budget == nil && errors.As(err, &compilation) && compilation.Limit {
		reason = "request_compile_limit"
		fields["constraint"] = compilation.Message
		fields["query_offset"] = compilation.Offset
	}
	if side, _, _ := strings.Cut(reason, "_"); side == "request" || side == "response" {
		fields["side"] = side
		details["side"] = side
	}
	fields["reason"] = reason
	var write *queryexec.WriteError
	if errors.As(err, &write) {
		fields["write_row"], fields["write_offset"], fields["write_operation"] = write.Row, write.Offset, write.Op
	}
	if public.Code() == codes.ResourceExhausted || public.Code() == codes.DeadlineExceeded || public.Code() == codes.Internal || public.Code() == codes.DataLoss {
		log.WithFields(fields).Error("Query failed")
	} else {
		log.WithFields(fields).Warn("Query failed")
	}
	if public.Code() == codes.ResourceExhausted {
		if tagged, detailErr := public.WithDetails(&errdetails.ErrorInfo{Domain: "metagraph-db", Reason: strings.ToUpper(reason), Metadata: details}); detailErr == nil {
			public = tagged
		}
	}
	return public.Err()
}
