# Происхождение данных

[Все примеры](README.md) · [Запуск](../payment.md) · [Каталог моделей](../systems/README.md) · [English](lineage.en.md)

## Какие витрины используют расчёт скидки?

Расчёт скидки входит в преобразование net_sales, общее для двух витрин. Поиск по вложенным фрагментам поднимается от правила к обеим витринам. Витрина трафика использует другой расчёт.

### 1. Данные

Откройте [отдельную пустую базу](../getting-started.md#новая-база) в Workspace. Выполните блок записи один раз.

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

### 2. Запрос

```text
FROM NODE AS n WHERE n.formula = 'discount'
MATCH (n) <<{1,2} (container) WITH DEPTH AS d
WHERE d = 2
RETURN container.mart AS mart
ORDER BY mart
```

### 3. Результат

| mart |
| --- |
| margin |
| revenue |
