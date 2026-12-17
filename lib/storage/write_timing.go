package storage

import (
	"context"
	"time"
)

// WriteTiming measures a write in the current request. CommitWait is Pebble's
// wait for sequence publication and synchronous WAL completion, within Commit.
type WriteTiming struct {
	Execute    time.Duration
	Commit     time.Duration
	CommitWait time.Duration
}

type writeTimingKey struct{}

func WithWriteTiming(ctx context.Context) (context.Context, *WriteTiming) {
	timing := new(WriteTiming)
	return context.WithValue(ctx, writeTimingKey{}, timing), timing
}
