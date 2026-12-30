package database

import (
	"context"
	"errors"
	"fmt"

	"metagraph-db/lib/config"
	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/db/metastore"
	repo "metagraph-db/lib/db/repositories"
	"metagraph-db/lib/db/txid"
	"metagraph-db/lib/security"
	"metagraph-db/lib/storage"
)

func NewMetagraphDB(conf *config.Config) (*MetagraphDb, error) {
	if err := conf.System.ValidateMachineID(); err != nil {
		return nil, err
	}
	if conf.System.PebbleDir == "" {
		return nil, fmt.Errorf("pebble_dirpath is required")
	}
	if conf.System.PebbleBatchMin < 0 {
		return nil, fmt.Errorf("invalid Pebble batch threshold: %d", conf.System.PebbleBatchMin)
	}
	if limit := conf.System.QueryResultBytes(); limit < 1 || limit > config.MAX_QUERY_RESULT_BYTES {
		return nil, fmt.Errorf("invalid query_result_max_bytes: %d (expected 1 through %d)", limit, config.MAX_QUERY_RESULT_BYTES)
	}
	if err := conf.Query.Validate(); err != nil {
		return nil, err
	}
	if err := conf.Replication.Validate(conf.System); err != nil {
		return nil, err
	}
	options := storage.PebbleOptions{
		Replication:             conf.Replication,
		MachineID:               conf.System.MachineID,
		CacheMiB:                conf.System.PebbleCacheMiB,
		AttributeRecordMaxBytes: conf.Query.Effective().AttributeRecordMaxBytes,
	}
	if conf.System.PebbleEntityIDKeys {
		options.EntityKeyMachineID = uint8(conf.System.MachineID)
	}
	engine, err := storage.OpenPebbleWithOptions(conf.System.PebbleDir, conf.System.PebbleLayout, conf.System.ClearOnStart, options)
	if err != nil {
		return nil, err
	}
	db := &MetagraphDb{
		// Bound requests use storage locks or snapshots. The command-level
		// lock manager remains available for standalone calls.
		LockManager:  repo.NewLockManager(conf.System.EnableLocks),
		requestLocks: repo.NewLockManager(false),
		MachineID:    graphid.MachineId(conf.System.MachineID),
		TxGen:        txid.NewGenerator(uint8(conf.System.MachineID)),
		Config:       conf,
		pebble:       engine,
	}
	db = db.bindPebble(engine.DirectView())
	// A slave never allocates IDs. Promotion reopens the database and reloads
	// the durable reservations after the last replicated transaction.
	if conf.Replication.Role == config.Slave {
		return db, nil
	}
	if conf.Security == nil {
		raw, err := db.Metastore.Retrieve(security.Key)
		if err != nil || raw != nil {
			return nil, errors.Join(errors.New("secured database requires security configuration"), err, engine.Close())
		}
	}
	if err := db.loadCounters(); err != nil {
		return nil, errors.Join(err, engine.Close())
	}
	return db, nil
}

func (db *MetagraphDb) ReadNodeAttributeHead(id graphid.GraphID) (graphid.GraphID, error) {
	return readQueryRecord(db.pebbleView, storage.PebbleNodes, id, entities.NodeAttributeHeadFromRecord)
}

func (db *MetagraphDb) ReadEdgeAttributeHead(id graphid.GraphID) (graphid.GraphID, error) {
	return readQueryRecord(db.pebbleView, storage.PebbleEdges, id, entities.EdgeAttributeHeadFromRecord)
}

func (db *MetagraphDb) ReadAttributeLink(id graphid.GraphID) (*entities.Attribute, error) {
	return readQueryRecord(db.pebbleView, storage.PebbleAttributes, id, entities.AttributeWithCanonicalLinks)
}

// VisitQueryEntities streams one kind of entity from the current view.
func (db *MetagraphDb) VisitQueryEntities(kind graphid.EntityType, visit func(graphid.GraphID) error) error {
	return db.VisitQueryEntitiesAfter(kind, graphid.GraphID{}, func(id, _ graphid.GraphID) error {
		return visit(id)
	})
}

func (db *MetagraphDb) HasOrderedEntityKeys() bool {
	return db != nil && db.pebbleView != nil && db.pebbleView.EntityIDKeys()
}

// VisitQueryEntitiesAfter streams records strictly after a local GraphID on an
// entity_id-keyed database. An undefined bound starts the namespace scan.
func (db *MetagraphDb) VisitQueryEntitiesAfter(kind graphid.EntityType, after graphid.GraphID, visit func(id, attributeHead graphid.GraphID) error) (err error) {
	return db.VisitQueryEntityRange(kind, after, false, visit)
}

