# MDB Query expressions

[MDB Query reference](query.en.md) · [Scalar types and conversions](attribute-types.en.md) · [Predicates](query-predicates.en.md) · [Русский](query-expressions.md)

An expression computes a value from the current row. `n.name` reads a property, `LENGTH(n.name)` computes its length, and `LENGTH(n.name) >= 5` filters rows by length. To return a condition's result in a separate column, use `CASE WHEN … THEN TRUE ELSE FALSE END`. An unknown result takes the `ELSE` branch.

| What you need | Section |
|---|---|
| Arithmetic, sign, remainder, rounding | [Arithmetic](#arithmetic) · [ABS and ROUND](#abs-and-round) |
| First matching branch, NULL replacement, safe division | [CASE](#case) · [COALESCE](#coalesce) · [NULLIF](#nullif) |
| String case and value length | [LOWER and UPPER](#lower-and-upper) · [LENGTH](#length) |
| Date and time components | [YEAR, MONTH, DAY, HOUR, MINUTE, SECOND](#date-and-time) |
| A saved formula | [User-defined functions](#user-defined-functions) |

The read examples use the [route](model.en.md#create-a-route-in-one-transaction) created in an empty database with `machine_id = 1`. In this graph, `node-1:1` is Moscow. Run the commands in the last two sections in the order shown, as they modify the database.

## Computed values

In the [language grammar](metagraph-query.en.ebnf), `Expression` covers scalar expressions as well as references to objects, collections, and paths. Each context has its own restrictions.

| Context | What gets evaluated |
|---|---|
| `WHERE`, `WHEN`, `HAVING` | A [predicate](query-predicates.en.md) that evaluates to true, false, or unknown |
| `RETURN`, `WITH` | Output columns. Give each formula a unique name with `AS` |
| `SET` | The scalar value to write to a property. You can read the current properties of bound objects |
| `ORDER BY` | A sort key. You can reference an output column by name |
| `GROUP BY` | A grouping key. See [grouping](query-aggregation.en.md) for aggregate rules |
| Property map in `MATCH` | A constant or parameter. To match a computed value, move the comparison to `WHERE` |

Without grouping or `DISTINCT`, each input row produces a separate result. Other expressions in the same `RETURN` list cannot reference a column name defined in that list. Use [WITH](query-pipeline.en.md) to reuse a value.

```text
FROM NODE AS n
WHERE LENGTH(n.name) >= 5
RETURN n.name, LENGTH(n.name) AS letters
ORDER BY letters DESC, n.name
```

**Result** — `(Nizhny Novgorod, 15)`, `(Moscow, 6)`, `(Kazan, 5)`.

## Arithmetic

```ebnf
sum = product { ( "+" | "-" ) product }
product = operand { ( "*" | "/" | "%" ) operand }
operand = "-" operand | "(" sum ")" | numeric_expression
```

Unary minus has the highest precedence, followed by multiplication, division, and remainder, then addition and subtraction. Operators with the same precedence evaluate from left to right. `a - b - c` means `(a - b) - c`.

| Form | Accepts | Returns |
|---|---|---|
| `-x` | Int64, Float64, Decimal | Negated value of the same type |
| `x + y`, `x - y`, `x * y` | Two numbers of the same type | Sum, difference, or product of the same type |
| `x / y` | Two numbers of the same type | Quotient of the same type, subject to the rules below |
| `x % y` | Two Int64 values | Int64. A nonzero remainder has the sign of the dividend |

Both operands must have the same numeric type. For example, to multiply a Decimal by an integer, use `decimal(2) * decimal(3)`. Incompatible types cause a compile-time error if both types are known. For dynamic types, the error occurs when the query reads the row.

- **Int64** division truncates toward zero. Overflow causes an error, including when negating the minimum Int64 value or dividing it by −1.
- **Float64** may have rounding errors in the last digits. The result must be finite.
- **Decimal** preserves precision in addition, subtraction, and multiplication. Division rounds the quotient to 18 decimal places, with ties rounded away from zero. Trailing fractional zeros are removed.

A valid operation involving NULL returns NULL. If both operands are numbers and the divisor is zero, `/` and `%` raise an error. Use [NULLIF](#nullif) to replace a zero divisor with NULL. `nullable` handles only [conversion](attribute-types.en.md#null-and-nullable) errors.

```text
FROM NODE('node-1:1') AS n
RETURN 2 + 3 * 4 AS ordinary, (2 + 3) * 4 AS grouped,
       12 / 3 / 2 AS sequential, -(2 + 3) AS negative,
       -7 / 2 AS quotient, -7 % 2 AS remainder
```

**Result** — `ordinary = 14`, `grouped = 20`, `sequential = 2`, `negative = -5`, `quotient = -3`, `remainder = -1`.

```text
FROM NODE('node-1:1') AS n
RETURN 2 / 3 AS whole, float(2) / float(3) AS approx,
       decimal(2) / decimal(3) AS fraction, decimal('0.1') + decimal('0.2') AS amount
```

**Result** — `whole = 0`, `approx = 0.6666666666666666`, `fraction = 0.666666666666666667`, `amount = 0.3`.

## Choosing a value

The results of `CASE` branches and the arguments to `COALESCE` and `NULLIF` must be compatible. Concrete types known at compile time must match. For example, convert Int64 and Decimal to a common type. NULL is compatible with any scalar. If a property has a dynamic type, the result type may vary by row.

The compiler checks syntax, names, and compatibility of known types even in branches that execution skips.

### CASE

```ebnf
choice = CASE branch { branch } [ ELSE value ] END
branch = WHEN condition THEN value
```

`CASE` checks conditions from top to bottom and returns the value of the first branch whose condition is true. A false or unknown result advances to the next `WHEN`. If no condition is true, `CASE` returns the `ELSE` value, or NULL if there is no `ELSE`. Evaluation stops at the selected branch even if its value is NULL.

Each `WHEN` requires a complete condition, as in `CASE WHEN n.x = 1 THEN … WHEN n.x = 2 THEN … END`.

```text
FROM EDGE AS e
RETURN e._id,
       CASE WHEN e.hours IS MISSING THEN 'direct service'
            WHEN e.hours >= 6 THEN 'long leg'
            ELSE 'short leg' END AS segment,
       CASE WHEN e.hours > 0 THEN e.hours * 60 END AS minutes
ORDER BY e._id
```

**Result** — `(edge-1:1, direct service, NULL)`, `(edge-2:1, short leg, 240)`, `(edge-3:1, long leg, 360)`.

### COALESCE

`COALESCE(x, …)` takes one or more arguments. It evaluates them from left to right until it finds a non-NULL value. Zero, FALSE, and the empty string all count as values. If all arguments evaluate to NULL, the result is NULL.

```text
FROM NODE('node-1:1') AS n
RETURN COALESCE(n.title, n.name, 'untitled') AS label,
       COALESCE(0, 5) AS zero_value, COALESCE(1, int('error')) AS first_value
```

**Result** — `label = Moscow`, `zero_value = 0`, `first_value = 1`.

### NULLIF

`NULLIF(x, y)` compares two scalar arguments. It returns NULL if `x` is NULL or if both arguments have the same type and value. Otherwise, it returns `x`, including when the second argument is NULL.

The expression `x / NULLIF(y, 0)` keeps rows where the quotient is undefined. Use `WHERE y <> 0` to exclude those rows.

```text
FROM NODE('node-1:1') AS n
RETURN 10 / NULLIF(0, 0) AS protected, 10 / NULLIF(2, 0) AS quotient,
       NULLIF(4, NULL) AS retained
```

**Result** — `protected = NULL`, `quotient = 5`, `retained = 4`.

## Built-in functions

The functions in this section return NULL for NULL input. An argument of an unsupported concrete type causes an error. A scalar function processes one value or one pair of values at a time. See [aggregates](query-aggregation.en.md) for functions that combine rows.

### ABS and ROUND

| Signature | Result |
|---|---|
| `ABS(x)` | Absolute value, preserving the numeric type. The minimum Int64 value causes an overflow |
| `ROUND(x)` | Value rounded to the nearest integer, preserving the numeric type |
| `ROUND(x, digits)` | Value rounded to `digits` decimal places. The precision must be an Int64 from 0 to 308 |

`ROUND` rounds ties away from zero. For Float64, rounding depends on the actual binary value. For Int64, any valid precision leaves the value unchanged.

```text
FROM NODE('node-1:1') AS n
RETURN ABS(-3) AS magnitude, ROUND(float(2.5)) AS units,
       ROUND(decimal('-1.235'), 2) AS rounded, ROUND(17, 2) AS unchanged
```

**Result** — `magnitude = 3`, `units = 3`, `rounded = -1.24`, `unchanged = 17`.

### LOWER and UPPER

`LOWER(s)` and `UPPER(s)` return a String in lowercase and uppercase, respectively. They use locale-independent Unicode rules.

For a case-insensitive comparison, apply the same function to both operands.

```text
FROM NODE AS n WHERE LOWER(n.name) = 'moscow'
RETURN n.name, LOWER(n.name) AS folded, UPPER(n.name) AS capitals
```

**Result** — `name = Moscow`, `folded = moscow`, `capitals = MOSCOW`.

### LENGTH

`LENGTH(x)` returns an Int64. The argument type determines what it counts.

| Input | What LENGTH counts |
|---|---|
| String | Unicode code points, including spaces and combining marks |
| Bytes | Bytes |
| List | Top-level elements, including NULLs and duplicates |
| [Path](query-paths.en.md) | Edges in the path |
| `MEMBERS(f)` | Direct members of the fragment, as in `SIZE(MEMBERS(f))` |

```text
FROM NODE('node-1:1') AS n
RETURN LENGTH('café') AS letters, LENGTH(bytes('café')) AS octets,
       LENGTH([1, NULL, 1]) AS items, LENGTH(MEMBERS(FRAGMENT('fragment-1:1'))) AS members_total
```

**Result** — `letters = 4`, `octets = 5`, `items = 3`, `members_total = 5`.

```text
FROM NODE('node-1:1') AS a
MATCH p = ACYCLIC (a)-->{1,2}(b)
WHERE b.name = 'Kazan'
RETURN LENGTH(p) AS hops ORDER BY hops
```

**Result** — `(1)`, `(2)`.

### Date and time

These functions return Int64. For Datetime, they extract components **after conversion to UTC**.

| Call | Accepted type | Value |
|---|---|---|
| `YEAR(t)` | Date, Datetime | Year |
| `MONTH(t)` | Date, Datetime | Month from 1 to 12 |
| `DAY(t)` | Date, Datetime | Day of the month from 1 to 31 |
| `HOUR(t)` | Datetime | Hour from 0 to 23 |
| `MINUTE(t)` | Datetime | Minute from 0 to 59 |
| `SECOND(t)` | Datetime | Whole seconds from 0 to 59 |

```text
FROM NODE('node-1:1') AS n
WITH datetime('2026-01-01T01:15:30.456+03:00') AS t
RETURN YEAR(t) AS yyyy, MONTH(t) AS mm, DAY(t) AS dd,
       HOUR(t) AS hh, MINUTE(t) AS mi, SECOND(t) AS ss
```

**Result** — `yyyy = 2025`, `mm = 12`, `dd = 31`, `hh = 22`, `mi = 15`, `ss = 30`.

## Expressions in SET

Assignments run in order. Each expression sees the result of the previous assignment, even within a single `SET`.

An error in any computation rolls back the entire [write block](write.en.md), including earlier rows in a `WRITE FOR` batch.

```text
WRITE {
  CREATE NODE AS n SET qty = 2, price = decimal('19.95');
  UPDATE n SET qty = n.qty + 1, total = n.price * decimal(n.qty);
  RETURN n.qty, n.total
}
```

**Result** — `qty = 3`, `total = 59.85`.

## User-defined functions

```ebnf
definition = CREATE FUNCTION name "(" [ argument { "," argument } ] ")" AS scalar_expression
call = name "(" [ value { "," value } ] ")"
```

MDB Query stores the definition in the [catalog](query-catalog.en.md). Function names are case-insensitive and argument names are case-sensitive. The body can reference arguments, constants, and previously defined scalar functions. Direct access to the graph, external parameters, and recursion are prohibited. Each argument is evaluated once per call. The body uses the calling query's work budget.

```text
CREATE FUNCTION line_total(price, qty) AS decimal(price) * decimal(qty)
```

**Result** — `action = CREATE`, `kind = FUNCTION`, `name = LINE_TOTAL`.

```text
FROM NODE AS n WHERE n.qty IS NOT NULL
RETURN n.qty, line_total(n.price, n.qty) AS calculated, n.total AS stored
```

**Result** — `qty = 3`, `calculated = 59.85`, `stored = 59.85`.

```text
DROP FUNCTION line_total
```

**Result** — `action = DROP`, `kind = FUNCTION`, `name = LINE_TOTAL`.
