# Find and move a node inside an edge

[MDB Query reference](query.en.md) · [Русский](nesting.md)

Create a payment with a verification edge inside it. Find a signature event inside verification, move it up to the payment and check that its ID stays the same.

Open an **empty database** in [Workspace](getting-started.en.md) with MetagraphDB 6.0.0 and MDB Query 0.13. Run one block at a time. Names are unique in this example. If your server uses roles, check [write and membership permissions](write.en.md) first.

## Create the payment and verification

Use `IN` to place a new object inside an owner. Use `ADD` to include an existing object. For example, the shop and the payment share the same bank record.

```text
WRITE {
  CREATE NODE AS shop SET name = 'Shop';
  CREATE NODE IN shop AS checkout SET name = 'Checkout';
  CREATE NODE IN shop AS bank SET name = 'Bank';
  CREATE EDGE FROM checkout TO bank IN shop AS pay SET name = 'Pay';
  ADD [pay] >> (bank);
  CREATE EDGE FROM checkout TO bank IN pay AS verify SET name = 'Verify';
  CREATE NODE IN verify AS event SET name = 'Sign';
  RETURN pay._id AS paymentId, verify._id AS checkId, event._id AS eventId
}
```

Save the three IDs from the single result row. The names `pay`, `verify` and `event` only exist inside the block. If you already ran the block, continue to the read query. Running it again creates new objects.

## Distinguish membership from connections

Parentheses mark a node and brackets mark an edge. A `>>` step descends one level. The arrow `->` shows the direction of a connection.

```text
FROM EDGE AS p WHERE p.name = 'Pay'
MATCH [p] >> [v] >> (s)
MATCH (a)-[v]->(b)
RETURN v.name AS operation, s.name AS event, a.name AS source, b.name AS target
```

| operation | event | source | target |
| --- | --- | --- | --- |
| Verify | Sign | Checkout | Bank |

Verify connects Checkout to Bank. It contains only Sign. Creating an edge does not automatically include its endpoints as members.

## Find owners across levels

Use `<<` to go from a member to its owners. The range `{1,3}` limits the search to three steps. The query selects only edges, so it leaves out the Shop node.

```text
FROM NODE AS s WHERE s.name = 'Sign'
MATCH (s) <<{1,3} [p] WITH DEPTH AS d
RETURN p.name AS operation, d AS depth, s._id AS eventId
ORDER BY depth, operation
```

Expect Verify at depth 1 and Pay at depth 2. Both rows show the saved `eventId`. To search downwards, start at an owner and use `>>{1,3}`.

When several paths lead to the same object, each input row yields that object once at the smallest depth within the range. Use `{2}` for exactly two steps. To distinguish paths to the same fragment, use [OCCURRENCE](fragments.en.md).

## Move the event and check the result

**Replace the quoted IDs with the IDs from the first result.** The example assumes a new database with `machine_id: 1`.

```text
WRITE {
  LET p = EDGE('edge-1:1');
  LET v = EDGE('edge-2:1');
  LET s = NODE('node-4:1');
  MOVE [v] >> (s) TO [p];
  RETURN s._id AS eventId
}
```

Run the `<<{1,3}` query again. Expect one row with Pay at depth 1 and the original `eventId`. If the source membership is missing or the destination already contains the event, `MOVE` fails and the whole block rolls back. Check the owners before retrying.

## If you get no rows

Check the name and direction. You need visibility of the objects and `EXPAND` on each owner along the path. A hidden intermediate object stops traversal. If the server rejects the depth, check the sum of step upper bounds against [query.match_max_depth](configuration.en.md).

For ordinary traversal, start with the owner. Use the [fragment](fragments.en.md) directly when you need the internal graph ID, a subgraph boundary or a comparison of two member sets. Existing `MATCH MEMBER` queries still work.
