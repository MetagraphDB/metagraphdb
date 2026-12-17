# Биология / Biology

[Все примеры / All examples](README.md) · [Запуск / Setup](../payment.md)

## Какие растения посещал один шмель на двух участках?

Каждый участок представлен графом наблюдений. Метка B7 связывает наблюдения за одним шмелём. Место визита определяется по принадлежности ребра участку. Визит к цветку сам по себе не доказывает опыление.

**Which plants did one bee visit across two sites?** Each site owns an observation graph. The same tagged bee B7 appears at both sites. The visit edge identifies the site through membership. A visit alone does not establish pollination.

### 1. Данные / Sample data

Выполните блок один раз в демобазе. / Run this block once in the demo database.

```text
WRITE {
  CREATE NODE AS m SET site_code = 'meadow';
  CREATE NODE AS g SET site_code = 'garden';
  CREATE NODE AS bee SET tag = 'B7';
  CREATE NODE AS other SET tag = 'B8';
  CREATE NODE AS c SET plant = 'clover';
  CREATE NODE AS s SET plant = 'sage';
  CREATE EDGE FROM bee TO c AS v1 SET activity = 'visit';
  CREATE EDGE FROM bee TO s AS v2 SET activity = 'visit';
  CREATE EDGE FROM other TO s AS v3 SET activity = 'visit';
  CREATE FRAGMENT FOR m AS f_m;
  ADD bee TO f_m; ADD other TO f_m; ADD c TO f_m; ADD s TO f_m; ADD v1 TO f_m; ADD v3 TO f_m;
  CREATE FRAGMENT FOR g AS f_g;
  ADD bee TO f_g; ADD s TO f_g; ADD v2 TO f_g;
  RETURN m, g
}
```

### 2. Запрос / Query

```text
FROM EDGE AS visit
WHERE visit.activity = 'visit' AND NODE(visit._from).tag = 'B7'
MATCH FRAGMENT f CONTAINING visit DIRECTLY
RETURN NODE(f._owner).site_code AS site, NODE(visit._to).plant AS flower
ORDER BY site
```

### 3. Результат / Result

| site | flower |
| --- | --- |
| garden | sage |
| meadow | clover |
