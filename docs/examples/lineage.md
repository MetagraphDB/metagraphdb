# Происхождение данных / Data lineage

[Все примеры / All examples](README.md) · [Запуск / Setup](../payment.md)

## Какие витрины используют расчёт скидки?

Расчёт скидки входит в преобразование net_sales, общее для двух витрин. Поиск по вложенным фрагментам поднимается от правила к обеим витринам. Витрина трафика использует другой расчёт.

**Which data marts use the discount rule?** The discount rule belongs to net_sales, a transformation shared by two marts. Transitive membership reaches both marts and excludes traffic.

### 1. Данные / Sample data

Выполните блок один раз в демобазе. / Run this block once in the demo database.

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

### 2. Запрос / Query

```text
FROM NODE AS n WHERE n.formula = 'discount'
MATCH FRAGMENT f CONTAINING n TRANSITIVELY WITH DEPTH AS d
WHERE d = 2
RETURN NODE(f._owner).mart AS mart
ORDER BY mart
```

### 3. Результат / Result

| mart |
| --- |
| margin |
| revenue |
