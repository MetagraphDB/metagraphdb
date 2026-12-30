# Data model

[Contents](README.en.md) · [Русский](model.md)

MetagraphDB tracks three independent relationships. **Adjacency** tells you which nodes an edge connects. **Ownership** links a node or edge to its internal graph. **Membership** records which objects belong to that graph.

From a node or edge, use `>>` to reach members and `<<` to find owners. The [payment exercise](nesting.en.md) shows one edge inside another.

| Object | Structure | MDB Query system fields |
| --- | --- | --- |
| Node | A vertex that can own one fragment | `_id`, `_properties`, `_fragment` |
| Edge | A directed link between two nodes that can own one fragment | `_id`, `_from`, `_to`, `_properties`, `_fragment` |
| Fragment | A graph owned by a node or edge. Contains nodes and edges | `_id`, `_owner` |

Each object has a **GraphID** of the form `kind-number:machine`. For example, `node-42:1` identifies node 42 with `machine_id` 1. Numbers can have gaps. Each property has a [value type](attribute-types.en.md). The system field `n._id` holds the identifier. The expression `n.id` refers to a user property named `id`.

## How nesting works

Every fragment has an owner. When a member owns its own fragment, the hierarchy gains a level. Membership of the owner itself is optional. Objects can belong to multiple fragments. Shared descendants and cycles are valid, so different paths may reach the same fragment.

An edge and each endpoint have independent memberships. An ordinary edge can connect nodes inside different fragments. Moving a node between fragments preserves its GraphID and connections. Use `ADD` and `REMOVE` to change membership and `DELETE` to delete the object.

## Create a route in one transaction

The Express edge connects Moscow to Kazan. It contains a more detailed route with three cities and two legs via Nizhny Novgorod. Both levels share the same Moscow and Kazan nodes.

```mermaid
flowchart LR
    A[Moscow] -->|Express| B[Kazan]
    A -->|4 h| M[Nizhny Novgorod]
    M -->|6 h| B
```

[Start the server and Workspace](getting-started.en.md). For the examples that follow, start with an empty database and run this `WRITE` once with **Ctrl+Enter**. Keep the IDs in columns `a` and `route` for [traversals within a fragment](fragments.en.md).

```text
WRITE {
  CREATE NODE AS a SET a.name = 'Moscow';
  CREATE NODE AS b SET b.name = 'Kazan';
  CREATE EDGE FROM a TO b AS route SET route.name = 'Express';

  CREATE NODE IN route AS m SET m.name = 'Nizhny Novgorod';
  CREATE EDGE FROM a TO m IN route AS firstLeg SET firstLeg.hours = 4;
  CREATE EDGE FROM m TO b IN route AS lastLeg SET lastLeg.hours = 6;

  ADD [route] >> (a);
  ADD [route] >> (b);
  RETURN a, m, b, route, firstLeg, lastLeg
}
```

Add up the travel times for the legs in this route. Expect **10 hours**.

```text
FROM EDGE AS r WHERE r.name = 'Express'
MATCH [r] >> [m]
WHERE m.hours IS NOT NULL
RETURN SUM(int(m.hours)) AS hours
```

## Check the result

Run `FROM METAGRAPH AS x RETURN x` in [Workspace](workspace.en.md#explore-the-route) and expand Express. Expect three nodes, three edges and one fragment.

| Check | Express |
| --- | --- |
| Outgoing edges from Moscow | Express and the first leg |
| Fragment owner | The Express edge |
| Direct members | Three cities and two legs, five objects in all |
| Route inside the fragment | Only via Nizhny Novgorod. The fragment excludes Express itself |

`IN route` creates a member inside the route. `ADD` includes an existing city. To go from a city to the route, use `MATCH (a) << [r]`. See [moving between levels](nesting.en.md).

## Identifiers and properties

- `node-1:1`, `edge-1:1` and `fragment-1:1` are distinct. Preserve the prefix, positive numbers without leading zeros and machine number. Save returned IDs. Restarts can leave [gaps](transactions.en.md#graphid-allocation).
- `_fragment` holds the owned fragment’s ID or `NULL`. Follow `f._owner` back. Use a [CONTAINING query](fragments.en.md) for the potentially many fragments an object belongs to.
- Nodes and edges carry user properties. Fields may vary across nodes. A `graph_id` property stores a value. Create an edge to traverse a relationship and use `ADD` to record membership.
- Removing membership changes only the member set. Deleting a node affects connections across levels. Check all its uses before a [cascading delete](write.en.md#deletion).
