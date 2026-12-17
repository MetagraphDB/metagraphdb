package repositories

import (
	"context"
	"errors"
	"sync"
	"time"

	dbctx "metagraph-db/lib/db/context"
	"metagraph-db/lib/db/graphid"

	log "github.com/sirupsen/logrus"
)

// ErrLockPreempted is returned when a transaction is wounded (preempted) by an older transaction.
var ErrLockPreempted = errors.New("transaction preempted by older transaction (wound-wait)")

// DefaultLockTimeout is the maximum time a transaction will wait for a lock before giving up.
const DefaultLockTimeout = 30 * time.Second

// lockEntry holds the state of a per-entity lock: an optional exclusive owner,
// a set of shared readers, and a notification channel for waiters.
type lockEntry struct {
	wxTxId  string              // exclusive owner ("" if none)
	readers map[string]struct{} // txIds holding shared locks
	waitCh  chan struct{}       // closed when lock state changes
}

// transactionLockState хранит отмену для всех блокировок одной транзакции.
type transactionLockState struct {
	held    int
	active  int
	wounded bool
	abortCh chan struct{}
}

// LockManager provides per-entity read/write locking for transaction isolation.
// Uses Wound-Wait deadlock prevention: older transactions preempt (wound) younger ones,
// younger transactions wait for older ones.
// Transaction ordering is determined by lexicographic comparison of txId strings
// (txIds are hex-encoded big-endian [timestamp_ms | machine_id | seq]).
type LockManager struct {
	mu           sync.Mutex
	locks        map[graphid.GraphID]*lockEntry
	enableLocks  bool
	transactions map[string]*transactionLockState
}

func NewLockManager(enableLocks bool) *LockManager {
	return &LockManager{
		locks:        make(map[graphid.GraphID]*lockEntry),
		enableLocks:  enableLocks,
		transactions: make(map[string]*transactionLockState),
	}
}

func (l *LockManager) getTxId(ctx context.Context) (string, bool) {
	if !l.enableLocks {
		return "", false
	}
	txId := ctx.Value(dbctx.TxIdKey).(string)
	if txId == "" {
		return "", false
	}
	return txId, true
}

// isOlder returns true if txA is older (higher priority) than txB.
// Since txIds are hex-encoded big-endian (timestamp, machine, seq),
// lexicographic comparison gives correct ordering: smaller string = older.
func isOlder(txA, txB string) bool {
	return txA < txB
}

// beginLock сохраняет состояние отмены, пока есть блокировки или ожидания.
func (l *LockManager) beginLock(txId string) *transactionLockState {
	l.mu.Lock()
	defer l.mu.Unlock()
	state := l.transactions[txId]
	if state == nil {
		state = &transactionLockState{abortCh: make(chan struct{})}
		l.transactions[txId] = state
	}
	state.active++
	return state
}

func (l *LockManager) endLock(txId string, state *transactionLockState) {
	l.mu.Lock()
	defer l.mu.Unlock()
	state.active--
	if state.active == 0 && state.held == 0 {
		delete(l.transactions, txId)
	}
}

// woundTx отменяет всю транзакцию, включая ожидания других объектов.
// Владелец сохраняет блокировки до возврата команды и явного освобождения.
// Вызывается при удерживаемом l.mu.
func (l *LockManager) woundTx(txId string) bool {
	state := l.transactions[txId]
	if state == nil || state.wounded {
		return false
	}
	state.wounded = true
	close(state.abortCh)
	return true
}

// RLock acquires a shared (read) lock for id on behalf of the transaction in ctx.
// Returns ErrLockPreempted if this transaction was wounded by an older transaction.
// Returns context error if the context deadline/timeout is exceeded.
func (l *LockManager) RLock(id graphid.GraphID, ctx context.Context) error {
	if id.Undefined() {
		return nil
	}
	txId, ok := l.getTxId(ctx)
	if !ok {
		return nil
	}

	log.WithField("txId", txId).Tracef("RLocking %v", id.Text())
	ctx, cancel := context.WithTimeout(ctx, DefaultLockTimeout)
	defer cancel()
	state := l.beginLock(txId)
	defer l.endLock(txId, state)

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		l.mu.Lock()
		if state.wounded {
			l.mu.Unlock()
			return ErrLockPreempted
		}
		entry, exists := l.locks[id]

		if !exists {
			// No lock held — create entry with this reader.
			l.locks[id] = &lockEntry{
				readers: map[string]struct{}{txId: {}},
				waitCh:  make(chan struct{}),
			}
			state.held++
			l.mu.Unlock()
			return nil
		}

		// Reentrant: already hold read or write lock.
		if _, isReader := entry.readers[txId]; isReader {
			l.mu.Unlock()
			return nil
		}
		if entry.wxTxId == txId {
			l.mu.Unlock()
			return nil
		}

		if entry.wxTxId == "" {
			// No exclusive owner — join as reader.
			entry.readers[txId] = struct{}{}
			state.held++
			l.mu.Unlock()
			return nil
		}

		// Exclusive lock held by another tx.
		if isOlder(txId, entry.wxTxId) && !l.transactions[entry.wxTxId].wounded {
			// I'm older → wound the younger holder.
			log.WithField("txId", txId).Tracef("RLock %v: wounding younger writer %v", id.Text(), entry.wxTxId)
			l.woundTx(entry.wxTxId)
			// Wake waiters so wounded tx can detect it.
			oldCh := entry.waitCh
			entry.waitCh = make(chan struct{})
			l.mu.Unlock()
			close(oldCh)
			continue
		}

		// I'm younger → wait for older holder (with timeout).
		log.WithField("txId", txId).Tracef("RLock %v blocked by older writer %v, waiting", id.Text(), entry.wxTxId)
		waitCh := entry.waitCh
		l.mu.Unlock()

		select {
		case <-waitCh:
			// Lock state changed — retry.
		case <-state.abortCh:
			return ErrLockPreempted
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(DefaultLockTimeout):
			return context.DeadlineExceeded
		}
	}
}

