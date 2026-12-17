package storage

import "errors"

// VisitValues scans the namespace's stored values in key order. The callback
// may read each value until it returns, and can stop the scan by returning an error.
func (s *PebbleStore) VisitValues(visit func([]byte) error) (err error) {
	it, err := s.pebbleIter(nil)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := it.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	for ok := it.First(); ok; ok = it.Next() {
		data, err := it.ValueAndErr()
		if err != nil {
			return err
		}
		if err := visit(data); err != nil {
			return err
		}
	}
	return it.Error()
}
