package storage

// ReadEntity reuses dst. Its borrowed record data expires on the next move.
// A nonzero initial bound is exclusive in either direction. Only entity_id
// primary spaces support a bound or descending numeric order.
func (it *StoreIterator) ReadEntity(dst *StoreEntry, reverse bool, bound uint64) error {
	if it.err != nil {
		return it.err
	}
	if (bound != 0 || reverse) && !it.entityKeys.enabled() {
		return ErrInvalidRecordKey
	}
	var ok bool
	switch {
	case it.first && bound != 0:
		key, valid := it.entityKeys.appendKey([]byte{it.space}, bound)
		if !valid {
			return ErrInvalidRecordKey
		}
		if reverse {
			ok = it.pebble.SeekLT(key)
		} else {
			// Numeric keys have fixed length. The zero suffix skips the exact key.
			ok = it.pebble.SeekGE(append(key, 0))
		}
	case it.first && reverse:
		ok = it.pebble.Last()
	case it.first:
		ok = it.pebble.First()
	case reverse:
		ok = it.pebble.Prev()
	default:
		ok = it.pebble.Next()
	}
	it.first = false
	_, err := it.entryInto(dst, ok)
	return err
}
