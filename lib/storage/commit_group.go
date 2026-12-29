package storage

import (
	"context"
	"time"

	"github.com/cockroachdb/pebble"
)

// Combine only small standalone batches already in the queue. The first
// admitted writer owns all of them until done closes. The original callers
// keep their buffers and transaction locks alive through publication.
type smallGroup struct {
	members []*queuedCommit
	done    chan struct{}
	stats   pebble.BatchCommitStats
	err     error
}

type queuedCommit struct {
	ctx      context.Context
	batch    *pebble.Batch
	combined *smallGroup
	skipped  error
	ready    chan struct{}
	size     int
}

// Admit a FIFO prefix with both count and byte bounds. An oversized first
// batch proceeds alone. Do not delay an uncontended write for batching.
const maxCommitGroup = 32
const maxCombinedBytes = 4 << 10

func (db *PebbleDB) startCommitGroup() {
	if db.pendingSync != nil || db.commitQueue.Len() == 0 {
		return
	}
	db.pendingSync = &publicationGroup{done: make(chan struct{})}
	remaining := maxGroupBytes
	var waiting [maxCommitGroup]*queuedCommit
	for db.committing < maxCommitGroup && db.commitQueue.Len() != 0 {
		front := db.commitQueue.Front()
		w := front.Value.(*queuedCommit)
		if db.committing > 0 && w.size > remaining {
			break
		}
		db.commitQueue.Remove(front)
		remaining -= w.size
		waiting[db.committing] = w
		db.committing++
	}
	members := waiting[:db.committing]
	if db.replication == nil && len(members) > 1 && maxGroupBytes-remaining <= maxCombinedBytes {
		c := &smallGroup{members: members, done: make(chan struct{})}
		for _, w := range members {
			w.combined = c
		}
		db.committing = 1
	}
	for _, w := range members {
		close(w.ready)
	}
}

func (db *PebbleDB) commitSynced(ctx context.Context, batch *pebble.Batch, state *replicaState) error {
	timing, _ := ctx.Value(writeTimingKey{}).(*WriteTiming)
	var w *queuedCommit
	db.publication.Lock()
	if db.pendingSync == nil {
		db.pendingSync = &publicationGroup{done: make(chan struct{})}
		db.committing = 1
	} else {
		ready := make(chan struct{})
		w = &queuedCommit{ctx: ctx, batch: batch, ready: ready, size: batch.Len()}
		entry := db.commitQueue.PushBack(w)
		var queued time.Time
		if timing != nil {
			queued = time.Now()
		}
		db.publication.Unlock()
		select {
		case <-ready:
		case <-ctx.Done():
		}
		db.publication.Lock()
		if timing != nil {
			timing.AdmissionWait += time.Since(queued)
		}
		// A concurrent handoff may have counted us in the next group.
		// In that case we must retire our slot even on cancellation.
		select {
		case <-ready:
		default:
			db.commitQueue.Remove(entry)
			db.publication.Unlock()
			return ctx.Err()
		}
	}
	group := db.pendingSync
	err := db.syncError
	db.publication.Unlock()

	if w != nil && w.combined != nil {
		if w.combined.members[0] == w {
			db.commitSmallGroup(group, w.combined, err)
		}
		return w.waitCombined(timing)
	}
	// Cancellation before submission retires this slot without poisoning
	// independent writes. Once submitted we must await the actual result.
	if err == nil {
		err = ctx.Err()
	}
	submitted := err == nil
	if submitted {
		err = batch.Commit(pebble.Sync)
		if timing != nil {
			stats := batch.CommitStats()
			timing.Commit, timing.CommitWait = stats.TotalDuration, stats.CommitWaitDuration
		}
	}
	return db.finishCommit(group, state, submitted, err)
}

// Replication has its own coordinator and retains a separate LSN per
// transaction. This copy path is never used for replicated writes.
func (db *PebbleDB) commitSmallGroup(group *publicationGroup, c *smallGroup, err error) {
	b := db.handle.NewBatch()
	defer b.Close()
	if err == nil {
		for _, member := range c.members {
			if member.skipped = member.ctx.Err(); member.skipped != nil {
				continue
			}
			if err = b.Apply(member.batch, nil); err != nil {
				break
			}
		}
	}
	submitted := err == nil && b.Count() > 0
	if submitted {
		err = b.Commit(pebble.Sync)
		c.stats = b.CommitStats()
	}
	c.err = db.finishCommit(group, nil, submitted, err)
	close(c.done)
}

func (w *queuedCommit) waitCombined(timing *WriteTiming) error {
	c := w.combined
	<-c.done
	if w.skipped != nil {
		return w.skipped
	}
	if timing != nil {
		timing.Commit, timing.CommitWait = c.stats.TotalDuration, c.stats.CommitWaitDuration
	}
	return c.err
}
