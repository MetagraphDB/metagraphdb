package storage

import (
	"context"
	"errors"
	"math"
	"sync/atomic"
	"time"

	"github.com/cockroachdb/pebble"
)

const (
	maxGroupBytes       = 8 << 20
	maxTransactionBytes = 128 << 20
)

type pendingWrite struct {
	installsIndex    bool
	ctx              context.Context
	batch            *pebble.Batch
	done             chan error
	size             int
	claimed          atomic.Bool
	queued, admitted time.Time
}

// The caller retains its transaction locks and owns the batch until done.
// Cancellation after admission must wait for the definitive commit result.
func (r *Replication) submit(ctx context.Context, b *pebble.Batch, installsIndex bool) error {
	if b.Count() == 0 {
		return ctx.Err()
	}
	if b.Len() > maxTransactionBytes {
		return ErrReplicationSize
	}
	w := &pendingWrite{installsIndex: installsIndex, ctx: ctx, batch: b, done: make(chan error, 1), size: b.Len()}
	if timing, _ := ctx.Value(writeTimingKey{}).(*WriteTiming); timing != nil {
		w.queued = time.Now()
		defer func() {
			end := w.admitted
			if end.IsZero() {
				end = time.Now()
			}
			timing.AdmissionWait += end.Sub(w.queued)
		}()
	}
	select {
	case r.writes <- w:
		select {
		case err := <-w.done:
			return err
		case <-ctx.Done():
			// If the coordinator has not taken ownership the caller can safely
			// close its batch and release locks even during a stalled WAL sync.
			if w.claimed.CompareAndSwap(false, true) {
				return ctx.Err()
			}
			return <-w.done
		}
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Only publication is ordered. No network operation or replica acknowledgement
// is ever on this path. Drain waiters without adding a batching delay.
func (r *Replication) commitLoop() {
	defer close(r.stopped)
	var next *pendingWrite
	for {
		if next == nil {
			next = <-r.writes
		}
		if next == nil {
			return
		}
		group := make([]*pendingWrite, 0, maxCommitGroup)
		size := 0
	collect:
		for next != nil {
			if size != 0 && size+next.size > maxGroupBytes {
				break
			}
			group = append(group, next)
			size += next.size
			next = nil
			if len(group) == maxCommitGroup || size >= maxGroupBytes {
				break
			}
			select {
			case next = <-r.writes:
			default:
				break collect
			}
		}
		active := group[:0]
		for _, w := range group {
			if !w.claimed.CompareAndSwap(false, true) {
				continue
			}
			if !w.queued.IsZero() {
				w.admitted = time.Now()
			}
			if err := w.ctx.Err(); err != nil {
				w.done <- err
			} else {
				active = append(active, w)
			}
		}
		if len(active) == 0 {
			continue
		}
		err := r.commitGroup(active)
		for _, w := range active {
			w.done <- err
		}
	}
}

func (r *Replication) commitGroup(group []*pendingWrite) error {
	b := r.db.handle.NewBatch()
	defer b.Close()
	s := *r.state.Load()
	for _, w := range group {
		if s.LSN == math.MaxUint64 {
			return errors.New("replication LSN exhausted")
		}
		payload, err := r.encodeBatch(w.batch)
		if err != nil {
			return err
		}
		if err := b.Apply(w.batch, nil); err != nil {
			return err
		}
		if w.installsIndex && !s.Indexed {
			if err := b.Set(layoutKey, []byte(r.db.indexedLayout), nil); err != nil {
				return err
			}
			s.Indexed = true
		}
		s.LSN++
		s.Bytes += int64(len(payload))
		if err := b.Set(logKey(s.LSN), payload, nil); err != nil {
			return err
		}
	}
	// Keep at least the current group, even when a single transaction exceeds
	// the retention target. The range tombstone and floor advance together.
	first := s.First
	for s.Bytes > r.retention && s.First <= s.LSN-uint64(len(group)) {
		old, c, err := r.db.handle.Get(logKey(s.First))
		if err != nil {
			return err
		}
		s.Bytes -= int64(len(old))
		if err := c.Close(); err != nil {
			return err
		}
		s.First++
	}
	if s.First > first {
		if err := b.DeleteRange(logKey(first), logKey(s.First), nil); err != nil {
			return err
		}
	}
	if err := s.save(b); err != nil {
		return err
	}
	return r.db.commitSynced(context.Background(), b, &s)
}
