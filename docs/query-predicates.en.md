# MDB Query predicates

[MDB Query reference](query.en.md) · [Expressions](query-expressions.en.md) · [Value types](attribute-types.en.md) · [Русский](query-predicates.md)

A **predicate** is a condition evaluated for a single row. `WHERE` and `HAVING` keep only rows for which the condition is true. In `CASE WHEN`, a true condition selects a branch. A `CHECK` constraint rejects a write only when the condition is explicitly false. A required property therefore also needs `NOT NULL`.

| What to check | Syntax |
|---|---|
| Which rows to search | [WHERE](#where) |
| How to combine conditions | [NOT, AND, OR, and parentheses](#logic-and-unknown-results) |
| Whether two values are equal or one is greater | [Comparisons](#comparisons) |
| Whether a key exists and has a value | [IS NULL, IS MISSING, HAS_PROPERTY](#property-existence) |
| Whether a value belongs to a set or range | [IN, BETWEEN](#lists-and-ranges) |
| Whether text matches a pattern | [CONTAINS, STARTS WITH, ENDS WITH, LIKE, REGEX](#string-matching) |
| Whether a connection or query result exists | [EXISTS](#testing-for-a-match) |
| Whether a list or a fragment's members satisfy a condition | [Quantifiers and sets](#quantifiers-and-sets) |
| Whether an entity belongs to a given type | [IS TYPE](#type-membership) |

The examples use the [route](model.en.md#create-a-route-in-one-transaction) created in an empty database with `machine_id = 1`. The direct Express edge has no `hours` property. The two legs inside the Express fragment have `hours` values of 4 and 6. To reproduce the IDs, start this chapter with a fresh copy of the route and run the commands in order.

## WHERE

`WHERE condition` filters the result of the current stage. Combine multiple checks in one stage with `AND` or `OR`. Each stage in a query can have its own `WHERE`.

A condition can reference only names already defined at that stage.

| Condition position | Row tested |
|---|---|
| After `FROM … AS a` | Source row before the search for connections |
| After `MATCH` | Each match found |
| After `OPTIONAL MATCH` | Each candidate match. If none pass, the original row is retained with NULL in the new columns |
| After `WITH` | Result of the intermediate projection, using its column names |
| After `UNWIND` or `CALL` | Row extended with a list element or a subquery result |

Use [HAVING](query-aggregation.en.md) to filter grouped results. Use [EACH WHERE](query-paths.en.md) to test each step of a path. See [query stages](query-pipeline.en.md) for the bindings available at the next stage.

```text
FROM NODE AS a WHERE a.name = 'Moscow'
MATCH (a)-[e]->(b) WHERE e.hours IS NOT NULL
RETURN a.name AS origin, b.name AS destination, e.hours
```

**Result** — `origin = Moscow`, `destination = Nizhny Novgorod`, `e.hours = 4`.

## Logic and unknown results

```ebnf
condition = conjunction { OR conjunction }
conjunction = term { AND term }
term = NOT term | "(" condition ")" | test
```

Comparisons and other tests take precedence over `NOT`, followed by `AND` and finally `OR`. Use parentheses to specify the order explicitly. An expression known to have type Bool, such as `TRUE` or `bool(n.active)`, can serve as a standalone condition. The type of an arbitrary property is unknown until the query reads it. For a Boolean property, write `WHERE n.active = TRUE`.

| A | B | NOT A | A AND B | A OR B |
|---|---|---|---|---|
| True | True | False | True | True |
| True | False | False | False | True |
| True | Unknown | False | Unknown | True |
| False | True | True | False | True |
| False | False | True | False | False |
| False | Unknown | True | False | Unknown |
| Unknown | True | Unknown | Unknown | True |
| Unknown | False | Unknown | False | Unknown |
| Unknown | Unknown | Unknown | Unknown | Unknown |

`NOT` leaves unknown unchanged. At runtime, `AND` can stop at the first false result and `OR` at the first true result. Syntax and constant types are checked before reading data. Use [nullable](attribute-types.en.md#null-and-nullable) to handle conversion errors.

```text
FROM EDGE AS e
RETURN e._id, e.hours,
       CASE WHEN e.hours > 4 THEN 'yes'
            WHEN NOT (e.hours > 4) THEN 'no'
            ELSE 'unknown' END AS long_leg
ORDER BY e._id
```

**Result** — `(edge-1:1, NULL, unknown)`, `(edge-2:1, 4, no)`, `(edge-3:1, 6, yes)`.

To include rows with a missing value, add `OR … IS NULL`.

```text
FROM EDGE AS e
WHERE e.hours IS NULL OR (e.hours >= 4 AND NOT (e.hours > 4))
RETURN e._id ORDER BY e._id
```

**Result** — `(edge-1:1)`, `(edge-2:1)`.

## Comparisons

```ebnf
comparison = scalar ( "=" | "!=" | "<>" | "<" | "<=" | ">" | ">=" ) scalar
```

| Condition | Meaning | Matching `hours` values |
|---|---|---|
| `e.hours = 4` | Equal to | 4 |
| `e.hours != 4`, `e.hours <> 4` | Not equal to | 6 |
| `e.hours < 6` | Less than | 4 |
| `e.hours <= 6` | Less than or equal to | 4, 6 |
| `e.hours > 4` | Greater than | 6 |
| `e.hours >= 4` | Greater than or equal to | 4, 6 |

Both sides accept scalar expressions. A comparison involving NULL, including `NULL = NULL`, evaluates to unknown. To compare objects, use their identifiers, as in `a._id <> b._id`. Rewrite chained comparisons such as `1 < x < 5` as `1 < x AND x < 5`.

If a dynamic field evaluates to a list, map, path or object, a scalar comparison returns `InvalidArgument`. This includes compared elements of `IN`, `BETWEEN` bounds, `NULLIF`, `MIN`, `MAX` and `ORDER BY` keys. The right-hand container of `IN` can still be a list. Unused branches remain unevaluated.

The operand types must match. If the types are known in advance, a mismatch causes a compile-time error, as in `6 = decimal(6)`. If a property's type is determined at read time, a mismatch yields unknown. To compare Int64 and Decimal, explicitly convert both numbers to a common type.

```text
FROM EDGE AS e
WHERE decimal(e.hours) * decimal('1.5') >= decimal(9)
RETURN e._id, e.hours
```

**Result** — `_id = edge-3:1`, `hours = 6`.

### Comparing GraphIDs

If one operand is known to be a GraphID, a string literal on the other side is parsed as a [canonical identifier](attribute-types.en.md#graphid). For parameters, use the typed `graphId` field or explicitly convert a string with `graph_id($text)`. Ordering is numeric, so `node-2:1` comes before `node-10:1`.

The compiler rejects malformed literals such as `'node-02:1'`.

```text
FROM NODE AS n
WHERE n._id >= 'node-2:1' AND n._id < 'node-4:1'
RETURN n._id, n.name ORDER BY n._id
```

**Result** — `(node-2:1, Kazan)`, `(node-3:1, Nizhny Novgorod)`.

## Property existence

```ebnf
value_test = value IS [ NOT ] NULL
key_test = property IS [ NOT ] MISSING
presence = HAS_PROPERTY "(" ( property | entity "," string_literal ) ")"
```

`IS NULL` checks whether the value is NULL. `IS MISSING` checks whether the key itself is absent. `HAS_PROPERTY(n.paid)` and `HAS_PROPERTY(n, 'paid')` are equivalent to `n.paid IS NOT MISSING`. The second form requires a string literal for the name. Key checks apply to user-defined properties on nodes, edges, and members. You cannot use `HAS_PROPERTY` on a system field such as `n._id`.

| State of `n.paid` | IS NULL | IS NOT NULL | IS MISSING | HAS_PROPERTY |
|---|---|---|---|---|
| Key absent | TRUE | FALSE | TRUE | FALSE |
| Set to NULL | TRUE | FALSE | FALSE | TRUE |
| Set to FALSE | FALSE | TRUE | FALSE | TRUE |

`SET paid = NULL` keeps the key. `REMOVE n.paid` deletes the key, after which reading the property returns NULL. For `UPDATE` and `REMOVE`, use the ID returned when you created the node.

```text
WRITE {
  CREATE NODE AS n SET paid = NULL, active = FALSE;
  RETURN n._id
}
```

**Result** — `node-4:1`.

```text
FROM NODE AS n
WHERE n.paid IS NULL AND n.paid IS NOT MISSING
  AND HAS_PROPERTY(n.paid) AND HAS_PROPERTY(n, 'active')
  AND n.active IS NOT NULL AND n.archived IS MISSING
RETURN n._id, n._properties
```

**Result** — `_id = node-4:1, _properties = {active = FALSE, paid = NULL}`.

```text
WRITE {
  MATCH (n) WHERE n._id = 'node-4:1' AND HAS_PROPERTY(n.paid)
  UPDATE n SET paid = TRUE;
  RETURN n._id, n.paid
}
```

**Result** — `_id = node-4:1`, `paid = TRUE`.

```text
WRITE {
  LET n = NODE('node-4:1');
  REMOVE n.paid;
  RETURN n._id, n.paid
}
```

**Result** — `_id = node-4:1`, `paid = NULL`.

## Lists and ranges

### BETWEEN

`x [NOT] BETWEEN lo AND hi` includes both endpoints in the range. The positive form means `x >= lo AND x <= hi`. The bounds stay in the order given. If the first exceeds the second, no concrete value of the same type falls within the range. `NOT BETWEEN` negates the entire condition.

The first `AND` separates the bounds. If one bound is NULL and the other already excludes the value, the result is false. If the other bound allows the value, the result is unknown.

```text
FROM EDGE AS e
WHERE e.hours BETWEEN 4 AND 6 AND e.hours NOT BETWEEN 5 AND 7
RETURN e._id, e.hours
```

**Result** — `_id = edge-2:1`, `hours = 4`.

### IN

```ebnf
test = scalar [ NOT ] IN source
source = "(" scalar { "," scalar } ")" | list | parameter
       | MEMBERS "(" fragment ")" | "(" query_with_FROM ")"
```

| Right-hand side | Rule |
|---|---|
| `(4, 6)` | One or more scalar expressions. Empty parentheses are invalid |
| `[4, 6]` | A list. Empty lists and expressions that evaluate to a list are valid |
| `$values` | A `list` parameter. A list of identifiers can also use `graphIds` |
| `MEMBERS(f)` | Searches for a GraphID among the direct members of a fragment |
| `(FROM … RETURN …)` | A [subquery](query-subqueries.en.md) with one scalar column. It can reference the outer row |

`IN` looks for an equality comparison that evaluates to true. The first match yields TRUE. If there is no match and at least one comparison yields unknown, the result is unknown. If all comparisons are false or the list is empty, the result is FALSE. `NOT IN` swaps TRUE and FALSE and preserves unknown.

| Condition | Result |
|---|---|
| `4 IN (4, NULL)` | TRUE |
| `6 IN (4, NULL)` | Unknown |
| `6 NOT IN (4, NULL)` | Unknown |
| `NULL IN []` | FALSE |
| `6 NOT IN []` | TRUE |

When matching a GraphID, the compiler converts string literals in parenthesized sequences and list literals to GraphID values. Elements in a list parameter retain the types supplied.

```text
FROM EDGE AS e
WHERE e.hours IN (4, 6) AND e.hours NOT IN [6, 8]
RETURN e._id
```

**Result** — `edge-2:1`.

```text
FROM NODE AS n
WHERE n._id IN MEMBERS(FRAGMENT('fragment-1:1'))
  AND n._id IN ['node-1:1', 'node-2:1']
RETURN n.name ORDER BY n.name
```

**Result** — `(Kazan)`, `(Moscow)`.

To use `n._id IN $ids`, supply the [parameters](query.en.md#passing-values-from-an-application) in `graphIds` format.

```json
{"ids":{"graphIds":{"ids":["node-1:1","node-2:1"]}}}
```

```text
FROM NODE AS n
WHERE n._id IN (FROM EDGE AS e WHERE e.hours >= 6 RETURN e._to)
RETURN n.name
```

**Result** — `Kazan`.

## String matching

```ebnf
test = string [ NOT ] ( CONTAINS string
     | ( STARTS | ENDS ) WITH string
     | ( LIKE | REGEX ) pattern )
```

Matching is case-sensitive by default. NULL and incompatible dynamic types yield unknown. The left operand must be a string. The first three operators accept any string expression on the right, including a property of another entity. The empty string is a substring, prefix, and suffix of every string.

| Condition | Test | Matches in the route |
|---|---|---|
| `n.name CONTAINS 'sc'` | Substring | Moscow |
| `n.name STARTS WITH 'Niz'` | Prefix | Nizhny Novgorod |
| `n.name ENDS WITH 'zan'` | Suffix | Kazan |
| `n.name LIKE 'M_sc%'` | Entire string matches the pattern | Moscow |
| `n.name REGEX 'osc'` | A regular expression matches part or all of the string | Moscow |

To negate a test, use `NOT CONTAINS`, `NOT STARTS WITH`, `NOT ENDS WITH`, `NOT LIKE`, or `NOT REGEX`.

For `LIKE` and `REGEX`, supply the pattern as a literal or a string parameter. The server compiles it before reading data. An invalid pattern aborts the query even if the result set would be empty. Only JSON escaping rules apply to parameters in JSON.

```text
FROM NODE AS n
WHERE (n.name CONTAINS 'sc' OR n.name STARTS WITH 'Niz')
  AND n.name NOT ENDS WITH 'rod'
RETURN n.name
```

**Result** — `Moscow`.

### LIKE

The pattern must match the entire string. `_` matches one Unicode code point and `%` matches zero or more code points. Both can match a newline. A period and square brackets match themselves.

```text
FROM NODE AS n
WHERE n.name LIKE 'M_sc%' AND n.name NOT LIKE '% %'
RETURN n.name
```

**Result** — `Moscow`.

To match a literal `%` or `_`, prefix it with a backslash. In a query string literal, double the backslash itself. An incomplete escape at the end of a pattern causes a compile-time error.

```text
FROM NODE('node-1:1') AS n
WHERE '10%' LIKE '10\\%' AND 'code_1' LIKE 'code\\_1'
RETURN n._id
```

**Result** — `node-1:1`.

### REGEX

`REGEX` uses Go regular expression syntax. A partial match is sufficient. Use the anchors `^` and `$` to match the entire string and the flag `(?i)` to ignore case. Backreferences, lookahead, and lookbehind are unsupported.

```text
FROM NODE AS n
WHERE n.name REGEX '(?i)^(moscow|kazan)$'
  AND n.name NOT REGEX 'osc'
RETURN n.name
```

**Result** — `Kazan`.

## Testing for a match

| Form | When it returns TRUE |
|---|---|
| `EXISTS { MATCH … }` | A match starts from an already bound node or fragment |
| `EXISTS { FROM … RETURN … }` | The subquery returns at least one row, even if it contains NULL |
| `EXISTS { IN FRAGMENT f { MATCH … } }` | A match exists within the fragment |

`EXISTS` checks whether any match exists, regardless of the number of matches. `NOT EXISTS` is true when there are no matches. Local names are unavailable outside the block. For details, see [subqueries](query-subqueries.en.md) and [patterns within a fragment](query-fragment-patterns.en.md).

```text
FROM NODE AS n
WHERE EXISTS { MATCH (n)-[e]->(b) WHERE e.hours = 4 }
  AND NOT EXISTS { FROM EDGE AS r WHERE r._to = n._id RETURN r._id }
RETURN n.name
```

**Result** — `Moscow`.

## Quantifiers and sets

A single `WHERE` can test individual elements, compare membership sets, and search for connections. In `f CONTAINS ALL …`, the left operand is a fragment and the right operand is a set of members. In `n.name CONTAINS …`, the test looks for a substring.

- [ANY, ALL, NONE, SINGLE](query-lambdas.en.md) test a condition on individual elements.
- [CONTAINS ALL, ANY, NONE, EXACTLY, SUBSET OF, INTERSECTS](query-sets.en.md) compare sets.
- [CONTAINS PATTERN](query-fragment-patterns.en.md) checks whether nodes and edges occur together in the specified pattern.

```text
FROM FRAGMENT AS f
WHERE f CONTAINS ALL ['node-1:1', 'node-2:1']
  AND ANY(id IN MEMBERS(f) WHERE id = 'edge-2:1')
  AND f CONTAINS PATTERN { (a)-[e {hours:4}]->(b) }
RETURN f._id
```

**Result** — `fragment-1:1`.

## Type membership

`entity IS [NOT] TYPE Name` checks the [explicit or computed membership](query-types.en.md) of a node or edge in a type. For an existing object, `IS NOT TYPE` negates `IS TYPE`. An object belongs to a computed type only when the defining condition is true. If the object itself is NULL, both tests yield unknown. When the entity kind is known in advance, the compiler rejects a type defined for a different kind.

Register the type name with `CREATE TYPE`. `DROP TYPE` removes the definition and keeps the objects.

```text
CREATE TYPE LongLeg ON EDGE AS e WHERE e.hours >= 6 (hours int NOT NULL)
```

**Result** — `action = CREATE`, `kind = TYPE`, `name = LONGLEG`.

```text
FROM EDGE AS e
WHERE e IS TYPE LongLeg
RETURN e._id, TYPES(e) AS names
```

**Result** — `_id = edge-3:1, names = ['LONGLEG']`.

```text
DROP TYPE LongLeg
```

**Result** — `action = DROP`, `kind = TYPE`, `name = LONGLEG`.
