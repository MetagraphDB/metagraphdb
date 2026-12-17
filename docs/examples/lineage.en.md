# Data lineage

[All examples](README.en.md) · [Setup](../payment.en.md) · [Model catalog](../systems/README.en.md) · [Русский](lineage.md)

## Which data marts use the discount rule?

The discount rule belongs to net_sales, a transformation shared by two marts. Transitive membership reaches both marts and excludes traffic.

### 1. Sample data

Run this block once in the demo database.

```text
WRITE {
  CREATE NODE AS rule SET formula = 'discount';
  CREATE NODE AS calc SET transform = 'net_sales';
  CREATE NODE AS rev SET mart = 'revenue';
  CREATE NODE AS margin SET mart = 'margin';
  CREATE NODE AS traffic SET mart = 'traffic';
  CREATE NODE AS visits SET formula = 'visits';
  CREATE FRAGMENT FOR calc AS f_calc;
  ADD rule TO f_calc;
  CREATE FRAGMENT FOR rev AS f_rev;
  ADD calc TO f_rev;
  CREATE FRAGMENT FOR margin AS f_margin;
  ADD calc TO f_margin;
  CREATE FRAGMENT FOR traffic AS f_traffic;
  ADD visits TO f_traffic;
  RETURN calc, rev, margin, traffic
}
```

### 2. Query

```text
FROM NODE AS n WHERE n.formula = 'discount'
MATCH FRAGMENT f CONTAINING n TRANSITIVELY WITH DEPTH AS d
WHERE d = 2
RETURN NODE(f._owner).mart AS mart
ORDER BY mart
```

### 3. Result

| mart |
| --- |
| margin |
| revenue |
