package database

import (
	"context"
	"errors"

	"metagraph-db/lib/db/entities"
	"metagraph-db/lib/db/graphid"
)

var ErrFragmentOwnerInCascade = errors.New("cascade reaches the root fragment owner")

type deletionContextKey struct{}
type deletionCheckKey struct{}

// WithDeletionCheck installs a transaction-local check for one delete command.
// It runs once for every explicit and implicit victim before its own removal.
// A failed check aborts the entire storage request, including earlier victims.
func WithDeletionCheck(ctx context.Context, check func(graphid.GraphID) error) context.Context {
	return context.WithValue(ctx, deletionCheckKey{}, check)
}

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
	if check, ok := ctx.Value(deletionCheckKey{}).(func(graphid.GraphID) error); ok {
		if err := check(id); err != nil {
			return false, err
		}
	}
	scope.visited[id] = true
	return true, nil
}
