package storage

import (
	"context"
	"sync/atomic"

	"github.com/cockroachdb/pebble"
)

// One reference belongs to the published generation. Readers take their
// references under publication.RLock, so a retired generation cannot be
// resurrected. active keeps the database alive through the last release.
type publishedSnapshot struct {
	snap *pebble.Snapshot
	refs atomic.Int64
}

func pinSnapshot(db *pebble.DB) *publishedSnapshot {
	p := &publishedSnapshot{snap: db.NewSnapshot()}
	p.refs.Store(1)
	return p
}

func (p *publishedSnapshot) release() error {
	if p.refs.Add(-1) == 0 {
		return p.snap.Close()
	}
	return nil
}

// Never open a snapshot here. Pebble's current sequence can include writes
// whose WAL sync is still in progress. Readers share the last durable one.
func (db *PebbleDB) syncedSnapshot(ctx context.Context) (*publishedSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	db.publication.RLock()
	defer db.publication.RUnlock()
	if db.closed.Load() {
		return nil, pebble.ErrClosed
	}
	if db.syncError != nil {
		return nil, db.syncError
	}
	if r := db.replication; r != nil && !r.state.Load().Ready {
		return nil, ErrReplicaLoading
	}
	p := db.published
	p.refs.Add(1)
	db.active.Add(1)
	return p, nil
}

// The last member seals the group. Closing done publishes err to all
// members, even when the next group is already in flight.
type publicationGroup struct {
	done    chan struct{}
	err     error
	changed bool
}

func (db *PebbleDB) finishCommit(group *publicationGroup, state *replicaState, submitted bool, err error) error {
	db.publication.Lock()
	if submitted {
		group.changed = true
		if err != nil && db.syncError == nil {
			db.syncError = err
		}
	}
	db.committing--
	if db.committing != 0 {
		db.publication.Unlock()
		if !submitted {
			return err
		}
		// Retain the transaction locks until a subsequent reader can see
		// every successful batch, including this one.
		<-group.done
		return group.err
	}

	var retired *publishedSnapshot
	group.err = db.syncError
	if group.err == nil && group.changed {
		retired = db.published
		db.published = pinSnapshot(db.handle)
		// The master coordinator submits a single combined batch. The
		// slave serializes Receive. Neither mixes independent state updates.
		if state != nil && submitted {
			db.replication.publish(*state)
		}
	}
	close(group.done)
	db.pendingSync = nil
	db.startCommitGroup()
	db.publication.Unlock()
	if retired != nil {
		_ = retired.release()
	}
	if !submitted {
		return err
	}
	return group.err
}
