package queryexec

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"slices"

	"metagraph-db/lib/db/graphid"
	"metagraph-db/lib/query"
	"metagraph-db/lib/storage"
)

// A UNIQUE declaration pays for one full property index, shared by all
// rules on that property. Filters and explicit membership are evaluated on
// the final graph, never baked into the search range.
type indexedProperty struct {
	Kind graphid.EntityType
	Name string
}
type propertyIndexes struct {
	props       []indexedProperty
	dirty       map[gid]struct{}
	validateAll bool
}

func indexDefinitions(rules []*query.Constraint) []indexedProperty {
	var props []indexedProperty
	for _, c := range rules {
		if c.Unique {
			p := indexedProperty{c.Kind, c.Property}
			if !slices.Contains(props, p) {
				props = append(props, p)
			}
		}
	}
	return props
}

func (s *propertyIndexes) has(p indexedProperty) bool { return s != nil && slices.Contains(s.props, p) }

func (e *execution) loadIndexes() (*propertyIndexes, error) {
	raw, err := e.db.PropertyIndexStore().GetBytes([]byte(storage.PropertyIndexReady))
	if errors.Is(err, storage.ErrKeyNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	ix := new(propertyIndexes)
	if json.Unmarshal(raw, &ix.props) != nil || len(ix.props) == 0 {
		return nil, ErrData
	}
	return ix, nil
}

// The digest only bounds the physical key size. Every candidate is
// rechecked against the actual value, including in the UNIQUE check.
func indexDigest(cell Cell) []byte {
	if cell.Null {
		return nil
	}
	sum := sha256.Sum256(appendIdentity(nil, cell))
	return sum[:]
}

func (p indexedProperty) prefix(tag byte) []byte {
	b := append([]byte(storage.PropertyIndexPrefix), tag, byte(p.Kind))
	return identityString(b, p.Name)
}

func (p indexedProperty) rangeKey(digest []byte) []byte { return append(p.prefix('v'), digest...) }

// Reverse links make deletes and swaps independent of the previous
// contents of the attribute chain. Both links and the graph commit together.
func (e *execution) indexOwner(p indexedProperty, id gid, building bool) error {
	if err := e.charge(); err != nil {
		return err
	}
	s := e.db.PropertyIndexStore()
	rev := binary.BigEndian.AppendUint64(p.prefix('o'), id.Marshall())
	var old []byte
	if !building {
		var err error
		old, err = s.GetBytes(rev)
		if err != nil && !errors.Is(err, storage.ErrKeyNotFound) {
			return err
		}
		if err == nil && len(old) != sha256.Size {
			return ErrData
		}
	}
	// Projection treats a deleted owner as a missing property.
	v, err := e.readAttribute(id, p.Name, true)
	if err != nil {
		return err
	}
	next := indexDigest(v.Cell)
	if bytes.Equal(old, next) {
		return nil
	}
	change := func(digest []byte, remove bool) error {
		prefix := p.rangeKey(digest)
		if !building {
			if err := s.LockForUpdate(prefix); err != nil {
				return err
			}
		}
		k := binary.BigEndian.AppendUint64(prefix, id.Marshall())
		if remove {
			return s.DeleteBytes(k)
		}
		return s.PutBytes(k, []byte{1})
	}
	if old != nil {
		if err := change(old, true); err != nil {
			return err
		}
	}
	if next == nil {
		return s.DeleteBytes(rev)
	}
	if err := change(next, false); err != nil {
		return err
	}
	return s.PutBytes(rev, next)
}

func (e *execution) syncIndexes() error {
	ix := e.indexes
	if ix == nil || len(ix.dirty) == 0 {
		return nil
	}
	ids := make([]gid, 0, len(ix.dirty))
	for id := range ix.dirty {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b gid) int {
		if graphid.Less(a, b) {
			return -1
		}
		if a == b {
			return 0
		}
		return 1
	})
	for _, p := range ix.props {
		for _, id := range ids {
			if id.EntityType == p.Kind {
				if err := e.indexOwner(p, id, false); err != nil {
					return err
				}
			}
		}
	}
	clear(ix.dirty)
	return nil
}

// An exclusive readiness lock covers cleanup, validation and construction.
// Batch iterators see a stable view as of their creation. Use individual
// Deletes so the existing replication log can replay the entire transition.
func (e *execution) rebuildIndexes(rules []*query.Constraint) error {
	s := e.db.PropertyIndexStore()
	ready := []byte(storage.PropertyIndexReady)
	if err := s.LockForUpdate(ready); err != nil {
		return err
	}
	if err := s.IndexRange([]byte(storage.PropertyIndexPrefix), func(k []byte) error {
		if err := e.charge(); err != nil {
			return err
		}
		return s.DeleteBytes(k)
	}); err != nil {
		return err
	}
	props := indexDefinitions(rules)
	if len(props) == 0 {
		return s.DeleteBytes(ready)
	}
	for _, p := range props {
		err := e.db.VisitQueryEntities(p.Kind, func(id gid) error { return e.indexOwner(p, id, true) })
		if err != nil {
			return classifyReadError(err)
		}
	}
	data, err := json.Marshal(props)
	if err != nil {
		return err
	}
	return s.InstallPropertyIndexes(data)
}

// Old directories and graph writes through lower-level APIs have no ready
// marker. Build under the exclusive lock. Validate the final state
// before commit, allowing this WRITE to repair a pre-existing duplicate.
func (e *execution) prepareIndexes(rules []*query.Constraint) error {
	props := indexDefinitions(rules)
	if len(props) == 0 {
		return nil
	}
	ix, err := e.loadIndexes()
	if err != nil {
		return err
	}
	if ix == nil || !slices.Equal(ix.props, props) {
		if err := e.rebuildIndexes(rules); err != nil {
			return err
		}
		ix = &propertyIndexes{props: props, validateAll: true}
	}
	ix.dirty = make(map[gid]struct{})
	e.indexes = ix
	return nil
}

func (e *execution) indexCandidates(p indexedProperty, v Cell, visit func(gid) error) error {
	if err := e.syncIndexes(); err != nil {
		return err
	}
	prefix := p.rangeKey(indexDigest(v))
	if err := e.charge(); err != nil {
		return err
	}
	return e.db.PropertyIndexStore().IndexRange(prefix, func(key []byte) error {
		if err := e.charge(); err != nil {
			return err
		}
		if len(key) != len(prefix)+8 {
			return ErrData
		}
		raw := binary.BigEndian.Uint64(key[len(prefix):])
		id, err := graphid.Unmarshall(raw)
		if err != nil || id.EntityType != p.Kind || id.Marshall() != raw {
			return ErrData
		}
		return visit(id)
	})
}

func (e *execution) checkUniqueOwner(c *query.Constraint, owner gid, v Cell, violation func() error) error {
	return e.indexCandidates(indexedProperty{c.Kind, c.Property}, v, func(other gid) error {
		if other == owner {
			return nil
		}
		if c.Explicit {
			if applies, err := e.hasEntityType(other, c); err != nil || !applies {
				return err
			}
		} else if applies, err := e.accepts(c.Filter, bindings{writeBinding(other)}, nil); err != nil || !applies {
			return err
		}
		current, err := e.readAttribute(other, c.Property, true)
		if err != nil {
			return err
		}
		if !current.Null && rowIdentity([]Cell{current.Cell}) == rowIdentity([]Cell{v}) {
			return violation()
		}
		return nil
	})
}
