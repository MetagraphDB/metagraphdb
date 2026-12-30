package storage

import (
	"container/list"
	"context"
	"encoding/binary"
	"errors"
	"sync"
	"time"
)

// A write view holds every lock until its batch has synced or been discarded.
// A point read locks even an absent key. Index writers protect the owner,
// the scanned range and the physical key (possibly a packed member block).
type lockKey struct {
	space     byte
	key       string
	namespace bool
	entity    uint64
}

type lockMode uint8

const (
	shared lockMode = 1 << iota
	exclusive
	scan
	intentWrite
)

func (m lockMode) conflicts(other lockMode) bool {
	switch m {
	case shared:
		return other&exclusive != 0
	case exclusive:
		return true
	case scan:
		return other&intentWrite != 0
	case intentWrite:
		return other&scan != 0
	}
	return true
}

type lockTable struct {
	mu      sync.Mutex
	holders map[lockKey]map[*writeTx]lockMode
	queues  map[lockKey]*list.List
}

type writeTx struct {
	ctx     context.Context
	table   *lockTable
	held    map[lockKey]lockMode
	done    chan struct{}
	waiting *lockWaiter // protected by table.mu
	abort   error
}

// A ConflictError means the current batch must be discarded. Callers with a
// replayable plan can wait for the other transaction after releasing all locks.
type ConflictError struct {
	done <-chan struct{}
}

func (e *ConflictError) Error() string { return "transaction lock cycle" }

