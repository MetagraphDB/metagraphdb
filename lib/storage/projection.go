package storage

import (
	"context"
	"errors"
)

// WithProjection overlays a private, disposable indexed batch on the current
// graph. Even a successful callback cannot publish its edits. A bound writer
// sees its own previous changes. The security controller excludes concurrent
// commits while constructing and reading this overlay.
func (db *PebbleDB) WithProjection(ctx context.Context, parent *PebbleView, run func(*PebbleView) error) error {
	if parent.IsDirect() {
		done := errors.New("discard projection")
		err := db.WithView(ctx, true, func(v *PebbleView) error {
			if err := run(v); err != nil {
				return err
			}
			if v.err != nil {
				return v.err
			}
			return done
		})
		if err == done {
			return nil
		}
		return err
	}
	if parent.batch == nil {
		return errors.New("projection requires a bound writer")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if parent.err != nil {
		return parent.err
	}
	// Buffered member changes (including deletions) are not yet part of
	// parent.batch. Materialize them privately before copying the batch.
	// No commit, position advance or lock release occurs at this point.
	if err := parent.flushMemberBlocks(0, nil); err != nil {
		return err
	}
	b := db.handle.NewIndexedBatch()
	defer b.Close()
	if err := b.Apply(parent.batch, nil); err != nil {
		return err
	}
	view := &PebbleView{tx: parent.tx, reader: b, batch: b, blocks: db.blocks, entityKeyMachineID: db.entityKeyMachineID, attributeRecordLimit: db.attributeRecordLimit}
	if err := run(view); err != nil {
		return err
	}
	return view.err
}
