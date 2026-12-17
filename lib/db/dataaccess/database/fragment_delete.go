package database

import (
	"context"
	"errors"

	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
)

var ErrFragmentOwnerInCascade = errors.New("cascade reaches the root fragment owner")

type deletionContextKey struct{}

type deletionScope struct {
	owner   graphid.GraphID
	visited map[graphid.GraphID]bool
}

// Fragment_DeleteRoot removes a fragment without deleting its owner.
// All nested deletions share their visited set inside the storage transaction.
func (m *MetagraphDb) Fragment_DeleteRoot(fragment *entities.Fragment, cascade bool, ctx context.Context) error {
	if cascade {
		scope := &deletionScope{owner: fragment.GetAssignedEntityId(), visited: make(map[graphid.GraphID]bool)}
		ctx = context.WithValue(ctx, deletionContextKey{}, scope)
	}
	return m.Fragment_Delete(fragment, cascade, ctx)
}

func withDeletionScope(ctx context.Context) context.Context {
	if _, ok := ctx.Value(deletionContextKey{}).(*deletionScope); ok {
		return ctx
	}
	return context.WithValue(ctx, deletionContextKey{}, &deletionScope{
		visited: make(map[graphid.GraphID]bool),
	})
}

func visitDeletion(ctx context.Context, id graphid.GraphID) (bool, error) {
	scope := ctx.Value(deletionContextKey{}).(*deletionScope)
	if id == scope.owner {
		return false, ErrFragmentOwnerInCascade
	}
	if scope.visited[id] {
		return false, nil
	}
	scope.visited[id] = true
	return true, nil
}
