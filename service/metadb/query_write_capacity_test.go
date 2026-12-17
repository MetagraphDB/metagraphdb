//go:build !race || stress

package metadb

import (
	"testing"

	"metagraph-db/lib/query"
)

// Pebble captures a stack for each table iterator under -race. At maximum
// capacity that instrumentation alone can exhaust the production RPC deadline.
// Always run this case on ordinary builds. Use -tags=stress to opt in with -race.
func TestMixedWriteCapacity(t *testing.T) {
	runWriteSizes(t, []int{query.MAX_WRITE_ROWS})
}
