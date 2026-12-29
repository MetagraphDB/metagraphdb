package storage

import (
	"bytes"
	"container/list"
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cockroachdb/pebble"

	"metagraph-db/lib/config"
)

const (
	PebbleNodes byte = iota + 1
	PebbleEdges
	PebbleEdgesFrom
	PebbleEdgesTo
	PebbleFragments
	PebbleFragmentNodes
	PebbleFragmentEdges
	PebbleFragmentReverse
	PebbleAttributes
	PebbleMetadata
)

var layoutKey = []byte{0}

var (
	ErrKeyNotFound          = pebble.ErrNotFound
	ErrStopIteration        = errors.New("end of iteration")
	ErrAttributeRecordLimit = errors.New("attribute record exceeds byte limit")
)

const MAX_ATTRIBUTE_RECORD_BYTES = config.DefaultAttributeRecordBytes

type AttributeRecordSizeError struct{ Size, Limit int }

func (e *AttributeRecordSizeError) Error() string {
	return fmt.Sprintf("%s (record size %d, limit %d)", ErrAttributeRecordLimit, e.Size, e.Limit)
}

func (e *AttributeRecordSizeError) Unwrap() error { return ErrAttributeRecordLimit }

// PebbleDB owns a single WAL for the primary records, indexes, and counters.
type PebbleDB struct {
	indexedLayout        string
	handle               *pebble.DB
	replication          *Replication
	locks                lockTable
	active               sync.WaitGroup
	closeOnce            sync.Once
	closeErr             error
	closed               atomic.Bool
	blocks               bool
	entityKeyMachineID   uint8
	attributeRecordLimit int

	publication    sync.Mutex
	readTurn       *time.Timer
	readSlots      int
	pendingSync    chan struct{}
	committing     int
	readersWaiting int
	readQueue      map[*snapshotRequest]struct{}
	prepared       map[*snapshotRequest]struct{}
	commitQueue    list.List // *queuedCommit, FIFO
	syncError      error
}

// PebbleView belongs to one RPC and must not outlive it.
type PebbleView struct {
	unindexedMutation    bool
	installsIndex        bool
	tx                   *writeTx
	reader               pebble.Reader
	owner                *PebbleDB
	batch                *pebble.Batch
	blocks               bool
	entityKeyMachineID   uint8
	attributeRecordLimit int
	errMu                sync.Mutex
	err                  error
	checkWork            func() error
	memberBlocks         map[memberBlockKey][]byte
}

func OpenPebble(path, layout string, clear bool) (*PebbleDB, error) {
	return OpenPebbleWithCache(path, layout, clear, 0)
}

func OpenPebbleWithCache(path, layout string, clear bool, cacheMiB int) (*PebbleDB, error) {
	return OpenPebbleWithOptions(path, layout, clear, PebbleOptions{CacheMiB: cacheMiB})
}

type PebbleOptions struct {
	Replication             config.ReplicationConfig
	MachineID               int
	CacheMiB                int
	AttributeRecordMaxBytes int
	EntityKeyMachineID      uint8
}

