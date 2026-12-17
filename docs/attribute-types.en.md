# Attribute types in MDB Query

[MDB Query reference](query.en.md) · [Expressions](query-expressions.en.md) · [Predicates](query-predicates.en.md) · [Русский](attribute-types.md)

A **scalar** is a single value, such as an integer, a date, or a GraphID. Nodes and edges store the type of each property alongside its value. A property with the same name can have different types on different nodes. To restrict its type across a group of objects, define an [entity type](query-types.en.md) or a [constraint](query-catalog.en.md#property-constraints).

- [Constructors and value types](#constructors-and-comparisons)
- [All direct conversions](#conversion-table)
- [Numbers](#numbers) · [Date and time](#date-and-time) · [Identifiers](#graphid) · [Strings, bytes, and Booleans](#strings-bytes-and-booleans)
- [Conversion errors and NULL](#null-and-nullable) · [Writing and searching](#writing-and-searching) · [gRPC parameters](#grpc-and-compatibility)

The read examples use the [route](model.en.md#create-a-route-in-one-transaction) created in an empty database with `machine_id = 1`. The source `NODE('node-1:1')` supplies one row for evaluating expressions. If the node is missing, the query returns zero rows.

## Constructors and comparisons

```ebnf
constructor = type "(" scalar_expression ")" | ( FLOAT | FLOAT64 | DECIMAL ) "(" fraction ")"
type = INT | INT64 | FLOAT | FLOAT64 | DECIMAL | BOOL | STRING | BYTES
    | DATE | DATETIME | DURATION | GRAPH_ID
fraction = [ "-" ] digits "." digits
```

A constructor takes one argument. This can be a literal, a parameter, a property, a field in a batch row, or the result of another scalar expression. Function names are case-insensitive. In `SET` and comparisons, enclose strings in single quotes. To return a string constant in its own column, use `RETURN string('text') AS label`. The `decimal`, `float`, and `float64` constructors accept unquoted fractional literals directly.

| Scalar | Example | Meaning and ascending sort order |
|---|---|---|
| GraphID | `graph_id('node-2:1')` | Object kind, object number, machine number |
| Int64 | `-7`, `int('123')`, `int64(0)` | Signed 64-bit integer |
| String | `string(123)` | Lexicographic order of UTF-8 bytes |
| Bool | `TRUE`, `FALSE`, `bool(1)` | `FALSE < TRUE` |
| Float64 | `float64(3.14)`, `float('1e-5')` | Finite double-precision number |
| Decimal | `decimal('199.90')` | Exact decimal value, compared numerically |
| Date | `date('2026-01-01')` | Calendar date |
| Datetime | `datetime('2026-01-01T00:00:00Z')` | Instant in UTC |
| Duration | `duration('2h30m')` | Signed duration in nanoseconds |
| Bytes | `bytes('abc')` | Lexicographic order of unsigned bytes |
| NULL | `NULL` | No value. Sorts last in both directions |

When a property holds values of different types, `ORDER BY … ASC` uses the type order in the table. [Comparisons](query-predicates.en.md) across types do not use this ordering. The compiler reports an error if both types are known and incompatible. If a property has a dynamic type, a type mismatch makes the condition evaluate to unknown.

Queries can return lists, maps, nodes, edges, fragments, and paths. Each property can store only a scalar. The map in `SET {price: 5, name: 'ticket'}` specifies **two** assignments.

## Conversion table

The first column gives the target type. The middle column lists all **other** types the constructor accepts. A value already of the target type passes through unchanged. Every constructor returns NULL for a NULL argument. All other combinations cause a conversion error.

| Call | Accepted inputs | Requirement or result |
|---|---|---|
| `int(x)`, `int64(x)` | String, Float64, Decimal, Duration | Integer within the Int64 range. For Duration, the number of nanoseconds |
| `float(x)`, `float64(x)` | String, Int64, Decimal | Finite Float64, possibly rounded |
| `decimal(x)` | String, Int64, Float64 | Plain decimal notation |
| `bool(x)` | String, Int64 | Strings `true`, `false`, `1`, `0` or integers 1 and 0 |
| `string(x)` | Any scalar | Text representation. Bytes must contain valid UTF-8 |
| `bytes(x)` | String | Bytes of the original string |
| `date(x)` | String, Datetime | UTC calendar date for Datetime |
| `datetime(x)` | String, Date | Midnight UTC for Date |
| `duration(x)` | String, Int64 | Time units parsed from a string or a count of nanoseconds |
| `graph_id(x)` | String | Identifier in canonical text form |

Conversions are explicit. MDB Query never selects an intermediate type automatically. To convert Bool to 1 or 0, use `CASE WHEN … THEN 1 ELSE 0 END`.

## Numbers

- `int` and `int64` are equivalent. The range is −9223372036854775808 to 9223372036854775807. A string must contain a base-10 integer with an optional sign. `int('2.0')` raises an error, while `int(decimal('2.0'))` returns 2. A nonzero fractional part causes an error.
- `float` and `float64` are equivalent. Use a string for exponential notation. NaN and infinities are invalid. Conversion to Float64 can lose precision, for example with integers outside ±2⁵³.
- `decimal` accepts digits with an optional sign and fractional part. A decimal point requires digits on both sides. Exponents are invalid. The constructor strips leading zeros from the integer part and trailing zeros from the fractional part, and converts `-0` to `0`. For monetary amounts, pass the original digits directly to Decimal. Converting from Float64 cannot restore lost digits.

See [arithmetic](query-expressions.en.md#arithmetic) for the rules on division, overflow, and rounding.

```text
FROM NODE('node-1:1') AS n
RETURN int64('-7') AS signed, int(decimal('2.00')) AS whole,
       float('1e-5') AS small, float64(1.25) AS ratio,
       decimal('-0012.3400') AS exact, nullable(int(float(2.5))) AS fraction
```

**Result** — `signed = -7`, `whole = 2`, `small = 0.00001`, `ratio = 1.25`, `exact = -12.34`, `fraction = NULL`.

## Date and time

`date` checks that the input is a valid calendar date in `YYYY-MM-DD` format. `datetime` accepts RFC 3339 timestamps with a required `Z` or `±HH:MM` offset. Use a decimal point followed by up to nine digits for fractional seconds. The constructor normalizes the timestamp to UTC **before** extracting the date, so the day of the month may change.

```text
FROM NODE('node-1:1') AS n
RETURN datetime('2026-01-01T01:15:00+03:00') AS instant,
       date(datetime('2026-01-01T01:15:00+03:00')) AS utc_day,
       datetime(date('2026-01-01')) AS midnight
```

**Result** — `instant = 2025-12-31T22:15:00Z`, `utc_day = 2025-12-31`, `midnight = 2026-01-01T00:00:00Z`.

`duration` uses Go's duration syntax. It accepts a sign, fractional values, and sequences of values with units `ns`, `us` or `µs`, `ms`, `s`, `m`, and `h`. Use `24h` for a day. An unquoted number specifies nanoseconds. A nonzero value in a string requires a unit. For arithmetic, convert durations to Int64 and convert the result back to Duration if needed.

```text
FROM NODE('node-1:1') AS n
RETURN int(duration('1.5s')) AS ns, duration(1000000000) AS span,
       string(duration('-2h30m')) AS formatted
```

**Result** — `ns = 1500000000`, `span = 1s`, `formatted = -2h30m0s`.

## GraphID

The `kind-number:machine` format is case-sensitive. For graph objects, use `node`, `edge`, or `fragment`. Object numbers range from 1 to 4294967294 and machine numbers from 1 to 254. Leading zeros are invalid. GraphID also recognizes the internal kind `attribute`, which has no independent read source in MDB Query.

`graph_id(text)` validates the format without accessing the graph. The expression `NODE(id)` looks up a node and returns NULL if it is missing. The type of `n._id` is GraphID and the type of `string(n._id)` is String. Assigning a GraphID to a property does not create an edge.

```text
FROM NODE('node-1:1') AS n
RETURN n._id AS current_id, string(n._id) AS label,
       graph_id('node-42:1') AS target_id, NODE('node-42:1') AS target
```

**Result** — `current_id = node-1:1`, `label = 'node-1:1'`, `target_id = node-42:1`, `target = NULL`.

## Strings, bytes, and Booleans

`string` returns UTF-8 text. `bytes` encodes a string as a sequence of UTF-8 bytes. In query text, `bytes('YQ==')` contains four bytes. In the JSON parameter `{"bytesValue":"YQ=="}`, the same Base64 string represents a single byte, `a`.

`bool` accepts `true` and `false` in any combination of uppercase and lowercase ASCII letters. The values `2`, `'yes'`, and `' true '` cause conversion errors.

```text
FROM NODE('node-1:1') AS n
RETURN string(bytes(n.name)) AS city, LENGTH(bytes(n.name)) AS octets,
       bool('TrUe') AS active, bool(0) AS hidden_flag, string(FALSE) AS flag_text
```

**Result** — `city = Moscow`, `octets = 6`, `active = TRUE`, `hidden_flag = FALSE`, `flag_text = 'false'`.

## NULL and nullable

`nullable(expr)` replaces the result of each failed **conversion inside** the expression with NULL. Arithmetic and parameter parsing errors abort the query.

| Situation | Behavior |
|---|---|
| `int('abc')` | `InvalidArgument` error |
| `nullable(int('abc'))` | NULL |
| `int(nullable('abc'))` | Error. The conversion occurs outside `nullable` |
| `nullable(1 / 0)` | Division by zero error |
| A parameter is missing or its value has an invalid format for the specified type | Error before expression evaluation |

On a write, `SET paid = NULL` keeps the key. `REMOVE n.paid` deletes it. Both satisfy `n.paid IS NULL`. Use [IS MISSING and HAS_PROPERTY](query-predicates.en.md#property-existence) to distinguish them. You cannot change a property's concrete type directly. After you set the property to NULL or remove it, the next non-NULL value determines its type. Existing schema rules still apply to the result of the write.

```text
FROM NODE('node-1:1') AS n
RETURN int(NULL) AS absent, nullable(date('2026-02-30')) AS invalid_day,
       COALESCE(nullable(int(n.name)), 0) AS fallback
```

**Result** — `absent = NULL`, `invalid_day = NULL`, `fallback = 0`.

## Writing and searching

Run these queries in sequence. Constructors in `SET` specify property types. In `WHERE` they specify the types of the values used in comparisons.

```text
WRITE {
  CREATE NODE AS n SET code = int('123'), active = bool('true'),
    price = decimal('199.90'), due = date('2026-01-01'),
    paid = nullable(date('2026-02-30'));
  RETURN n
}
```

**Result** — `node-4:1 {active = TRUE, code = 123, due = 2026-01-01, paid = NULL, price = 199.9}`.

```text
FROM NODE AS n
WHERE n.active = TRUE AND n.price < decimal(200)
  AND n.due >= date('2026-01-01') AND n.paid IS NULL
RETURN n.code, n.price, n.due, n.paid
ORDER BY n.due
```

**Result** — `code = 123`, `price = 199.9`, `due = 2026-01-01`, `paid = NULL`.

## gRPC and compatibility

For each [query parameter](grpc.en.md), select one field of `QueryParameter`. Scalar cells in `rowBatch` use the same formats. In JSON, send Int64 values as strings to preserve precision.

| Value | JSON field and example |
|---|---|
| GraphID | `{"graphId":"node-1:1"}` |
| Int64 | `{"integerValue":"42"}` |
| String | `{"stringValue":"Moscow"}` |
| Bool | `{"boolValue":true}` |
| Float64 | `{"floatValue":1.25}` |
| Decimal | `{"decimalValue":"19.95"}` |
| Date | `{"dateValue":"2026-01-01"}` |
| Datetime | `{"datetimeValue":"2026-01-01T00:00:00Z"}` |
| Duration | `{"durationValue":"5m"}` |
| Bytes | `{"bytesValue":"YQ=="}` |
| NULL | `{"null":true}` |

To return NULL for an invalid date, pass `{"stringValue":"2026-02-30"}` as the `raw` parameter and call `nullable(date($raw))`. Passing the same string through `dateValue` aborts the query during parameter parsing. A batch column of any type accepts NULL unless the value identifies the target of an operation.

In a `QueryValue` response, the integer field is named `integer`. The identifier appears as `graphId` or `graphIdText` depending on the format. String and Int64 records retain their previous storage format for compatibility with older databases. Upgrade the server, replicas, and clients before writing new types.
