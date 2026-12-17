# Биология

[Все примеры](README.md) · [Запуск](../payment.md) · [Каталог моделей](../systems/README.md) · [English](ecology.en.md)

## Какие растения посещал один шмель на двух участках?

Каждый участок представлен графом наблюдений. Метка B7 связывает наблюдения за одним шмелём. Место визита определяется по принадлежности ребра участку. Визит к цветку сам по себе не доказывает опыление.

### 1. Данные

Выполните блок один раз в демобазе.

```text
WRITE {
  CREATE NODE AS m SET site_code = 'луг';
  CREATE NODE AS g SET site_code = 'сад';
  CREATE NODE AS bee SET tag = 'B7';
  CREATE NODE AS other SET tag = 'B8';
  CREATE NODE AS c SET plant = 'клевер';
  CREATE NODE AS s SET plant = 'шалфей';
  CREATE EDGE FROM bee TO c AS v1 SET activity = 'посещение';
  CREATE EDGE FROM bee TO s AS v2 SET activity = 'посещение';
  CREATE EDGE FROM other TO s AS v3 SET activity = 'посещение';
  CREATE FRAGMENT FOR m AS f_m;
  ADD bee TO f_m; ADD other TO f_m; ADD c TO f_m; ADD s TO f_m; ADD v1 TO f_m; ADD v3 TO f_m;
  CREATE FRAGMENT FOR g AS f_g;
  ADD bee TO f_g; ADD s TO f_g; ADD v2 TO f_g;
  RETURN m, g
}
```

### 2. Запрос

```text
FROM EDGE AS visit
WHERE visit.activity = 'посещение' AND NODE(visit._from).tag = 'B7'
MATCH FRAGMENT f CONTAINING visit DIRECTLY
RETURN NODE(f._owner).site_code AS site, NODE(visit._to).plant AS flower
ORDER BY site
```

### 3. Результат

| site | flower |
| --- | --- |
| луг | клевер |
| сад | шалфей |