func (e *ConflictError) Wait(ctx context.Context) error {
	select {
	case <-e.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (t *lockTable) begin(ctx context.Context) *writeTx {
	return &writeTx{ctx: ctx, table: t, held: make(map[lockKey]lockMode), done: make(chan struct{})}
}

func (tx *writeTx) release() { tx.releaseMeasured(nil) }

// At release the batch has a final outcome, acquire has returned and
// tx.waiting is nil. Only this goroutine can still access tx.held. Releasing
// in slices lets unrelated acquisitions make progress without changing FIFO
// order for any key. Waiters on unreleased keys still see the original owner.
func (tx *writeTx) releaseMeasured(timing *WriteTiming) {
	const releaseChunk = 256
	t := tx.table
	lock := func() {
		if timing == nil {
			t.mu.Lock()
			return
		}
		start := time.Now()
		t.mu.Lock()
		timing.ReleaseWait += time.Since(start)
	}
	lock()
	left := releaseChunk
	for k := range tx.held {
		if left == 0 {
			t.mu.Unlock()
			lock()
			left = releaseChunk
		}
		left--
		holders := t.holders[k]
		delete(holders, tx)
		if len(holders) == 0 {
			delete(t.holders, k)
		}
		if t.queues[k] != nil {
			t.wake(k)
		}
	}
	close(tx.done)
	t.mu.Unlock()
}

type lockWaiter struct {
	tx    *writeTx
	key   lockKey
	mode  lockMode
	ready chan struct{}
}

// All lockTable methods below run under mu. Respect earlier conflicting
// waiters as well as holders, including when upgrading a shared lock.
func (t *lockTable) blocked(k lockKey, tx *writeTx, mode lockMode) bool {
	for other, held := range t.holders[k] {
		if tx != other && mode.conflicts(held) {
			return true
		}
	}
	return false
}

func (t *lockTable) grant(k lockKey, tx *writeTx, mode lockMode) {
	if t.holders[k] == nil {
		t.holders[k] = make(map[*writeTx]lockMode)
	}
	tx.held[k] |= mode
	t.holders[k][tx] = tx.held[k]
}

// Walk both owner and queue dependencies. Enqueuing a waiter is the only
// operation that can add a dependency: a later incompatible arrival cannot
// pass this waiter. A handoff only replaces a queue edge by an owner edge.
func (t *lockTable) cycle(start *lockWaiter) *writeTx {
	seen := make(map[*writeTx]bool)
	var reachesStart func(*writeTx) bool
	reachesStart = func(tx *writeTx) bool {
		if tx == start.tx {
			return true
		}
		if tx.waiting == nil || seen[tx] {
			return false
		}
		seen[tx] = true
		return t.findDependency(tx.waiting, reachesStart) != nil
	}
	return t.findDependency(start, reachesStart)
}

func (t *lockTable) findDependency(w *lockWaiter, visit func(*writeTx) bool) *writeTx {
	for tx, held := range t.holders[w.key] {
		if tx != w.tx && w.mode.conflicts(held) && visit(tx) {
			return tx
		}
	}
	if q := t.queues[w.key]; q != nil {
		for e := q.Front(); e != nil; e = e.Next() {
			ahead := e.Value.(*lockWaiter)
			if ahead == w {
				break
			}
			if w.mode.conflicts(ahead.mode) && visit(ahead.tx) {
				return ahead.tx
			}
		}
	}
	return nil
}

// Hand off ownership before signaling. Compatible readers can advance
// together, but cannot starve an earlier writer.
func (t *lockTable) wake(k lockKey) {
	q := t.queues[k]
	var ahead lockMode
	for e := q.Front(); e != nil; {
		next := e.Next()
		w := e.Value.(*lockWaiter)
		if (ahead != 0 && w.mode.conflicts(ahead)) || t.blocked(k, w.tx, w.mode) {
			ahead |= w.mode
		} else {
			t.grant(k, w.tx, w.mode)
			q.Remove(e)
			w.tx.waiting = nil
			close(w.ready)
		}
		e = next
	}
	if q.Len() == 0 {
		delete(t.queues, k)
	}
}

func (tx *writeTx) acquire(k lockKey, mode lockMode) error {
	if tx.abort != nil {
		return tx.abort
	}
	if held := tx.held[k]; held&mode != 0 || (mode == shared && held&exclusive != 0) {
		return nil
	}
	t := tx.table
	t.mu.Lock()
	if err := tx.ctx.Err(); err != nil {
		t.mu.Unlock()
		return err
	}
	q := t.queues[k]
	if q == nil && !t.blocked(k, tx, mode) {
		t.grant(k, tx, mode)
		t.mu.Unlock()
		return nil
	}
	w := &lockWaiter{tx: tx, key: k, mode: mode, ready: make(chan struct{})}
	if blocker := t.cycle(w); blocker != nil {
		tx.abort = &ConflictError{done: blocker.done}
		t.mu.Unlock()
		return tx.abort
	}
	if q == nil {
		if t.queues == nil {
			t.queues = make(map[lockKey]*list.List)
		}
		q = list.New()
		t.queues[k] = q
	}
	tx.waiting = w
	entry := q.PushBack(w)
	t.mu.Unlock()
	select {
	case <-w.ready:
	case <-tx.ctx.Done():
		t.mu.Lock()
		if tx.waiting != nil {
			q.Remove(entry)
			tx.waiting = nil
			t.wake(k)
		}
		t.mu.Unlock()
	}
	return tx.ctx.Err()
}

func (s *PebbleStore) lock(key []byte, mode lockMode) error {
	tx := s.view.tx
	if tx == nil {
		return nil
	}
	if mode == exclusive || mode == scan {
		namespaceMode := intentWrite
		if mode == scan {
			namespaceMode = scan
		}
		err := tx.acquire(lockKey{space: s.space, namespace: true}, namespaceMode)
		if err != nil || mode == scan {
			return s.view.fail(err)
		}
	}
	switch s.space {
	case PebbleNodes, PebbleEdges, PebbleFragments, PebbleAttributes:
		// Both primary encodings must conflict with locks on the full GraphID
		// held by the planner, adjacency indexes and fragment memberships.
		if keys := s.entityKeys(); keys.enabled() {
			id, ok := keys.decode(key)
			if !ok {
				return s.view.fail(ErrInvalidRecordKey)
			}
			return s.view.fail(tx.acquire(lockKey{entity: id}, mode))
		}
		if len(key) == 8 {
			return s.view.fail(tx.acquire(lockKey{entity: binary.LittleEndian.Uint64(key)}, mode))
		}
	case PebbleEdgesFrom, PebbleEdgesTo, PebbleFragmentNodes, PebbleFragmentEdges, PebbleFragmentReverse:
		if len(key) >= 8 {
			owner := binary.BigEndian.Uint64(key)
			entity := lockKey{entity: owner}
			// An exclusive owner already excludes every other index user.
			if tx.held[entity]&exclusive != 0 {
				return nil
			}
			if err := tx.acquire(entity, shared); err != nil {
				return s.view.fail(err)
			}
			prefix := lockKey{space: s.space, entity: owner, namespace: true}
			if len(key) == 8 {
				return s.view.fail(tx.acquire(prefix, scan))
			}
			if mode == exclusive {
				if err := tx.acquire(prefix, intentWrite); err != nil {
					return s.view.fail(err)
				}
			}
		}
	}
	return s.view.fail(tx.acquire(lockKey{space: s.space, key: string(key)}, mode))
}

// LockForUpdate takes the write lock before reading a value that will be
// changed, avoiding competing shared-to-exclusive upgrades.
func (s *PebbleStore) LockForUpdate(key []byte) error {
	if s.view.tx == nil {
		return errors.New("update lock requires a write request")
	}
	if s.usesBlocks() && len(key) == 16 {
		block, _ := blockAddress(key)
		return s.lock(block[:], exclusive)
	}
	return s.lock(key, exclusive)
}

// DirectDB returns the database only for standalone operations. Repositories
// use it to wrap multi-record operations in one implicit transaction.
func (s *PebbleStore) DirectDB() *PebbleDB { return s.view.owner }

// LockEntity reserves the canonical GraphID before reading dependent records.
// It is held by the storage request, independently of command lifetimes.
func (v *PebbleView) LockEntity(id uint64, write bool) error {
	if v.tx == nil {
		return errors.New("entity lock requires a write request")
	}
	mode := shared
	if write {
		mode = exclusive
	}
	return v.fail(v.tx.acquire(lockKey{entity: id}, mode))
}
