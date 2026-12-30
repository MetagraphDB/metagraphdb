# Import the same product twice without duplicates

[MDB Query reference](query.en.md) · [Русский](property-keys.md)

Load product `A-42` twice. The second write changes the price while preserving the original ID. Use a separate empty 6.0.0 database with permission to create constraints, read and write.

**Format change.** The first `UNIQUE` index changes the directory format. If you are upgrading an existing database, review the [rollback plan](upgrade-6.en.md) first.

## Enforce unique codes

```text
CREATE CONSTRAINT product_code ON NODE AS n REQUIRE n.code IS UNIQUE
```

Run `SHOW CONSTRAINTS` and look for `PRODUCT_CODE`. The rule covers all nodes with a `code` value. Add a `NOT NULL` rule if the field is required. The uniqueness check skips absent fields and `NULL`.

## Write the product twice

Run each block separately and compare the `id` column. The first `MERGE` creates the product. The second finds it by the same string key.

```text
WRITE {
  MERGE NODE KEY code = 'A-42' AS item SET price = 100;
  RETURN item._id AS id, item.price AS price
}
```

```text
WRITE {
  MERGE NODE KEY code = 'A-42' AS item SET price = 125;
  RETURN item._id AS id, item.price AS price
}
```

## Check the stored value

```text
FROM NODE AS n WHERE n.code = 'A-42'
RETURN n._id AS id, n.price AS price
```

Expect one row with the original ID and `price = 125`. The server can use the constraint index for both `MERGE` and this equality filter in `WHERE`. Ranges and reads requiring access projections can still scan records. The result alone does not prove that the server used an index.

## Handle conflicts

- `MERGE` selects a record by key. [`UNIQUE`](query-catalog.en.md#unique) enforces uniqueness across concurrent writes. Validation checks the final transaction state. The server holds value locks until the transaction ends.
- If `MERGE` sees two matching records, the block fails. Check for duplicate data and key types. The number `42` and the string `'42'` are distinct.
- On `Aborted`, retry the whole transaction if safe. After a disconnect, check the product on the primary first. A [replica](replication.en.md) may still lag.
