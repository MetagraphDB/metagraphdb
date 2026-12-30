# Concurrent transactions

[Contents](README.en.md) · [Русский](transactions.md)

Each read uses a consistent snapshot. A `WRITE` is one transaction, including every input row of `WRITE FOR`. Rows run in input order. `RETURN` captures the end of each iteration. For a deleted object `RETURN a` produces `NULL` while `RETURN a._id` preserves its ID.

The server validates the result before commit. A final-row error or oversized response rolls back the entire block. **Check the database before retrying after a disconnect.** The commit may already have succeeded. Workspace counts explicit plan operations, excluding indirect cascade effects.

## Commit

With RBAC disabled, independent requests run in parallel with separate indexed Pebble batches. With [RBAC enabled](domain-rules.en.md), the server serializes protected requests and permission changes.

The first ready batch starts committing with `pebble.Sync`. Other ready batches can form the next group of up to 32. During log sync, new reads use the previous published snapshot. Once the entire group syncs successfully, the server publishes the new snapshot before acknowledging the writes. A running read keeps its original snapshot.

After a successful write, the next read on the same server sees that change or a later update. An [asynchronous replica](replication.en.md) can lag. Pass the primary position in `metagraph-min-position` to wait for the replica to catch up. With RBAC enabled, route reads to the primary.

## Locks and conflicts

Repositories in a database share GraphID locks. Before processing the first row the server locks known targets across all rows in GraphID order. It locks new entities and cascade dependencies as discovered. Each contested resource has a queue. Compatible requests can proceed together. Incompatible requests are served in queue order.

Creating an edge takes shared locks on both endpoints. Membership changes similarly protect the fragment and member. Index updates exclusively lock individual keys (`keys`) or physical blocks (`blocks`). Writes to the same block serialize. Scanning a list inside a write protects the full list from concurrent modification.

Node deletion requires an exclusive lock. If edge creation wins, deletion waits for commit and removes the new edge too. If deletion commits first, creation returns `NotFound`. A wait cycle can trigger a retry of the entire plan within the original time and work budgets. After eight failed attempts the client receives `Aborted` and can retry the full request.

## GraphID allocation

Each kind reserves up to 1,024 IDs when the first batch needing a range commits. That batch persists the upper bound. Subsequent allocations within the committed range avoid locking the stored counter. Rollback, retry and restart can leave gaps. Restart skips the unused tail. Allocation and commit order can differ. Use queries to enumerate entities.

## Go API

Outside a request, each command opens a transaction or snapshot automatically. Group related work with `db.WithStorageRequest(ctx, true, func(w *database.MetagraphDb) error { … })`. Use only repositories on `w` inside the callback and a single writer goroutine per batch. Low-level record and index operations leave graph consistency to the caller. The callback runs once. Deadlock returns `*storage.ConflictError`. Retry only when external effects are safe to repeat.

## Transaction tests

Run `go test -count=1 ./service/metadb -run '^Test(MixedWrite|ConcurrentMixedWrites|OverlappingWriteSerialOrder)'` for both Pebble formats. Tests cover 0–4,096 rows, final-operation failure, cancellation before commit, cyclic cascades, process recovery and concurrent writes with partial or full overlap.

With `-race`, Pebble iterator checks limit the regular matrix to 1,024 rows. Add `-tags=stress` for 4,096 rows with race detection. The normal 30-second query timeout applies.