func OpenPebbleWithOptions(path, layout string, clear bool, opts PebbleOptions) (*PebbleDB, error) {
	if layout != "keys" && layout != "blocks" {
		return nil, fmt.Errorf("invalid Pebble layout %q: use keys or blocks", layout)
	}
	if opts.EntityKeyMachineID == 255 {
		return nil, fmt.Errorf("invalid machine_id for Pebble entity_id keys: %d", opts.EntityKeyMachineID)
	}
	cacheMiB := opts.CacheMiB
	if cacheMiB < 0 || uint64(cacheMiB) > uint64(1<<63-1)>>20 {
		return nil, fmt.Errorf("invalid Pebble cache size: %d MiB", cacheMiB)
	}
	var options *pebble.Options
	if cacheMiB > 0 {
		cache := pebble.NewCache(int64(cacheMiB) << 20)
		defer cache.Unref()
		options = &pebble.Options{Cache: cache}
	}
	handle, err := pebble.Open(path, options)
	if err != nil {
		return nil, err
	}
	marker := layout
	if opts.EntityKeyMachineID != 0 {
		marker = fmt.Sprintf("%s/entity-id-v1/machine-%d", layout, opts.EntityKeyMachineID)
	}
	diskMarker, err := checkReplicationMode(handle, opts, marker, clear)
	if err != nil {
		return nil, errors.Join(err, handle.Close())
	}
	// A database with active derived indexes must reject writers that
	// predate index maintenance, including after promotion.
	indexed := false
	if raw, closer, e := handle.Get(layoutKey); e == nil {
		indexed = string(raw) == diskMarker+indexLayoutSuffix
		if e = closer.Close(); e != nil {
			return nil, errors.Join(e, handle.Close())
		}
	} else if !errors.Is(e, pebble.ErrNotFound) {
		return nil, errors.Join(e, handle.Close())
	}
	if indexed {
		diskMarker += indexLayoutSuffix
	}
	if err := initializePebble(handle, diskMarker, clear); err != nil {
		handle.Close()
		return nil, err
	}
	db := newPebbleDB(handle, layout == "blocks")
	db.indexedLayout = marker + indexLayoutSuffix
	db.entityKeyMachineID = opts.EntityKeyMachineID
	if opts.AttributeRecordMaxBytes > 0 {
		db.attributeRecordLimit = opts.AttributeRecordMaxBytes
	}
	if opts.Replication.Role != "" {
		if err := db.openReplication(opts, marker, indexed); err != nil {
			return nil, errors.Join(err, handle.Close())
		}
	}
	return db, nil
}

func newPebbleDB(handle *pebble.DB, blocks bool) *PebbleDB {
	return &PebbleDB{handle: handle, attributeRecordLimit: MAX_ATTRIBUTE_RECORD_BYTES, blocks: blocks, locks: lockTable{holders: make(map[lockKey]map[*writeTx]lockMode)}}
}

func initializePebble(db *pebble.DB, layout string, clear bool) error {
	existing, closer, err := db.Get(layoutKey)
	switch {
	case err == nil:
		found := string(existing)
		closer.Close()
		if found != layout {
			return fmt.Errorf("Pebble directory uses layout %q, requested %q", found, layout)
		}
	case errors.Is(err, pebble.ErrNotFound):
		it, err := db.NewIter(nil)
		if err != nil {
			return err
		}
		present := it.First()
		if err := it.Close(); err != nil {
			return err
		}
		if present {
			return errors.New("Pebble directory has records without a layout marker")
		}
	default:
		return err
	}

	batch := db.NewBatch()
	defer batch.Close()
	if clear {
		if err := batch.DeleteRange([]byte{PebbleNodes}, []byte{PebbleMetadata + 1}, nil); err != nil {
			return err
		}
	}
	if err := batch.Set(layoutKey, []byte(layout), nil); err != nil {
		return err
	}
	return batch.Commit(pebble.Sync)
}

func (db *PebbleDB) Close() error {
	db.closeOnce.Do(func() {
		db.publication.Lock()
		db.closed.Store(true)
		if db.readTurn != nil {
			db.finishReadTurnLocked()
		}
		// A goroutine which was handed a snapshot need not have resumed.
		// Only unclaimed snapshots still belong to the database.
		unclaimed := db.prepared
		db.prepared = nil
		db.publication.Unlock()
		for q := range unclaimed {
			q.snap.Close()
			db.active.Done()
		}
		if r := db.replication; r != nil {
			r.mu.Lock()
			close(r.changed)
			r.changed = make(chan struct{})
			r.mu.Unlock()
		}
		db.active.Wait()
		if r := db.replication; r != nil && r.writes != nil {
			close(r.writes)
			<-r.stopped
		}
		db.closeErr = db.handle.Close()
	})
	return db.closeErr
}

