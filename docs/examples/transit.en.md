# Public transit

[All examples](README.en.md) · [Setup](../payment.en.md) · [Model catalog](../systems/README.en.md) · [Русский](transit.md)

## Which lines use the closed track segment?

Two lines share A → B. The reverse service connects the same stops using a different edge.

### 1. Sample data

Open a [separate empty database](../getting-started.en.md#fresh-database) in Workspace. Run the write block once.

```text
WRITE {
  CREATE NODE AS a SET stop_code = 'A';
  CREATE NODE AS b SET stop_code = 'B';
  CREATE NODE AS c SET stop_code = 'C';
  CREATE NODE AS l1 SET line_code = 'L1';
  CREATE NODE AS l2 SET line_code = 'L2';
  CREATE NODE AS l3 SET line_code = 'L3';
  CREATE EDGE FROM a TO b AS ab SET segment = 'AB';
  CREATE EDGE FROM b TO c AS bc SET segment = 'BC';
  CREATE EDGE FROM b TO a AS ba SET segment = 'BA';
  ADD (l1) >> (a); ADD (l1) >> (b); ADD (l1) >> [ab];
  ADD (l2) >> (a); ADD (l2) >> (b); ADD (l2) >> (c); ADD (l2) >> [ab]; ADD (l2) >> [bc];
  ADD (l3) >> (a); ADD (l3) >> (b); ADD (l3) >> [ba];
  RETURN l1, l2, l3
}
```

### 2. Query

```text
FROM EDGE AS section WHERE section.segment = 'AB'
MATCH [section] << (container)
RETURN container.line_code AS line
ORDER BY line
```

### 3. Result

| line |
| --- |
| L1 |
| L2 |
