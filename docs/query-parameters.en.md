# Query parameters

[MDB Query reference](query.en.md) · [gRPC API](grpc.en.md) · [Sample data](model.en.md#create-a-route-in-one-transaction) · [Русский](query-parameters.md)

[Scalars](#scalar-values) · [IDs](#graphid-and-graphids) · [Collections](#list-and-mapvalue) · [Write batches](#rowbatch) · [Errors](#parameter-errors)

## Naming and passing parameters

```ebnf
parameter = "$" ( latin_letter | "_" ) { latin_letter | "_" | digit }
```

Write `$city` in the query and `city` in the parameter map. Names are case-sensitive. Every occurrence of the same parameter shares one typed value. You can run the same query text with different sets of values.

A parameter supplies only a value. Specify field, source, and type names in the query text. In single quotes, `'$city'` is an ordinary string.

**In Workspace**, paste the following object into the Parameters field. Replace the entire object for each subsequent example. In a [gRPC request](grpc.en.md#example-request-and-response), put the same object in `typedParameters` and the query in `text`.

```json
{
  "city": {"stringValue":"Moscow"},
  "hours": {"integerValue":"4"}
}
```

```text
FROM NODE AS a WHERE a.name = $city
MATCH (a)-[e]->(b) WHERE e.hours >= $hours
RETURN b.name AS destination, e.hours AS travel
```

**Result** — `destination = Nizhny Novgorod`, `travel = 4`.

## Scalar values

Choose exactly one variant per parameter. The table shows the **value of a single map entry** in ProtoJSON.

| Type | Representation | Use |
|---|---|---|
| GraphID | `{"graphId":"node-1:1"}` | `NODE($id)`, comparison with `_id` |
| String | `{"stringValue":"Moscow"}` | Text, including untrusted user input |
| Int64 | `{"integerValue":"4"}` | Integer arithmetic, `LIMIT`, `OFFSET` |
| Float64 | `{"floatValue":1.25}` | Floating-point number |
| Decimal | `{"decimalValue":"19.95"}` | Exact decimal value |
| Bool | `{"boolValue":false}` | Boolean condition |
| Date | `{"dateValue":"2026-03-19"}` | Calendar date |
| Datetime | `{"datetimeValue":"2026-03-19T12:15:00Z"}` | Timestamp with a time zone |
| Duration | `{"durationValue":"1h30m"}` | Time interval |
| Bytes | `{"bytesValue":"YWJj"}` | The bytes of `abc` encoded in Base64 |
| NULL | `{"null":true}` | Explicit NULL |

The quotes around `"4"` in `integerValue` preserve the precision of a 64-bit integer in JSON. The field name determines the type. `{"stringValue":"4"}` passes a string, so `e.hours >= $hours` would no longer be a numeric comparison. The same ranges and [scalar conversions](attribute-types.en.md#conversion-table) apply to values supplied by an application.

### Missing parameters and NULL

A missing required key causes a compile-time error. An explicit `{"null":true}` passes `NULL`. The server validates the format of a typed value before evaluating expressions. To let [nullable](attribute-types.en.md#null-and-nullable) handle a conversion error, pass the original text as `stringValue`.

```json
{"discount":{"null":true},"input":{"stringValue":"no price"}}
```

```text
FROM NODE('node-1:1') AS n
RETURN COALESCE($discount, 0) AS discount,
       nullable(decimal($input)) AS price
```

**Result** — `discount = 0`, `price = NULL`.

## GraphID and graphIds

For `graphId`, use the [canonical form](read.en.md#lookup-by-graphid). For a String parameter, convert the value explicitly, as in `EDGE(graph_id($text))`.

```json
{"id":{"graphId":"edge-1:1"}}
```

```text
FROM EDGE($id) AS e RETURN e.name, e._from, e._to
```

**Result** — `name = Express`, `_from = node-1:1`, `_to = node-2:1`.

`graphIds` takes a list of IDs in text form. [ENTITIES](read.en.md#entities) accepts `graphIds` and preserves order and duplicates. You can also use this parameter with `IN`, in set tests, and to populate a fragment when creating it. Set operations ignore duplicates.

```json
{"ids":{"graphIds":{"ids":["node-1:1","edge-1:1","node-1:1"]}}}
```

```text
FROM ENTITIES($ids) AS x RETURN x._id
```

**Result** — `node-1:1`, `edge-1:1`, `node-1:1`.

The legacy gRPC `parameters` map accepts packed IDs in `entityId`. Do not pass the same name in both `parameters` and `typedParameters`. A packed ID includes the object kind and machine number. A node number alone is insufficient to form a GraphID.

## list and mapValue

A list preserves order and duplicates. Access a map field by key. A missing key returns `NULL`. A map can supply a set of assignments in [SET](write.en.md#setting-multiple-properties-in-one-command).

```json
{
  "cities": {"list":{"values":[
    {"stringValue":"Moscow"}, {"stringValue":"Kazan"}
  ]}},
  "options": {"mapValue":{"values":{
    "suffix":{"stringValue":"Russia"}, "active":{"boolValue":true}
  }}}
}
```

```text
FROM NODE AS n WHERE n.name IN $cities
RETURN n.name AS city, $options.suffix AS country
ORDER BY city
```

**Result** — `(Kazan, Russia)`, `(Moscow, Russia)`.

In both variants, each entry in `values` is a scalar `QueryInputValue`, which can include GraphID or NULL. It cannot contain a nested `list`, `mapValue`, or `rowBatch` parameter. [Collection literals](query-lambdas.en.md) in the query language have their own nesting rules.

## rowBatch

This table supplies rows to [WRITE FOR](write.en.md#batch-writes). The number and order of cells in every row must match the [column schema](grpc.en.md#query-parameters). The expression `r.city` references the column named `city`. For `NULL`, pass the cell `{"null":true}`. The entire batch runs in one transaction.

The next example **writes data**. Run it in a separate temporary database.

```json
{
  "rows":{"rowBatch":{
    "columns":[
      {"name":"city","type":"QUERY_INPUT_TYPE_STRING"},
      {"name":"hours","type":"QUERY_INPUT_TYPE_INT64"}
    ],
    "rows":[
      {"values":[{"stringValue":"Tula"},{"integerValue":"2"}]},
      {"values":[{"stringValue":"Oryol"},{"null":true}]}
    ]
  }}
}
```

```text
WRITE FOR r IN $rows {
  CREATE NODE AS n SET name = r.city, hours = r.hours;
  RETURN n.name, n.hours
}
```

**Result** — `(Tula, 2)`, `(Oryol, NULL)`.

## Parameter errors

| Symptom | What to check |
|---|---|
| Missing parameter | Match the name's case and omit `$` in JSON. In the Workspace panel, omit the `typedParameters` wrapper |
| Missing type | Each object needs exactly one value variant. Use `{"null":true}` in place of JSON `null` |
| Expected a list of GraphIDs | Specify `graphIds.ids`. Check the kind of each ID and remove any leading zeros |
| Batch row error | Check the number of cells and the position and type of each column. Row and column numbers in errors start at 1 |
| Input size exceeded | `query.read_max_ids` applies to `list` and `mapValue`. For `graphIds`, `query.write_max_steps` limits the input and `query.read_max_ids` also applies to reads. Batches are subject to `query.write_max_rows` and a total byte limit |

[Decoding QueryRequest](../service/metadb/queryinput/parameters.go) · [Protobuf schema](../service/metadb/pb/metadb.proto) · [Limits and diagnostics](query-profile.en.md#limits)