// WithView gives readers a durable snapshot and writers a private indexed
// batch. Writers publish in bounded groups. Callbacks are never replayed here.
func (db *PebbleDB) WithView(ctx context.Context, write bool, run func(*PebbleView) error) error {
	if write && db.replication != nil && db.replication.role == config.Slave {
		return ErrReadOnlyReplica
	}
	if !write {
		snapshot, err := db.syncedSnapshot(ctx)
		if err != nil {
			return err
		}
		defer db.active.Done()
		defer snapshot.Close()
		view := &PebbleView{reader: snapshot, blocks: db.blocks, entityKeyMachineID: db.entityKeyMachineID, attributeRecordLimit: db.attributeRecordLimit}
		if err := run(view); err != nil {
			return err
		}
		return view.err
	}

	timing, _ := ctx.Value(writeTimingKey{}).(*WriteTiming)
	if timing != nil {
		start := time.Now()
		timing.Attempts++
		defer func() { timing.StorageTotal += time.Since(start) }()
	}
	db.publication.Lock()
	if db.closed.Load() {
		db.publication.Unlock()
		return pebble.ErrClosed
	}
	if err := db.syncError; err != nil {
		db.publication.Unlock()
		return err
	}
	db.active.Add(1)
	db.publication.Unlock()
	defer db.active.Done()

	if err := ctx.Err(); err != nil {
		return err
	}
	tx := db.locks.begin(ctx)
	if timing == nil {
		defer tx.release()
	} else {
		defer func() {
			start := time.Now()
			tx.releaseMeasured(timing)
			timing.Release += time.Since(start)
		}()
	}
	batch := db.handle.NewIndexedBatch()
	defer batch.Close()
	view := &PebbleView{tx: tx, reader: batch, batch: batch, blocks: db.blocks, entityKeyMachineID: db.entityKeyMachineID, attributeRecordLimit: db.attributeRecordLimit}
	var started time.Time
	if timing != nil {
		started = time.Now()
	}
	err := run(view)
	if timing != nil {
		now := time.Now()
		timing.Execute += now.Sub(started)
		started = now
		defer func() {
			if !started.IsZero() {
				timing.Finalize += time.Since(started)
			}
		}()
	}
	if tx.abort != nil {
		return tx.abort
	}
	// Some repository methods project storage errors to a boolean. A guarded
	// write must retain the underlying budget, cancellation or storage error.
	if view.checkWork != nil && view.err != nil {
		if err == nil {
			return view.err
		}
		if errors.Is(err, view.err) {
			return err
		}
		return errors.Join(view.err, err)
	}
	if err != nil {
		return err
	}
	if view.err != nil {
		return view.err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := view.invalidatePropertyIndexes(); err != nil {
		return err
	}
	if err := view.flushMemberBlocks(0, nil); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if timing != nil {
		now := time.Now()
		timing.Finalize += now.Sub(started)
		started = time.Time{}
		defer func() { timing.Publication += time.Since(now) }()
	}
	if r := db.replication; r != nil {
		submitted := time.Now()
		err = r.submit(ctx, batch, view.installsIndex)
		if timing != nil {
			timing.Commit = time.Since(submitted)
		}
		return err
	}
	if view.installsIndex {
		if err := batch.Set(layoutKey, []byte(db.indexedLayout), nil); err != nil {
			return err
		}
	}
	err = db.commitSynced(ctx, batch, nil)
	if timing != nil {
		stats := batch.CommitStats()
		timing.Commit, timing.CommitWait = stats.TotalDuration, stats.CommitWaitDuration
	}
	return err
}

// A waiting reader receives a pinned snapshot at the next durable boundary.
// publication protects both maps. Only the owner that removed a request from
// prepared may use or close its snapshot.
type snapshotRequest struct {
	snap *pebble.Snapshot
	err  error
}

func (db *PebbleDB) openSnapshotLocked() (*pebble.Snapshot, error) {
	if db.closed.Load() {
		return nil, pebble.ErrClosed
	}
	if db.syncError != nil {
		return nil, db.syncError
	}
	if r := db.replication; r != nil && !r.state.Load().Ready {
		return nil, ErrReplicaLoading
	}
	db.active.Add(1)
	return db.handle.NewSnapshot(), nil
}

func (db *PebbleDB) assignSnapshotsLocked() {
	for q := range db.readQueue {
		q.snap, q.err = db.openSnapshotLocked()
		if q.snap != nil {
			if db.prepared == nil {
				db.prepared = make(map[*snapshotRequest]struct{})
			}
			db.prepared[q] = struct{}{}
		}
		delete(db.readQueue, q)
	}
	db.readersWaiting = 0
}

// claimSnapshot also handles cancellation before or after a handoff. On
// database shutdown Close takes ownership of all still-prepared snapshots.
func (db *PebbleDB) claimSnapshot(q *snapshotRequest) (*pebble.Snapshot, error) {
	db.publication.Lock()
	defer db.publication.Unlock()
	if _, ok := db.readQueue[q]; ok {
		delete(db.readQueue, q)
		db.readersWaiting--
	}
	if _, ok := db.prepared[q]; ok {
		delete(db.prepared, q)
		return q.snap, nil
	}
	if q.err != nil {
		return nil, q.err
	}
	return nil, pebble.ErrClosed
}

func (db *PebbleDB) syncedSnapshot(ctx context.Context) (*pebble.Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	db.publication.Lock()
	pending := db.pendingSync
	if pending == nil || db.closed.Load() {
		snap, err := db.openSnapshotLocked()
		if db.readTurn != nil {
			db.readSlots--
			if db.readSlots == 0 {
				db.finishReadTurnLocked()
			}
		}
		db.publication.Unlock()
		return snap, err
	}
	q := new(snapshotRequest)
	if db.readQueue == nil {
		db.readQueue = make(map[*snapshotRequest]struct{})
	}
	db.readQueue[q] = struct{}{}
	db.readersWaiting++
	db.publication.Unlock()
	// A caller can be descheduled after registration, including after
	// cancellation. In that case do not pin an old version indefinitely.
	stop := context.AfterFunc(ctx, func() {
		if snap, _ := db.claimSnapshot(q); snap != nil {
			snap.Close()
			db.active.Done()
		}
	})
	select {
	case <-pending:
	case <-ctx.Done():
	}
	stop()
	snap, err := db.claimSnapshot(q)
	if canceled := ctx.Err(); canceled != nil {
		if snap != nil {
			snap.Close()
			db.active.Done()
		}
		return nil, canceled
	}
	return snap, err
}

type queuedCommit struct {
	ready chan struct{}
	size  int
}

// Admit a FIFO prefix with both count and byte bounds. An oversized first
// batch proceeds alone. Do not delay an uncontended write for batching.
const maxCommitGroup = 32

func (db *PebbleDB) startCommitGroup() {
	if db.pendingSync != nil || db.commitQueue.Len() == 0 {
		return
	}
	db.pendingSync = make(chan struct{})
	remaining := maxGroupBytes
	for db.committing < maxCommitGroup && db.commitQueue.Len() != 0 {
		front := db.commitQueue.Front()
		w := front.Value.(*queuedCommit)
		if db.committing > 0 && w.size > remaining {
			break
		}
		db.commitQueue.Remove(front)
		remaining -= w.size
		db.committing++
		close(w.ready)
	}
}

// Continuous writers otherwise allow a short reader only one snapshot per
// WAL sync. Under contention let a bounded number of additional reads use
// this durable boundary. No writer can enter Pebble during this interval.
// Never wait for a specific reader to run, or delay an uncontended write.
func (db *PebbleDB) nextGroupLocked(readers int) {
	if readers < 4 || db.commitQueue.Len() == 0 || db.syncError != nil || db.closed.Load() {
		db.startCommitGroup()
		return
	}
	db.readSlots = min(readers, 16) * 16
	var turn *time.Timer
	turn = time.AfterFunc(2*time.Millisecond, func() {
		db.publication.Lock()
		defer db.publication.Unlock()
		// A stopped callback may already be waiting for publication.
		if db.readTurn == turn {
			db.finishReadTurnLocked()
		}
	})
	db.readTurn = turn
}

func (db *PebbleDB) finishReadTurnLocked() {
	db.readTurn.Stop()
	db.readTurn = nil
	db.startCommitGroup()
}

func (db *PebbleDB) commitSynced(ctx context.Context, batch *pebble.Batch, state *replicaState) error {
	db.publication.Lock()
	if db.pendingSync == nil && db.readTurn == nil {
		db.pendingSync = make(chan struct{})
		db.committing = 1
	} else {
		ready := make(chan struct{})
		entry := db.commitQueue.PushBack(&queuedCommit{ready: ready, size: batch.Len()})
		timing, _ := ctx.Value(writeTimingKey{}).(*WriteTiming)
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
			if db.readTurn != nil && db.commitQueue.Len() == 0 {
				db.finishReadTurnLocked()
			}
			db.publication.Unlock()
			return ctx.Err()
		}
	}
	err := db.syncError
	db.publication.Unlock()

	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		// Once submitted, wait for the actual outcome even if ctx expires.
		err = batch.Commit(pebble.Sync)
		db.publication.Lock()
		if err != nil && db.syncError == nil {
			db.syncError = err
		}
	} else {
		db.publication.Lock()
	}
	// Keep the durable cursor and graph visible at the same barrier.
	// A snapshot must never advertise a position ahead of the master's cursor.
	if err == nil && state != nil {
		db.replication.publish(*state)
	}
	db.committing--
	if db.committing == 0 {
		n := db.readersWaiting
		db.assignSnapshotsLocked()
		close(db.pendingSync)
		db.pendingSync = nil
		db.nextGroupLocked(n)
	}
	db.publication.Unlock()
	return err
}

