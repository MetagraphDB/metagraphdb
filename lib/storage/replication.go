package storage

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/cockroachdb/pebble"

	"metagraph-db/lib/config"
)

// Replication keys are outside every graph namespace. They must never be
// exported as mutations or included in a bootstrap snapshot.
const journalSpace byte = PebbleMetadata + 1

var (
	stateKey           = []byte{journalSpace}
	ErrReadOnlyReplica = errors.New("replica is read-only")
	ErrReplicaLoading  = errors.New("replica snapshot not ready")
	ErrHistory         = errors.New("incompatible replication history")
	ErrReplicationSize = errors.New("transaction exceeds replication limit")
)

func logKey(lsn uint64) []byte { return binary.BigEndian.AppendUint64([]byte{journalSpace}, lsn) }

type Position struct {
	Cluster, Instance, Format string
	Epoch                     uint64
	History                   string
	LSN                       uint64
}

func (p Position) Token() string {
	if p.History == "" {
		return ""
	}
	return p.History + "/" + strconv.FormatUint(p.LSN, 10)
}

type replicaState struct {
	Indexed bool `json:",omitempty"`
	Position
	Role  string
	Ready bool
	First uint64
	Bytes int64
}

type Replication struct {
	db              *PebbleDB
	role            string
	retention       int64
	attributeDeltas bool
	state           atomic.Pointer[replicaState]
	mu              sync.Mutex
	changed         chan struct{}
	apply           sync.Mutex
	writes          chan *pendingWrite
	stopped         chan struct{}
}

func (db *PebbleDB) Replication() *Replication { return db.replication }
func (r *Replication) Role() string            { return r.role }
func (r *Replication) Position() Position      { return r.state.Load().Position }
func (r *Replication) Ready() bool             { return r.state.Load().Ready }

// UsesPropertyIndexes also guards followers requesting a historical window.
func (r *Replication) UsesPropertyIndexes() bool { return r.state.Load().Indexed }

// Status returns a consistent pair from one durable publication.
func (r *Replication) Status() (Position, bool) {
	s := r.state.Load()
	return s.Position, s.Ready
}

func readReplicaState(db pebble.Reader) (replicaState, error) {
	var s replicaState
	value, c, err := db.Get(stateKey)
	if err != nil {
		return s, err
	}
	err = json.Unmarshal(value, &s)
	return s, errors.Join(err, c.Close())
}

func (s replicaState) save(b *pebble.Batch) error {
	value, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return b.Set(stateKey, value, nil)
}

// Check before initializePebble can perform clear_on_start. Opening a slave
// as standalone would allow writes behind the replication cursor.
func checkReplicationMode(h *pebble.DB, opts PebbleOptions, marker string, clear bool) (string, error) {
	cfg := opts.Replication
	if err := cfg.Validate(config.SystemConfig{MachineID: opts.MachineID, ClearOnStart: clear}); err != nil {
		return "", err
	}
	_, c, err := h.Get(stateKey)
	if errors.Is(err, pebble.ErrNotFound) {
		return marker, nil
	}
	if err != nil {
		return "", err
	}
	if err = c.Close(); err != nil {
		return "", err
	}
	if cfg.Role == "" {
		return "", errors.New("replicated directory requires replication configuration")
	}
	return marker + replicatedLayout(cfg), nil
}

// Older standalone binaries must reject directories that now contain a
// journal. Change the marker atomically with the first replication state.
func replicatedLayout(cfg config.ReplicationConfig) string {
	if cfg.AttributeDeltas {
		return "/replication-v2"
	}
	return "/replication-v1"
}

