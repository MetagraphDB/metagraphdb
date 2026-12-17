package storage

import "errors"

func (s *PebbleStore) recordIDs() ([]uint64, error) {
	res := make([]uint64, 0)
	it := s.Iter()
	defer it.Close()
	for {
		item, err := it.Next()
		if errors.Is(err, ErrStopIteration) {
			return res, nil
		}
		if err != nil {
			return nil, err
		}
		id, ok := item.RecordID()
		if !ok {
			return nil, ErrInvalidRecordKey
		}
		res = append(res, id)
	}
}