func (s *PebbleStore) physicalKey(key []byte) []byte {
	full := make([]byte, len(key)+1)
	full[0] = s.space
	copy(full[1:], key)
	return full
}

func (s *PebbleStore) pebbleGet(key []byte) ([]byte, error) {
	if err := s.view.useWork(); err != nil {
		return nil, err
	}
	if s.view.owner != nil && s.view.owner.closed.Load() {
		return nil, pebble.ErrClosed
	}
	if err := s.lock(key, shared); err != nil {
		return nil, err
	}
	value, closer, err := s.view.reader.Get(s.physicalKey(key))
	if err != nil {
		if errors.Is(err, pebble.ErrNotFound) {
			return nil, ErrKeyNotFound
		}
		return nil, s.view.fail(err)
	}
	owned := bytes.Clone(value)
	return owned, s.view.fail(closer.Close())
}

func (s *PebbleStore) pebblePut(key, value []byte) error {
	if err := s.view.useWork(); err != nil {
		return err
	}
	if s.view.batch == nil {
		return s.view.fail(errors.New("write outside Pebble write request"))
	}
	if err := s.lock(key, exclusive); err != nil {
		return err
	}
	if s.view.tx != nil && (s.space == PebbleAttributes || s.space == PebbleNodes || s.space == PebbleEdges) {
		s.view.unindexedMutation = true
	}
	return s.view.fail(s.view.batch.Set(s.physicalKey(key), value, nil))
}

