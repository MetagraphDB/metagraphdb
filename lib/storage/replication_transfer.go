package storage

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"github.com/cockroachdb/pebble"

	"metagraph-db/lib/config"
)

var ErrBadReplicationData = errors.New("invalid replication data")

// Version 1 uses length-delimited physical keys and values. Zero denotes
// deletion, one denotes an empty value. Never pass network input to Pebble's
// internal batch decoder. Only the local trusted batch uses Batch.Reader.
func appendMutation(dst, key, value []byte, del bool) []byte {
	dst = binary.AppendUvarint(dst, uint64(len(key)))
	dst = append(dst, key...)
	if del {
		return append(dst, 0)
	}
	dst = binary.AppendUvarint(dst, uint64(len(value))+1)
	return append(dst, value...)
}

func graphKey(key []byte) bool {
	return len(key) > 1 && key[0] >= PebbleNodes && key[0] <= PebbleMetadata
}

func encodeBatch(b *pebble.Batch) ([]byte, error) {
	out := make([]byte, 0, b.Len())
	rd := b.Reader()
	for len(rd) != 0 {
		kind, k, v, ok, err := rd.Next()
		if err != nil {
			return nil, err
		}
		if !ok || !graphKey(k) || (kind != pebble.InternalKeyKindSet && kind != pebble.InternalKeyKindDelete) {
			return nil, ErrBadReplicationData
		}
		out = appendMutation(out, k, v, kind == pebble.InternalKeyKindDelete)
	}
	if len(out) > maxTransactionBytes {
		return nil, ErrReplicationSize
	}
	return out, nil
}

// Transfer describes one complete transaction or one consistent bootstrap.
type Transfer struct {
	History        string
	LSN, Head      uint64
	Snapshot, More bool
}
type SendTransfer func(Transfer, func(io.Writer) error) error

// Export sends a bounded window. A snapshot pins matching data and LSN only
// for the duration of the send. Slow followers cannot hold up publication.
func (r *Replication) Export(ctx context.Context, peer Position, send SendTransfer) error {
	if r.role != config.Master {
		return ErrReadOnlyReplica
	}
	for {
		r.mu.Lock()
		s, changed := r.state.Load(), r.changed
		r.mu.Unlock()
		if peer.Cluster != s.Cluster || peer.Format != s.Format || peer.Epoch != s.Epoch || peer.Instance == s.Instance || peer.Instance == "" ||
			peer.History != "" && peer.History != s.History || peer.LSN > s.LSN {
			return ErrHistory
		}
		if r.db.closed.Load() {
			return pebble.ErrClosed
		}
		if peer.History == "" || peer.LSN < s.LSN {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
	}
	snap, err := r.db.syncedSnapshot(ctx)
	if err != nil {
		return err
	}
	defer r.db.active.Done()
	defer snap.Close()
	s, err := readReplicaState(snap)
	if err != nil {
		return err
	}
	h := Transfer{History: s.History, Head: s.LSN}
	if peer.History == "" || peer.LSN+1 < s.First {
		h.Snapshot = true
		h.LSN = s.LSN
		return send(h, func(w io.Writer) error {
			it, err := snap.NewIter(&pebble.IterOptions{LowerBound: []byte{PebbleNodes}, UpperBound: stateKey})
			if err != nil {
				return err
			}
			defer it.Close()
			var buf []byte
			for ok := it.First(); ok; ok = it.Next() {
				if err := ctx.Err(); err != nil {
					return err
				}
				value, err := it.ValueAndErr()
				if err != nil {
					return err
				}
				buf = appendMutation(buf[:0], it.Key(), value, false)
				if _, err = w.Write(buf); err != nil {
					return err
				}
			}
			return it.Error()
		})
	}
	size := 0
	for id := peer.LSN + 1; ; id++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		data, c, err := snap.Get(logKey(id))
		if err != nil {
			return fmt.Errorf("missing replication record %d: %w", id, err)
		}
		size += len(data)
		h.LSN = id
		h.More = id < s.LSN && id-peer.LSN < 64 && size < maxGroupBytes
		err = send(h, func(w io.Writer) error { _, err := w.Write(data); return err })
		if err = errors.Join(err, c.Close()); err != nil || !h.More {
			return err
		}
	}
}

// Receive requires a reader which reports EOF only after verifying the
// complete transfer. A failed bootstrap stays unreadable across restarts.
// Ordinary transactions and their cursor always commit in the same batch.
func (r *Replication) Receive(ctx context.Context, h Transfer, src io.Reader) error {
	if r.role != config.Slave {
		return ErrHistory
	}
	r.apply.Lock()
	defer r.apply.Unlock()
	db := r.db
	db.publication.Lock()
	if db.closed.Load() {
		db.publication.Unlock()
		return pebble.ErrClosed
	}
	db.active.Add(1)
	db.publication.Unlock()
	defer db.active.Done()
	s := *r.state.Load()
	if len(h.History) != 32 || s.History != "" && s.History != h.History || h.LSN < s.LSN || h.Head < h.LSN {
		return ErrHistory
	}
	if !h.Snapshot && (!s.Ready || h.LSN != s.LSN+1 || h.LSN == 0) {
		return ErrHistory
	}
	b := db.handle.NewBatch()
	defer b.Close()
	if h.Snapshot {
		// Persist the incomplete marker with the range tombstone. Snapshots opened
		// earlier still see the old complete graph. New readers are refused.
		s.Ready = false
		s.History = h.History
		if err := s.save(b); err != nil {
			return err
		}
		if err := b.DeleteRange([]byte{PebbleNodes}, stateKey, nil); err != nil {
			return err
		}
		if err := db.commitSynced(ctx, b, &s); err != nil {
			return err
		}
		b.Reset()
	}
	in := bufio.NewReaderSize(src, 64<<10)
	var key, value []byte
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := binary.ReadUvarint(in)
		if err == io.EOF {
			break
		}
		if err != nil || n < 2 || n > maxTransactionBytes {
			return ErrBadReplicationData
		}
		if cap(key) < int(n) {
			key = make([]byte, n)
		}
		key = key[:n]
		if _, err = io.ReadFull(in, key); err != nil {
			return err
		}
		if !graphKey(key) {
			return ErrBadReplicationData
		}
		size, err := binary.ReadUvarint(in)
		if err != nil || size > maxTransactionBytes+1 {
			return ErrBadReplicationData
		}
		if size == 0 {
			if h.Snapshot {
				return ErrBadReplicationData
			}
			err = b.Delete(key, nil)
		} else {
			size--
			if cap(value) < int(size) {
				value = make([]byte, size)
			}
			value = value[:size]
			if _, err = io.ReadFull(in, value); err != nil {
				return err
			}
			err = b.Set(key, value, nil)
		}
		if err != nil {
			return err
		}
		if h.Snapshot && b.Len() >= maxGroupBytes {
			if err = db.commitSynced(ctx, b, nil); err != nil {
				return err
			}
			b.Reset()
		} else if !h.Snapshot && b.Len() > maxTransactionBytes {
			return ErrReplicationSize
		}
	}
	if !h.Snapshot && b.Count() == 0 {
		return ErrBadReplicationData
	}
	s.LSN = h.LSN
	s.Ready = true
	if err := s.save(b); err != nil {
		return err
	}
	return db.commitSynced(ctx, b, &s)
}