// WLock acquires an exclusive (write) lock for id on behalf of the transaction in ctx.
// Returns ErrLockPreempted if this transaction was wounded by an older transaction.
// Returns context error if the context deadline/timeout is exceeded.
func (l *LockManager) WLock(id graphid.GraphID, ctx context.Context) error {
	if id.Undefined() {
		return nil
	}
	txId, ok := l.getTxId(ctx)
	if !ok {
		return nil
	}

	log.WithField("txId", txId).Tracef("WLocking %v", id.Text())
	ctx, cancel := context.WithTimeout(ctx, DefaultLockTimeout)
	defer cancel()
	state := l.beginLock(txId)
	defer l.endLock(txId, state)

	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		l.mu.Lock()
		if state.wounded {
			l.mu.Unlock()
			return ErrLockPreempted
		}
		entry, exists := l.locks[id]

		if !exists {
			// No lock held — acquire exclusive.
			l.locks[id] = &lockEntry{
				wxTxId:  txId,
				readers: make(map[string]struct{}),
				waitCh:  make(chan struct{}),
			}
			state.held++
			l.mu.Unlock()
			return nil
		}

		// Reentrant: already hold exclusive.
		if entry.wxTxId == txId {
			l.mu.Unlock()
			return nil
		}

		// Upgrade: sole reader → exclusive (safe, no deadlock possible).
		if _, isReader := entry.readers[txId]; isReader && len(entry.readers) == 1 && entry.wxTxId == "" {
			delete(entry.readers, txId)
			entry.wxTxId = txId
			l.mu.Unlock()
			return nil
		}

		// Wound-Wait: if I'm older than any holder, wound them.
		wounded := false

		if entry.wxTxId != "" && isOlder(txId, entry.wxTxId) {
			log.WithField("txId", txId).Tracef("WLock %v: wounding younger writer %v", id.Text(), entry.wxTxId)
			wounded = l.woundTx(entry.wxTxId) || wounded
		}

		for readerTxId := range entry.readers {
			if readerTxId == txId {
				continue
			}
			if isOlder(txId, readerTxId) {
				log.WithField("txId", txId).Tracef("WLock %v: wounding younger reader %v", id.Text(), readerTxId)
				wounded = l.woundTx(readerTxId) || wounded
			}
		}

		if wounded {
			// Wake everyone so wounded txs can detect.
			oldCh := entry.waitCh
			entry.waitCh = make(chan struct{})
			l.mu.Unlock()
			close(oldCh)
			continue
		}

		// I'm younger than all holders → wait.
		if entry.wxTxId != "" {
			log.WithField("txId", txId).Tracef("WLock %v blocked by older writer %v, waiting", id.Text(), entry.wxTxId)
		} else {
			log.WithField("txId", txId).Tracef("WLock %v blocked by %d older readers, waiting", id.Text(), len(entry.readers))
		}
		waitCh := entry.waitCh
		l.mu.Unlock()

		select {
		case <-waitCh:
			// Lock state changed — retry.
		case <-state.abortCh:
			return ErrLockPreempted
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(DefaultLockTimeout):
			return context.DeadlineExceeded
		}
	}
}

// Lock acquires an exclusive lock. Alias for WLock (backward compatibility).
func (l *LockManager) Lock(id graphid.GraphID, ctx context.Context) error {
	return l.WLock(id, ctx)
}

// IsLocked reports whether id is currently locked by any transaction.
func (l *LockManager) IsLocked(id graphid.GraphID, ctx context.Context) bool {
	l.mu.Lock()
	_, locked := l.locks[id]
	l.mu.Unlock()
	return locked
}

// Unlock releases the lock held by the calling transaction for id.
// Automatically detects whether to release a read or write lock.
func (l *LockManager) Unlock(id graphid.GraphID, ctx context.Context) {
	if !l.enableLocks {
		return
	}
	if id.Undefined() {
		log.WithField("txId", ctx.Value(dbctx.TxIdKey)).Trace("Undefined id tries to be unlocked")
		return
	}

	txId := ctx.Value(dbctx.TxIdKey).(string)
	log.WithField("txId", txId).Tracef("Unlocking %v", id.Text())

	l.mu.Lock()
	entry, exists := l.locks[id]
	if !exists {
		l.mu.Unlock()
		log.Trace("No entry to unlock")
		return
	}

	released := false
	if entry.wxTxId == txId {
		entry.wxTxId = ""
		released = true
	} else if _, held := entry.readers[txId]; held {
		delete(entry.readers, txId)
		released = true
	}
	if released {
		state := l.transactions[txId]
		state.held--
		if state.held == 0 && state.active == 0 {
			delete(l.transactions, txId)
		}
	}

	// Clean up if fully released.
	if entry.wxTxId == "" && len(entry.readers) == 0 {
		delete(l.locks, id)
	}

	// Wake all waiters by closing old channel and replacing with new one.
	oldCh := entry.waitCh
	entry.waitCh = make(chan struct{})
	l.mu.Unlock()

	close(oldCh)
}