func (s *PebbleStore) pebbleDelete(key []byte) error {
	if err := s.view.useWork(); err != nil {
		return err
	}
	if s.view.batch == nil {
		return s.view.fail(errors.New("delete outside Pebble write request"))
	}
	if err := s.lock(key, exclusive); err != nil {
		return err
	}
	if s.view.tx != nil && (s.space == PebbleAttributes || s.space == PebbleNodes || s.space == PebbleEdges) {
		s.view.unindexedMutation = true
	}
	return s.view.fail(s.view.batch.Delete(s.physicalKey(key), nil))
}

func (v *PebbleView) fail(err error) error {
	if err != nil && v.owner == nil {
		v.errMu.Lock()
		defer v.errMu.Unlock()
		if v.err == nil {
			v.err = err
		}
	}
	return err
}

// GuardWork meters the storage operations of the current write.
func (v *PebbleView) GuardWork(check func() error) {
	v.checkWork = check
}

func (v *PebbleView) useWork() error {
	if v.checkWork == nil {
		return nil
	}
	return v.fail(v.checkWork())
}

func nextPrefix(prefix []byte) []byte {
	next := bytes.Clone(prefix)
	for i := len(next) - 1; i >= 0; i-- {
		if next[i] != 255 {
			next[i]++
			return next[:i+1]
		}
	}
	return nil
}

// A standalone iterator keeps the snapshot and database alive until Close.
type viewIterator struct {
	*pebble.Iterator
	db       *PebbleDB
	snapshot *pebble.Snapshot
}