// VisitQueryEntityRange scans in physical order, optionally backwards from
// an exclusive upper bound on an entity_id-keyed namespace.
func (db *MetagraphDb) VisitQueryEntityRange(kind graphid.EntityType, bound graphid.GraphID, reverse bool, visit func(id, attributeHead graphid.GraphID) error) (err error) {
	var space byte
	switch kind {
	case graphid.ENTITY_TYPE_NODE:
		space = storage.PebbleNodes
	case graphid.ENTITY_TYPE_EDGE:
		space = storage.PebbleEdges
	case graphid.ENTITY_TYPE_FRAGMENT:
		space = storage.PebbleFragments
	default:
		return fmt.Errorf("entity scan does not support kind %d", kind)
	}
	iter := storage.NewPebbleStore(db.pebbleView, space).Iter()
	defer func() {
		if closeErr := iter.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	var item storage.StoreEntry
	var cursor uint64
	if !bound.Undefined() {
		cursor = bound.Marshall()
	}
	for {
		err := iter.ReadEntity(&item, reverse, cursor)
		if errors.Is(err, storage.ErrStopIteration) {
			return nil
		}
		if err != nil {
			if errors.Is(err, storage.ErrInvalidRecordKey) {
				return fmt.Errorf("%w: %w", repo.ErrInvalidData, err)
			}
			return err
		}
		raw, validKey := item.RecordID()
		if !validKey {
			return fmt.Errorf("%w: invalid entity key", repo.ErrInvalidData)
		}
		id, err := graphid.Unmarshall(raw)
		if err != nil || id.EntityType != kind || id.Marshall() != raw {
			return fmt.Errorf("%w: invalid entity ID %d", repo.ErrInvalidData, raw)
		}
		record := storage.NewRecord(raw, item.Value())
		var head graphid.GraphID
		switch kind {
		case graphid.ENTITY_TYPE_FRAGMENT:
			_, err = entities.FragmentFromRecord(record)
		case graphid.ENTITY_TYPE_NODE:
			head, err = entities.ValidatedNodeAttributeHead(record)
		case graphid.ENTITY_TYPE_EDGE:
			edge, decodeErr := entities.EdgeFromRecord(record)
			if decodeErr == nil {
				head = edge.GetFirstAttributeId()
			}
			err = decodeErr
		}
		if err != nil {
			return fmt.Errorf("%w: %w", repo.ErrInvalidData, err)
		}
		if err := visit(id, head); err != nil {
			return err
		}
	}
}

func readQueryRecord[T any](view *storage.PebbleView, space byte, id graphid.GraphID, decode func(*storage.Record) (T, error)) (T, error) {
	var empty T
	record, err := storage.NewPebbleStore(view, space).Get(id.Marshall())
	if errors.Is(err, storage.ErrKeyNotFound) {
		return empty, repo.NewErrEntityNotFound(id)
	}
	if err != nil {
		return empty, err
	}
	result, err := decode(record)
	if err != nil {
		return empty, fmt.Errorf("%w: %w", repo.ErrInvalidData, err)
	}
	return result, nil
}

func (db *MetagraphDb) bindPebble(view *storage.PebbleView) *MetagraphDb {
	request := *db
	request.pebbleView = view
	nodes := repo.NewPebbleEntityRepo(view, storage.PebbleNodes, entities.NodeFromRecord)
	attrs := repo.NewPebbleEntityRepo(view, storage.PebbleAttributes, entities.AttributeFromRecord)
	request.NodeRepo, request.AttributeRepo = nodes, attrs
	request.EdgeRepo = repo.NewPebbleEdgeRepo(view)
	request.FragmentRepo = repo.NewPebbleFragmentRepo(view)
	request.Metastore = metastore.NewPebbleMetastore(view)
	if view.IsDirect() {
		repo.BindGraphDeletes(nodes, request.EdgeRepo, request.FragmentRepo, attrs, request.deleteDirect)
	}
	return &request
}

// WithStorageRequest binds repository operations to a snapshot or an atomic write.
func (db *MetagraphDb) WithStorageRequest(ctx context.Context, write bool, run func(*MetagraphDb) error) error {
	var request *MetagraphDb
	err := db.pebble.WithView(ctx, write, func(view *storage.PebbleView) error {
		request = db.bindPebble(view)
		// A snapshot delivered by a master can introduce a security catalog
		// after startup. Check the marker in the same snapshot as the read.
		if db.Config.Replication.Role == config.Slave && db.Config.Security == nil {
			raw, err := request.Metastore.Retrieve(security.Key)
			if err != nil || raw != nil {
				return security.Denied
			}
		}
		request.LockManager = db.requestLocks
		request.writing = write
		clear(request.allocated[:])
		clear(request.reservations[:])
		if err := run(request); err != nil {
			return err
		}
		if write {
			return request.persistCounters()
		}
		return nil
	})
	if err == nil && write {
		request.publishReservations()
	}
	return err
}

// GuardQueryWrite applies the work limit and strict traversal to the bound write request.
func (db *MetagraphDb) GuardQueryWrite(check func() error) {
	db.strictWrite = true
	db.pebbleView.GuardWork(check)
}

// Indexed batches belong to one execution goroutine.
func fetchWriteMembers[T any](ctx context.Context, ids []graphid.GraphID, fetch func(graphid.GraphID, context.Context) (T, error)) ([]T, error) {
	members := make([]T, 0, len(ids))
	for _, id := range ids {
		member, err := fetch(id, ctx)
		if err != nil {
			return nil, requiredRecord(err)
		}
		members = append(members, member)
	}
	return members, nil
}

// ReadValidNodeIDs отмечает вершины с корректными записями в текущем снимке.
func (db *MetagraphDb) ReadValidNodeIDs(ctx context.Context, ids []uint64, found map[uint64]bool) error {
	store := storage.NewPebbleStore(db.pebbleView, storage.PebbleNodes)
	return store.VisitRecords(ctx, ids, func(record *storage.Record) {
		if entities.ValidateNodeRecord(record) == nil {
			found[record.Id()] = true
		}
	})
}

// ReadMemberFragments returns assignments for valid member records in the current view.
func (db *MetagraphDb) ReadMemberFragments(ctx context.Context, kind graphid.EntityType, ids []uint64, assignments map[uint64]graphid.GraphID) error {
	var space byte
	switch kind {
	case graphid.ENTITY_TYPE_NODE:
		space = storage.PebbleNodes
	case graphid.ENTITY_TYPE_EDGE:
		space = storage.PebbleEdges
	default:
		return fmt.Errorf("invalid member kind %d", kind)
	}
	store := storage.NewPebbleStore(db.pebbleView, space)
	return store.VisitRecords(ctx, ids, func(record *storage.Record) {
		if fragment, err := entities.AssignedFragmentFromRecord(record, kind); err == nil {
			assignments[record.Id()] = fragment
		}
	})
}

// ReadMemberAttributeHeads validates member records and extracts their attribute
// heads using the same batch of record reads.
func (db *MetagraphDb) ReadMemberAttributeHeads(ctx context.Context, kind graphid.EntityType, ids []uint64, heads map[uint64]graphid.GraphID) error {
	var space byte
	var head func(*storage.Record) (graphid.GraphID, error)
	switch kind {
	case graphid.ENTITY_TYPE_NODE:
		space, head = storage.PebbleNodes, entities.NodeAttributeHeadFromRecord
	case graphid.ENTITY_TYPE_EDGE:
		space, head = storage.PebbleEdges, entities.EdgeAttributeHeadFromRecord
	default:
		return fmt.Errorf("invalid member kind %d", kind)
	}
	store := storage.NewPebbleStore(db.pebbleView, space)
	return store.VisitRecords(ctx, ids, func(record *storage.Record) {
		if _, err := entities.AssignedFragmentFromRecord(record, kind); err != nil {
			return
		}
		if id, err := head(record); err == nil {
			heads[record.Id()] = id
		}
	})
}

// VisitAttributeLinks reads attribute records in physical key order in this view.
// The name and text of each attribute are valid only during the callback.
func (db *MetagraphDb) VisitAttributeLinks(ctx context.Context, ids []uint64, visit func(entities.AttributeRecordView) error) error {
	store := storage.NewPebbleStore(db.pebbleView, storage.PebbleAttributes)
	var visitErr error
	err := store.VisitRecords(ctx, ids, func(record *storage.Record) {
		if visitErr != nil {
			return
		}
		attr, err := entities.AttributeViewWithCanonicalLinks(record)
		if err != nil {
			visitErr = fmt.Errorf("%w: %w", repo.ErrInvalidData, err)
			return
		}
		visitErr = visit(attr)
	})
	return errors.Join(err, visitErr)
}

// IsDirect reports whether the caller needs an implicit storage request.
func (db *MetagraphDb) IsDirect() bool {
	return db.pebbleView.IsDirect()
}

// Replication is nil on standalone databases.
func (db *MetagraphDb) Replication() *storage.Replication {
	if db == nil || db.pebble == nil {
		return nil
	}
	return db.pebble.Replication()
}

func (db *MetagraphDb) WithProjection(ctx context.Context, run func(*MetagraphDb) error) error {
	return db.pebble.WithProjection(ctx, db.pebbleView, func(view *storage.PebbleView) error {
		request := db.bindPebble(view)
		request.LockManager = db.requestLocks
		request.writing = true
		return run(request)
	})
}

// PropertyIndexStore uses the very same snapshot or indexed batch as the graph.
func (db *MetagraphDb) PropertyIndexStore() *storage.PebbleStore {
	return storage.NewPebbleStore(db.pebbleView, storage.PebbleMetadata)
}