func (db *PebbleDB) openReplication(opts PebbleOptions, marker string, indexed bool) error {
	cfg := opts.Replication
	version := "v1"
	if cfg.AttributeDeltas {
		version = "v2"
	}
	format := fmt.Sprintf("%s/%s/%d", version, marker, opts.MachineID)
	s, err := readReplicaState(db.handle)
	fresh := errors.Is(err, pebble.ErrNotFound)
	if err != nil && !fresh {
		return err
	}
	if fresh {
		if cfg.PromoteFromEpoch != 0 {
			return errors.New("cannot promote a new directory")
		}
		if cfg.Role == config.Slave {
			it, err := db.handle.NewIter(&pebble.IterOptions{LowerBound: []byte{PebbleNodes}})
			if err != nil {
				return err
			}
			present := it.First()
			if err := errors.Join(it.Error(), it.Close()); err != nil {
				return err
			}
			if present {
				return errors.New("new slave requires an empty data directory")
			}
		}
		s = replicaState{Position: Position{Cluster: cfg.ClusterID, Instance: cfg.InstanceID, Epoch: cfg.Epoch, Format: format}, Role: cfg.Role}
	} else {
		if s.Cluster != cfg.ClusterID || s.Instance != cfg.InstanceID || s.Format != format || s.Epoch == 0 || s.Epoch > cfg.Epoch {
			return ErrHistory
		}
		if s.Epoch == cfg.Epoch {
			if s.Role != cfg.Role || s.Role == config.Master && !s.Ready {
				return ErrHistory
			}
		} else {
			if s.Role != config.Slave {
				return errors.New("former master must be fenced and reseeded into a new directory")
			}
			if cfg.Role == config.Master && (!s.Ready || cfg.PromoteFromEpoch != s.Epoch) {
				return errors.New("promotion requires a ready slave and explicit promote_from_epoch")
			}
			s.Role = cfg.Role
			s.Epoch = cfg.Epoch
			s.Ready = false
			s.History = ""
			if cfg.Role == config.Slave {
				s.LSN = 0
			}
		}
	}
	if s.Role == config.Master && !s.Ready {
		var id [16]byte
		if _, err := rand.Read(id[:]); err != nil {
			return err
		}
		s.History = hex.EncodeToString(id[:])
		s.Ready = true
		s.First = s.LSN + 1
		s.Bytes = 0
	}
	if s.Ready && len(s.History) != 32 {
		return ErrHistory
	}
	b := db.handle.NewBatch()
	defer b.Close()
	disk := marker + replicatedLayout(cfg)
	db.indexedLayout = disk + indexLayoutSuffix
	s.Indexed = s.Indexed || indexed
	if s.Indexed {
		disk = db.indexedLayout
	}
	if err := b.Set(layoutKey, []byte(disk), nil); err != nil {
		return err
	}
	if err := s.save(b); err != nil {
		return err
	}
	if err := b.Commit(pebble.Sync); err != nil {
		return err
	}
	// Opening or promoting changes the durable cursor before any clients
	// are admitted. Include it even in the first export at LSN zero.
	old := db.published
	db.published = pinSnapshot(db.handle)
	if err := old.release(); err != nil {
		return err
	}
	r := &Replication{db: db, role: s.Role, retention: cfg.LogRetentionBytes, attributeDeltas: cfg.AttributeDeltas, changed: make(chan struct{})}
	r.state.Store(&s)
	db.replication = r
	if s.Role == config.Master {
		r.writes = make(chan *pendingWrite, maxCommitGroup)
		r.stopped = make(chan struct{})
		go r.commitLoop()
	}
	return nil
}

// State is immutable once published. Only wake waiters after local WAL sync.
func (r *Replication) publish(s replicaState) {
	r.mu.Lock()
	r.state.Store(&s)
	close(r.changed)
	r.changed = make(chan struct{})
	r.mu.Unlock()
}

func (r *Replication) Wait(ctx context.Context, token string) error {
	history, raw, ok := strings.Cut(token, "/")
	lsn, err := strconv.ParseUint(raw, 10, 64)
	if !ok || len(history) != 32 || err != nil {
		return ErrHistory
	}
	for {
		r.mu.Lock()
		s, changed := r.state.Load(), r.changed
		r.mu.Unlock()
		if s.History != "" && s.History != history {
			return ErrHistory
		}
		if s.Ready && s.LSN >= lsn {
			return nil
		}
		if r.db.closed.Load() {
			return pebble.ErrClosed
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
	}
}
