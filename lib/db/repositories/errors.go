package repositories

import (
	"errors"
	"fmt"

	"metagraph-db/lib/db/graphid"
)

var ErrInvalidData = errors.New("invalid graph data")

type ErrEntityNotFound struct {
	gid graphid.GraphID
}

func NewErrEntityNotFound(gid graphid.GraphID) ErrEntityNotFound {
	return ErrEntityNotFound{gid: gid}
}

func (e ErrEntityNotFound) Error() string {
	return fmt.Sprintf("entity %d not found - %s", e.gid.Marshall(), e.gid.Text())
}

var ErrNodeAlreadyInFragment = errors.New("node already exists in fragment")

var ErrNodeNotInFragment = errors.New("node not found in fragment")

var ErrEdgeAlreadyInFragment = errors.New("edge already exists in fragment")

var ErrEdgeNotInFragment = errors.New("edge not found in fragment")
