package config

import (
	"fmt"
	"time"

	"github.com/spf13/viper"
)

const (
	DefaultQueryWorkBudget      = 1_000_000
	DefaultQueryTimeoutMS       = 30_000
	DefaultQueryTextBytes       = 64 << 10
	DefaultQueryWriteBytes      = 3 << 20
	DefaultQueryWriteRows       = 4096
	DefaultQueryWriteSteps      = 65536
	DefaultQueryReadIDs         = 4096
	DefaultQuerySortBytes       = 64 << 20
	DefaultQueryExpressionDepth = 64
	DefaultQueryMatchDepth      = 64
	DefaultGRPCRequestBytes     = 4 << 20
	DefaultAttributeRecordBytes = 1 << 16
)

type QueryLimits struct {
	WorkBudget              int `mapstructure:"work_budget"`
	TimeoutMS               int `mapstructure:"timeout_ms"`
	TextMaxBytes            int `mapstructure:"text_max_bytes"`
	WriteRequestMaxBytes    int `mapstructure:"write_request_max_bytes"`
	WriteMaxRows            int `mapstructure:"write_max_rows"`
	WriteMaxSteps           int `mapstructure:"write_max_steps"`
	ReadMaxIDs              int `mapstructure:"read_max_ids"`
	SortMaxBytes            int `mapstructure:"sort_max_bytes"`
	ExpressionMaxDepth      int `mapstructure:"expression_max_depth"`
	MatchMaxDepth           int `mapstructure:"match_max_depth"`
	GRPCRequestMaxBytes     int `mapstructure:"grpc_request_max_bytes"`
	AttributeRecordMaxBytes int `mapstructure:"attribute_record_max_bytes"`
}

func (q *QueryLimits) values() []struct {
	key      string
	value    *int
	fallback int
} {
	return []struct {
		key      string
		value    *int
		fallback int
	}{
		{"work_budget", &q.WorkBudget, DefaultQueryWorkBudget},
		{"timeout_ms", &q.TimeoutMS, DefaultQueryTimeoutMS},
		{"text_max_bytes", &q.TextMaxBytes, DefaultQueryTextBytes},
		{"write_request_max_bytes", &q.WriteRequestMaxBytes, DefaultQueryWriteBytes},
		{"write_max_rows", &q.WriteMaxRows, DefaultQueryWriteRows},
		{"write_max_steps", &q.WriteMaxSteps, DefaultQueryWriteSteps},
		{"read_max_ids", &q.ReadMaxIDs, DefaultQueryReadIDs},
		{"sort_max_bytes", &q.SortMaxBytes, DefaultQuerySortBytes},
		{"expression_max_depth", &q.ExpressionMaxDepth, DefaultQueryExpressionDepth},
		{"match_max_depth", &q.MatchMaxDepth, DefaultQueryMatchDepth},
		{"grpc_request_max_bytes", &q.GRPCRequestMaxBytes, DefaultGRPCRequestBytes},
		{"attribute_record_max_bytes", &q.AttributeRecordMaxBytes, DefaultAttributeRecordBytes},
	}
}

func setQueryDefaults() {
	for _, field := range (&QueryLimits{}).values() {
		viper.SetDefault("query."+field.key, field.fallback)
	}
}

// Effective also supports callers that construct configuration in Go.
func (q QueryLimits) Effective() QueryLimits {
	for _, field := range (&q).values() {
		if *field.value == 0 {
			*field.value = field.fallback
		}
	}
	return q
}

func (q QueryLimits) Validate() error {
	q = q.Effective()
	for _, field := range (&q).values() {
		// Keep sizes portable and representable in RPC metadata.
		if *field.value < 1 || *field.value > 1<<30 {
			return fmt.Errorf("invalid query.%s: %d (expected 1 through %d)", field.key, *field.value, 1<<30)
		}
	}
	return nil
}

func (q QueryLimits) Timeout() time.Duration {
	return time.Duration(q.TimeoutMS) * time.Millisecond
}