func (it *viewIterator) Close() error {
	err := it.Iterator.Close()
	if it.db != nil {
		err = errors.Join(err, it.snapshot.Close())
		it.db.active.Done()
	}
	return err
}

func (s *PebbleStore) pebbleIter(prefix []byte) (*viewIterator, error) {
	mode := scan
	if len(prefix) == 8 {
		mode = shared
	}
	if err := s.lock(prefix, mode); err != nil {
		return nil, err
	}
	if len(s.view.memberBlocks) != 0 && s.usesBlocks() {
		// An indexed batch iterator sees the batch as of its creation.
		if err := s.view.flushMemberBlocks(s.space, prefix); err != nil {
			return nil, err
		}
	}
	lower := s.physicalKey(prefix)
	opts := &pebble.IterOptions{LowerBound: lower, UpperBound: nextPrefix(lower)}
	reader := s.view.reader
	it := &viewIterator{db: s.DirectDB()}
	if it.db != nil {
		snapshot, err := it.db.syncedSnapshot(context.Background())
		if err != nil {
			return nil, err
		}
		it.snapshot = snapshot
		reader = snapshot
	}
	iter, err := reader.NewIter(opts)
	if err != nil {
		if it.db != nil {
			it.snapshot.Close()
			it.db.active.Done()
		}
		return nil, s.view.fail(err)
	}
	it.Iterator = iter
	return it, nil
}

type StoreEntry struct {
	key   []byte
	value []byte
	id    uint64
}

func (e *StoreEntry) Key() []byte {
	if e.id != 0 {
		return recordKey(e.id)
	}
	return e.key
}

func (e *StoreEntry) RecordID() (uint64, bool) {
	if e.id != 0 {
		return e.id, true
	}
	if len(e.key) != 8 {
		return 0, false
	}
	return RecordID(e.key), true
}

func (e *StoreEntry) Value() []byte { return e.value }

// StoreIterator exposes logical keys without backend namespace bytes.
type StoreIterator struct {
	pebble     *viewIterator
	err        error
	first      bool
	space      byte
	entityKeys entityKeys
}

func (it *StoreIterator) Next() (*StoreEntry, error) {
	if it.err != nil {
		return nil, it.err
	}
	if it.first {
		it.first = false
		return it.pebbleEntry(it.pebble.First())
	}
	return it.pebbleEntry(it.pebble.Next())
}

func (it *StoreIterator) SeekPrefix(prefix []byte) (*StoreEntry, error) {
	if it.err != nil {
		return nil, it.err
	}
	it.first = false
	entry, err := it.pebbleEntry(it.pebble.SeekGE(append([]byte{it.space}, prefix...)))
	if err == nil && !bytes.HasPrefix(entry.key, prefix) {
		return nil, ErrStopIteration
	}
	return entry, err
}

func (it *StoreIterator) pebbleEntry(valid bool) (*StoreEntry, error) {
	return it.entryInto(new(StoreEntry), valid)
}

func (it *StoreIterator) entryInto(entry *StoreEntry, valid bool) (*StoreEntry, error) {
	if valid {
		value, err := it.pebble.ValueAndErr()
		if err != nil {
			return nil, err
		}
		*entry = StoreEntry{key: it.pebble.Key()[1:], value: value}
		if it.entityKeys.enabled() {
			id, ok := it.entityKeys.decode(entry.key)
			if !ok {
				return nil, ErrInvalidRecordKey
			}
			entry.id = id
		}
		return entry, nil
	}
	if err := it.pebble.Error(); err != nil {
		return nil, err
	}
	return nil, ErrStopIteration
}

func (it *StoreIterator) Close() error {
	if it.pebble != nil {
		return it.pebble.Close()
	}
	return it.err
}

// DirectView supports standalone repository calls. Each mutation is committed
// synchronously. Use WithView to group multiple mutations or read a snapshot.
func (db *PebbleDB) DirectView() *PebbleView {
	return &PebbleView{reader: db.handle, blocks: db.blocks, entityKeyMachineID: db.entityKeyMachineID, attributeRecordLimit: db.attributeRecordLimit, owner: db}
}

func (v *PebbleView) IsDirect() bool { return v.owner != nil }
