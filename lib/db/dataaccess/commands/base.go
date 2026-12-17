package commands

import (
	"context"
	db "metagraph-db/lib/db/dataaccess/database"
)

type txcommand struct{}

// func (cmd *txcommand) Start(tx *Tx) {}

func (cmd *txcommand) ReleaseLocked(mdb *db.MetagraphDb, tx *db.Tx, ctx context.Context) {
	tx.ReleaseLocked(ctx)
}

// Give a standalone command the same atomic boundary as a Query. Commands
// invoked by an existing request reuse its view for all repositories.
func runStandalone(cmd Command, mdb *db.MetagraphDb, ctx context.Context, write bool) error {
	return mdb.WithStorageRequest(ctx, write, func(request *db.MetagraphDb) error {
		return cmd.Execute(request, ctx)
	})
}
