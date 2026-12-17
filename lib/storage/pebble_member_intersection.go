package storage

import (
	"encoding/binary"
	"errors"
)

// IntersectMemberIDs visits shared members in index order, seeking past ranges
// that occur on only one side. Both prefixes are read from the current view.
func (s *PebbleStore) IntersectMemberIDs(left, right uint64, charge func(int) error, visit func(uint64) error) (err error) {
	var leftKey, rightKey [17]byte
	leftKey[0], rightKey[0] = s.space, s.space
	binary.BigEndian.PutUint64(leftKey[1:], left)
	binary.BigEndian.PutUint64(rightKey[1:], right)
	a, err := s.pebbleIter(leftKey[1:9])
	if err != nil {
		return s.view.fail(err)
	}
	defer func() {
		if closeErr := a.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()
	b, err := s.pebbleIter(rightKey[1:9])
	if err != nil {
		return s.view.fail(err)
	}
	defer func() {
		if closeErr := b.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()

	blocked := s.usesBlocks()
	for okA, okB := a.First(), b.First(); okA && okB; {
		if err := charge(1); err != nil {
			return err
		}
		if len(a.Key()) != len(leftKey) || len(b.Key()) != len(rightKey) {
			return s.view.fail(ErrInvalidMemberIndex)
		}
		idA, idB := binary.BigEndian.Uint64(a.Key()[9:]), binary.BigEndian.Uint64(b.Key()[9:])
		if blocked && (idA > ^uint64(0)>>16 || idB > ^uint64(0)>>16) {
			return s.view.fail(ErrInvalidMemberIndex)
		}
		switch {
		case idA < idB:
			binary.BigEndian.PutUint64(leftKey[9:], idB)
			okA = a.SeekGE(leftKey[:])
		case idB < idA:
			binary.BigEndian.PutUint64(rightKey[9:], idA)
			okB = b.SeekGE(rightKey[:])
		default:
			if blocked {
				dataA, err := a.ValueAndErr()
				if err != nil {
					return s.view.fail(err)
				}
				dataB, err := b.ValueAndErr()
				if err != nil {
					return s.view.fail(err)
				}
				if err := charge(len(dataA)/2 + len(dataB)/2); err != nil {
					return err
				}
				if !validMemberBlock(dataA) || !validMemberBlock(dataB) {
					return s.view.fail(ErrInvalidMemberIndex)
				}
				if err := intersectMemberBlocks(idA<<16, dataA, dataB, visit); err != nil {
					return err
				}
			} else if err := visit(idA); err != nil {
				return err
			}
			okA, okB = a.Next(), b.Next()
		}
	}
	return s.view.fail(errors.Join(a.Error(), b.Error()))
}

func intersectMemberBlocks(prefix uint64, left, right []byte, visit func(uint64) error) error {
	for i, j := 0, 0; i < len(left) && j < len(right); {
		a, b := binary.BigEndian.Uint16(left[i:]), binary.BigEndian.Uint16(right[j:])
		if a == b {
			if err := visit(prefix | uint64(a)); err != nil {
				return err
			}
		}
		if a <= b {
			i += 2
		}
		if b <= a {
			j += 2
		}
	}
	return nil
}
