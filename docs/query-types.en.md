# Node and edge types in MDB Query 0.12

[MDB Query reference](query.en.md) · [Catalog](query-catalog.en.md) · [Property constraints](query-catalog.en.md#property-constraints) · [Русский](query-types.md)

An entity type determines **which objects a query selects** and **which field requirements the server checks on writes**. For example, `Order` can require a price with `price decimal NOT NULL`. The presence of a price alone does not establish that a node belongs to `Order`. Membership depends on how the type is declared.

| Operation | Syntax |
| --- | --- |
| [Define rules](#create-type) | `CREATE TYPE … ON NODE` or `ON EDGE` |
| [Create an object with one or more types](#of-type) | `CREATE NODE OF TYPE …`, `CREATE EDGE OF TYPE …` |
| [Select all orders](#from-type) | `FROM TYPE(Order) AS n RETURN n` |
| [Test membership](#is-type) | `n IS TYPE Order`, `n IS NOT TYPE Order` |
| [List type names](#types) | `TYPES(n)` |
| [Change an assignment](#assigning-or-removing-an-explicit-type) | `ADD TYPE … TO`, `REMOVE TYPE … FROM` |
| [Filter nodes and edges in a pattern](#finding-an-edge-by-type) | `MATCH (a:Order)-[e:Delivery]->(b)` |
| [Change assignments by selection](#assigning-a-type-to-existing-orders) | `WRITE { MATCH … ADD TYPE … TO n; }` |
| [Inspect or drop a definition](#catalog-and-limitations) | `SHOW TYPES`, `DROP TYPE …` |

Run the examples from `CREATE TYPE` through the edge lookup one at a time, in order, starting with an empty database with `machine_id = 1`. The [migration from 0.11](#assigning-a-type-to-existing-orders) uses a separate dataset. [Metadata](grpc.en.md) reports the language version. Type name lookups and explicit assignments are available in version 5.6.0 of the [server and Workspace](getting-started.en.md). With RBAC enabled, the `USAGE` privilege on a type lets you use its name. Access to instances is [granted separately](query-access.en.md#data-permissions).

## CREATE TYPE

```ebnf
CreateEntityType = "CREATE" "TYPE" TypeName "ON" ( "NODE" | "EDGE" )
                   ( "EXPLICIT" | "AS" Identifier [ "WHERE" Predicate ] )
                   "(" TypedField { "," TypedField } ")" .
TypeName = Identifier | "ORDER" .
TypedField = AttributeName ScalarType [ "NOT" "NULL" ] .
```

| Declaration | Objects included | When the server checks them |
| --- | --- | --- |
| `ON NODE EXPLICIT` | Nodes assigned this type | After assignment and on subsequent changes to the node |
| `ON NODE AS n WHERE …` | Nodes for which the condition is true | On existing data at declaration and when writing changes |
| `ON NODE AS n` | All nodes, including existing ones | At declaration and on every node write |

The same rules apply to edges with `ON EDGE`. For example, `CREATE TYPE Shipment ON EDGE AS e (weight int NOT NULL)` requires an integer weight on every existing and future edge. You cannot assign a type to a fragment. Each definition covers exactly one object kind. Node and edge types share a case-insensitive namespace. After `CREATE TYPE Order ON NODE …`, you cannot declare `order` for edges. The word `Order` is valid as a type name even though it is reserved in binding names.

**Field list.** Specify between one and `query.read_max_ids` distinct user-defined fields. You can use simple names or single-quoted names, such as `'order total' decimal`. Field names are case-sensitive. You cannot declare `_id`. Additional properties are allowed. See [scalar types](attribute-types.en.md) for details.

| Field declaration | Property missing or NULL | Property present and non-NULL |
| --- | --- | --- |
| `price decimal` | Allowed | Requires a Decimal value |
| `price decimal NOT NULL` | Violation | Requires a Decimal value |

The type checks the stored value without coercion. Use `decimal(100)` for a Decimal. The literal `100` by itself produces an Int. The server supplies no default value. If several definitions apply to an object, it must satisfy all of them.

### Creating an order and finding it by type name

Explicit assignments are stored separately from properties. No `kind` field is required. A new explicit type starts with no assignments.

```text
CREATE TYPE Order ON NODE EXPLICIT (price decimal NOT NULL, due date)
```

**Result** — `action = CREATE, kind = TYPE, name = ORDER`.

### Computing a type from properties

The server evaluates the condition for every object of the selected kind. The type applies only when the result is true and automatically stops applying when the condition becomes false or unknown. The server checks fields only on matching objects. Local properties and the object ID are available. The same expression restrictions apply as for [WHERE in CREATE CONSTRAINT](query-catalog.en.md#property-constraints).

```text
CREATE TYPE HighValue ON NODE AS n
WHERE n.price >= decimal(100) (price decimal NOT NULL)
```

**Result** — `action = CREATE, kind = TYPE, name = HIGHVALUE`.

## OF TYPE

```ebnf
OfType = "OF" "TYPE" TypeName { "," TypeName } .
NewNode = "CREATE" "NODE" OfType "AS" Identifier [ SetClause ] .
NewEdge = "CREATE" "EDGE" OfType "FROM" NodeReference "TO" NodeReference
          "AS" Identifier [ SetClause ] .
```

Use these forms inside [WRITE](write.en.md). For an edge, place `OF TYPE` before `FROM`. The names in the list must be distinct and match the kind of object you are creating. Specify type names directly in the query text. You can use parameters for field values.

`OF TYPE` assigns explicit types and checks the conditions of the listed computed types **immediately after the initial SET**. A mismatch yields `FailedPrecondition`. The server does not fill in property values automatically. Computed types whose conditions are true apply even if omitted from `OF TYPE`.

The server checks the field requirements of applicable types against the final state of the entire block. A violation rolls back the whole block. Each name in the `OF TYPE` list costs one additional write step.

```text
WRITE {
  CREATE NODE OF TYPE Order AS n SET code = 'A', price = decimal('199.50');
  RETURN n._id, TYPES(n) AS memberships
}
```

**Result** — `_id = node-1:1, memberships = ['HIGHVALUE', 'ORDER']`.

```text
WRITE {
  CREATE NODE OF TYPE Order AS b SET code = 'B', price = decimal(40);
  CREATE NODE AS c SET code = 'C', price = decimal(120);
  RETURN TYPES(b) AS bTypes, TYPES(c) AS cTypes
}
```

**Result** — `bTypes = ['ORDER'], cTypes = ['HIGHVALUE']`.

```text
WRITE {
  CREATE NODE OF TYPE Order, HighValue AS d SET code = 'D', price = decimal(100);
  RETURN d.code, TYPES(d) AS memberships
}
```

**Result** — `code = 'D', memberships = ['HIGHVALUE', 'ORDER']`.

## FROM TYPE

```ebnf
TypedSource = "FROM" "TYPE" "(" TypeName ")" "AS" Identifier .
```

The source determines the binding kind from the catalog. A node exposes node fields. An edge exposes edge fields, including `_from` and `_to`. The output contains one row per matching object, regardless of how many other types it has.

If nothing matches, the result is empty. An unknown type name yields `InvalidArgument`. You can add [conditions and sorting](read.en.md), patterns, grouping and other read stages to the source. Without `ORDER BY`, row order is arbitrary.

```text
FROM TYPE(Order) AS n RETURN n
```

**Result** — three nodes bound to `n` with codes `'A'`, `'B'` and `'D'`.

```text
FROM TYPE(HighValue) AS n RETURN n.code ORDER BY n.code
```

**Result** — `('A')`, `('C')`, `('D')`.

## IS TYPE

```ebnf
TypeTest = Expression "IS" [ "NOT" ] "TYPE" TypeName .
```

This predicate tests an entity already in the input, preserving the multiplicity of the original selection. Use it in `WHERE` conditions, including those on pattern matches, and in `CASE WHEN`. Each test takes one type name. Use `AND` for intersection and `OR` for union.

For a binding of a single kind, an incompatible object kind causes a compile error. In a mixed `METAGRAPH` or `MEMBERS` stream, an object of another kind yields `FALSE` for `IS TYPE` and `TRUE` for `IS NOT TYPE`. For NULL, both forms yield unknown.

```text
FROM NODE AS n
WHERE n IS TYPE Order AND n IS NOT TYPE HighValue
RETURN n.code
```

**Result** — `code = 'B'`.

## TYPES

```ebnf
TypeNames = "TYPES" "(" Expression ")" .
```

Returns the names of **all** applicable types in uppercase, in alphabetical order. You can return the list as a column, pass it to [collection functions](query-lambdas.en.md) or expand it with [UNWIND](query-pipeline.en.md). An empty list `[]` indicates an existing object with no types. For NULL, including a lookup by a missing GraphID, the result is NULL.

`TYPEOF(n)` reports the graph entity kind. `SHOW TYPES` lists the definitions in the database. `TYPES(n)` accepts a node, an edge or an element of a mixed entity stream. You cannot pass `n._id` directly. For a node ID, use `TYPES(NODE($id))`.

Object numbers depend on the history of the database. For another database, pass the value from `RETURN n._id` as a [GraphID parameter](query.en.md#passing-values-from-an-application).

```text
FROM NODE AS n
RETURN n.code, TYPEOF(n) AS kind, TYPES(n) AS memberships
ORDER BY n.code
```

**Result** — 4 rows with `kind = NODE`. The `memberships` lists by code are `(A, ['HIGHVALUE', 'ORDER'])`, `(B, ['ORDER'])`, `(C, ['HIGHVALUE'])` and `(D, ['HIGHVALUE', 'ORDER'])`.

```text
WRITE {
  LET n = NODE('node-1:1');
  UPDATE n SET price = decimal(90);
  RETURN n.code, TYPES(n) AS memberships
}
```

**Result** — `code = 'A', memberships = ['ORDER']`.

## Assigning or removing an explicit type

```ebnf
Assign = "ADD" [ "IF" "NOT" "EXISTS" ] "TYPE" TypeName "TO" MetaReference .
Unassign = "REMOVE" [ "IF" "EXISTS" ] "TYPE" TypeName "FROM" MetaReference .
```

Both commands belong inside `WRITE`. The target is a bound node or edge or a reference to one by ID. You can change assignments only for `EXPLICIT` types. For a computed type, change the properties used in the condition.

Each command changes one assignment. A block can contain several commands. Removing a type preserves the object and its properties.

| State before the command | Unconditional form | Conditional form |
| --- | --- | --- |
| Type already assigned, repeat `ADD` | `FailedPrecondition` | `IF NOT EXISTS` skips the assignment |
| Type already removed, repeat `REMOVE` | `FailedPrecondition` | `IF EXISTS` skips the removal |
| Object lookup by ID in the command finds no object | `NotFound` | `ADD IF NOT EXISTS` returns `NotFound`, `REMOVE IF EXISTS` skips the removal |

An unknown type or an incompatible target kind causes a compile error. Conditional forms also check field requirements before commit.

```text
WRITE {
  LET c = NODE('node-3:1');
  ADD TYPE Order TO c;
  ADD IF NOT EXISTS TYPE Order TO c;
  RETURN c.code, TYPES(c) AS memberships
}
```

**Result** — `code = 'C', memberships = ['HIGHVALUE', 'ORDER']`.

```text
WRITE {
  REMOVE TYPE Order FROM NODE('node-3:1');
  REMOVE IF EXISTS TYPE Order FROM NODE('node-3:1');
}
```

**Result** — write succeeded, no rows returned.

## Finding an edge by type

```ebnf
TypedNode = "(" Identifier ":" TypeName [ PatternProperties ] ")" .
TypedEdge = "[" [ Identifier ] ":" TypeName [ PatternProperties ] "]" .
```

At the start of a query, `MATCH (n:Order) RETURN n` selects the same nodes as `FROM TYPE(Order) AS n RETURN n`. A standalone `MATCH` requires a type on the first node. After `FROM`, the pattern starts with a bound node. A type and a property map in the same parentheses are checked together.

You can omit the edge name if you only need the nodes. Use `[:Delivery]` to check the edge type without binding the edge.

In [path patterns](query-paths.en.md), the server checks the edge type and the type of the node reached at each step. For a zero-length path, the starting node must pass the target type check. You can also use typed nodes and edges when [matching inside a fragment](query-fragment-patterns.en.md).

```text
CREATE TYPE Delivery ON EDGE EXPLICIT (days int NOT NULL)
```

**Result** — `action = CREATE, kind = TYPE, name = DELIVERY`.

```text
WRITE {
  LET a = NODE('node-1:1');
  CREATE NODE AS b SET city = 'Kazan';
  CREATE EDGE OF TYPE Delivery FROM a TO b AS e SET days = 2;
  RETURN e._id, TYPES(e) AS memberships
}
```

**Result** — `_id = edge-1:1, memberships = ['DELIVERY']`.

```text
MATCH (a:Order)-[e:Delivery {days: 2}]->(b)
RETURN a.code, b.city, e.days, TYPES(b) AS targetTypes
```

**Result** — `a.code = 'A', b.city = 'Kazan', e.days = 2, targetTypes = []`.

```text
FROM TYPE(Delivery) AS e RETURN e._from, e._to
```

**Result** — `_from = node-1:1, _to = node-5:1`.

## Catalog and limitations

See the [SHOW reference](query-catalog.en.md#inspecting-the-schema) for columns and text formatting.

- Dropping a type preserves nodes, edges and properties. It removes the requirements imposed by that definition. If a stored view refers to the type by name, [drop the dependent view](query-catalog.en.md#drop) first.
- Recreating an **explicit** type with the same name does not restore earlier assignments. Recreating a computed type checks the current data again.
- `COPY` copies properties. Assign explicit types to the copy separately. Computed types depend on the copy's properties. `REWIRE` preserves explicit assignments on the edge. Deleting an object clears its assignments, including during a cascade.
- Types have no dedicated index. A type lookup may scan all nodes or all edges. A call to `TYPES` checks catalog definitions for each row. Keep the [work budget and deadline](configuration.en.md) in mind.

```text
SHOW TYPES
```

**Result** — three definitions named `ORDER`, `HIGHVALUE` and `DELIVERY`.

```text
DROP TYPE Order
```

**Result** — `action = DROP, kind = TYPE, name = ORDER`.

## Assigning a type to existing orders

Start this example with **another empty database**. The first two queries also work in 0.11. After an upgrade to 0.12, the existing definition remains a computed type. Switch to an explicit type if an object should keep its type after `kind` changes.

In a [selection-based write](query-writes.en.md), `MATCH` must bind the target of `ADD TYPE` or `REMOVE TYPE`. Each target is processed once, even if it matches several times. An error on any target rolls back the entire block. To rerun the query, use `IF NOT EXISTS` when assigning and `IF EXISTS` when removing a type.

For large numbers of orders, account for `query.write_max_rows`, `query.write_max_steps` and response size. Split the selection into disjoint ranges using `WHERE n._id >= $first AND n._id < $next` after `MATCH (n:OrderType)`. Pass the bounds as GraphIDs. Each block commits separately.

```text
CREATE TYPE OrderType ON NODE AS n
WHERE n.kind = 'order' (price decimal NOT NULL, due date)
```

**Result** — `action = CREATE, kind = TYPE, name = ORDERTYPE`.

```text
WRITE {
  CREATE NODE AS a SET kind = 'order', price = decimal(101);
  CREATE NODE AS b SET kind = 'order', price = decimal(75);
  CREATE NODE AS c SET kind = 'other';
}
```

**Result** — write succeeded, no rows returned.

```text
FROM TYPE(OrderType) AS n RETURN n
```

**Result** — two nodes bound to `n` with prices `101` and `75`.

```text
CREATE TYPE Order ON NODE EXPLICIT (price decimal NOT NULL, due date)
```

**Result** — `action = CREATE, kind = TYPE, name = ORDER`.

```text
WRITE {
  MATCH (n:OrderType)
  ADD IF NOT EXISTS TYPE Order TO n;
  RETURN n._id
}
```

**Result** — `(node-1:1)`, `(node-2:1)`.

Check for remaining objects without the new type.

```text
FROM TYPE(OrderType) AS n WHERE n IS NOT TYPE Order RETURN n._id
```

**Result** — 0 rows.

Removing the type by selection affects all matches, including assignments made before migration. Run this block only to undo the assignment.

```text
WRITE {
  MATCH (n:OrderType)
  REMOVE IF EXISTS TYPE Order FROM n;
  RETURN n._id
}
```

**Result** — `(node-1:1)`, `(node-2:1)`.
