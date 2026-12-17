# Сети

[Все примеры](README.md) · [Запуск](../payment.md) · [Каталог моделей](../systems/README.md) · [English](network.en.md)

## Какие VPN проходят через один маршрутизатор?

Два туннеля ведут из одного офиса в разные ЦОД. У каждого туннеля свой маршрут внутри ребра. Обратный поиск по R1 находит оба маршрута, а резервный туннель через R3 в выборку не попадает.

### 1. Данные

Выполните блок один раз в демобазе.

```text
WRITE {
  CREATE NODE AS hq SET site = 'Офис';
  CREATE NODE AS dc1 SET site = 'Восток';
  CREATE NODE AS dc2 SET site = 'Запад';
  CREATE NODE AS r1 SET router = 'R1';
  CREATE NODE AS r2 SET router = 'R2';
  CREATE NODE AS r3 SET router = 'R3';
  CREATE EDGE FROM hq TO dc1 AS a SET vpn = 'восток';
  CREATE EDGE FROM hq TO dc2 AS b SET vpn = 'запад';
  CREATE EDGE FROM hq TO dc2 AS c SET vpn = 'резерв';
  CREATE EDGE FROM r1 TO r2 AS hop SET link = 'оптоволокно';
  CREATE FRAGMENT FOR a AS f_a;
  ADD r1 TO f_a; ADD r2 TO f_a; ADD hop TO f_a;
  CREATE FRAGMENT FOR b AS f_b;
  ADD r1 TO f_b;
  CREATE FRAGMENT FOR c AS f_c;
  ADD r3 TO f_c;
  RETURN a, b, c
}
```

### 2. Запрос

```text
FROM NODE AS r WHERE r.router = 'R1'
MATCH FRAGMENT f CONTAINING r DIRECTLY
RETURN EDGE(f._owner).vpn AS tunnel
ORDER BY tunnel
```

### 3. Результат

| tunnel |
| --- |
| восток |
| запад |
