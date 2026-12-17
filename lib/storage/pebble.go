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
	pendingSync    chan struct{}
	committing     int
	readersWaiting int
	commitQueue    list.List // chan struct{} for each writer waiting to publish
	syncError      error
}

// PebbleView belongs to one RPC and must not outlive it.
type PebbleView struct {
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
	if err := initializePebble(handle, diskMarker, clear); err != nil {
		handle.Close()
		return nil, err
	}
	db := newPebbleDB(handle, layout == "blocks")
	db.entityKeyMachineID = opts.EntityKeyMachineID
	if opts.AttributeRecordMaxBytes > 0 {
		db.attributeRecordLimit = opts.AttributeRecordMaxBytes
	}
	if opts.Replication.Role != "" {
		if err := db.openReplication(opts, marker); err != nil {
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
		db.publication.Unlock()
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
	defer tx.release()
	batch := db.handle.NewIndexedBatch()
	defer batch.Close()
	view := &PebbleView{tx: tx, reader: batch, batch: batch, blocks: db.blocks, entityKeyMachineID: db.entityKeyMachineID, attributeRecordLimit: db.attributeRecordLimit}
	timing, _ := ctx.Value(writeTimingKey{}).(*WriteTiming)
	var started time.Time
	if timing != nil {
		started = time.Now()
	}
	err := run(view)
	if timing != nil {
		timing.Execute += time.Since(started)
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
	if err := view.flushMemberBlocks(0, nil); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if r := db.replication; r != nil {
		started = time.Now()
		err = r.submit(ctx, batch)
		if timing != nil {
			timing.Commit = time.Since(started)
		}
		return err
	}
	err = db.commitSynced(ctx, batch, nil)
	if timing != nil {
		stats := batch.CommitStats()
		timing.Commit, timing.CommitWait = stats.TotalDuration, stats.CommitWaitDuration
	}
	return err
}

// Pebble makes writes visible before WAL sync. Readers already waiting at
// the barrier get to take their snapshots before we admit another group.
func (db *PebbleDB) syncedSnapshot(ctx context.Context) (*pebble.Snapshot, error) {
	db.publication.Lock()
	defer db.publication.Unlock()
	if db.closed.Load() {
		return nil, pebble.ErrClosed
	}
	if pending := db.pendingSync; pending != nil {
		db.readersWaiting++
		db.publication.Unlock()
		select {
		case <-pending:
		case <-ctx.Done():
		}
		db.publication.Lock()
		db.readersWaiting--
		defer db.startCommitGroup()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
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

// Caller holds publication. Let Pebble group the WAL syncs of independent
// batches already waiting, with no timer on the uncontended path.
const maxCommitGroup = 32

func (db *PebbleDB) startCommitGroup() {
	if db.pendingSync != nil || db.readersWaiting != 0 || db.commitQueue.Len() == 0 {
		return
	}
	db.pendingSync = make(chan struct{})
	db.committing = min(db.commitQueue.Len(), maxCommitGroup)
	for range db.committing {
		ready := db.commitQueue.Remove(db.commitQueue.Front()).(chan struct{})
		close(ready)
	}
}

func (db *PebbleDB) commitSynced(ctx context.Context, batch *pebble.Batch, state *replicaState) error {
	db.publication.Lock()
	if db.pendingSync == nil && db.readersWaiting == 0 {
		db.pendingSync = make(chan struct{})
		db.committing = 1
	} else {
		ready := make(chan struct{})
		entry := db.commitQueue.PushBack(ready)
		db.publication.Unlock()
		select {
		case <-ready:
		case <-ctx.Done():
		}
		db.publication.Lock()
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
		close(db.pendingSync)
		db.pendingSync = nil
		db.startCommitGroup()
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
	if valid {
		value, err := it.pebble.ValueAndErr()
		if err != nil {
			return nil, err
		}
		entry := &StoreEntry{key: it.pebble.Key()[1:], value: value}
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
