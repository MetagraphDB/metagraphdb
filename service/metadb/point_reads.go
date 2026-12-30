package metadb

import (
	"context"
	"hash/maphash"
	"runtime"
	"sync"
	"sync/atomic"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/queryexec"
	"metagraph-db/lib/query"
)

// Repeated short reads can saturate all runnable processors while Pebble
// publishes a group. Limit just these executions during concurrent writes.
// Scans, catalog operations and causal waits never take a slot.
type pointReads struct {
	writers atomic.Int64
	once    sync.Once
	slots   chan struct{}
	plans   [256]atomic.Pointer[pointPlan]
}

type pointPlan struct {
	text   string
	limits config.QueryLimits
	plan   *query.Plan
}

var pointSeed = maphash.MakeSeed()

func (r *pointReads) lookup(text string, limits config.QueryLimits) *query.Plan {
	entry := r.plans[maphash.String(pointSeed, text)%uint64(len(r.plans))].Load()
	if entry != nil && entry.text == text && entry.limits == limits {
		return entry.plan
	}
	return nil
}

// Only unparameterized literal point projections can be reused. Cache
// neither the result nor any snapshot, session or catalog bindings.
func (r *pointReads) remember(text string, limits config.QueryLimits, plan *query.Plan) bool {
	if plan.Write() != nil || plan.IsExplain() || plan.IsProfile() || plan.CatalogResolved() || !queryexec.IsPointProjection(plan) {
		return false
	}
	r.plans[maphash.String(pointSeed, text)%uint64(len(r.plans))].Store(&pointPlan{text, limits, plan})
	return true
}

func (r *pointReads) acquire(ctx context.Context) error {
	r.once.Do(func() { r.slots = make(chan struct{}, max(1, runtime.GOMAXPROCS(0)/2)) })
	select {
	case r.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (r *pointReads) release() { <-r.slots }
