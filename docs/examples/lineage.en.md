# Data lineage

[All examples](README.en.md) · [Setup](../payment.en.md) · [Model catalog](../systems/README.en.md) · [Русский](lineage.md)

## Which data marts use the discount rule?

The discount rule belongs to net_sales, a transformation shared by two marts. Transitive membership reaches both marts and excludes traffic.

### 1. Sample data

Open a [separate empty database](../getting-started.en.md#fresh-database) in Workspace. Run the write block once.

```text
WRITE {
  CREATE NODE AS rule SET formula = 'discount';
  CREATE NODE AS calc SET transform = 'net_sales';
  CREATE NODE AS rev SET mart = 'revenue';
  CREATE NODE AS margin SET mart = 'margin';
  CREATE NODE AS traffic SET mart = 'traffic';
  CREATE NODE AS visits SET formula = 'visits';
  ADD (calc) >> (rule);
  ADD (rev) >> (calc);
  ADD (margin) >> (calc);
  ADD (traffic) >> (visits);
  RETURN calc, rev, margin, traffic
}
```

### 2. Query

```text
FROM NODE AS n WHERE n.formula = 'discount'
MATCH (n) <<{1,2} (container) WITH DEPTH AS d
WHERE d = 2
RETURN container.mart AS mart
ORDER BY mart
```

### 3. Result

| mart |
| --- |
| margin |
| revenue |
