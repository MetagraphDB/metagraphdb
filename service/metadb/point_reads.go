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

// Keep point reads and long expansions in separate queues so a cheap
// projection never has to wait for an entire BFS to finish.
type readSlots struct {
	once  sync.Once
	slots chan struct{}
}

type pointReads struct {
	readSlots
	plans [256]atomic.Pointer[pointPlan]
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
	return r.readSlots.acquire(ctx, 2)
}

func (r *readSlots) acquire(ctx context.Context, processorsPerSlot int) error {
	r.once.Do(func() { r.slots = make(chan struct{}, max(1, runtime.GOMAXPROCS(0)/processorsPerSlot)) })
	select {
	case r.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (r *readSlots) release() { <-r.slots }
