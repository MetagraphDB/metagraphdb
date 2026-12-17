# Сети / Networking

[Все примеры / All examples](README.md) · [Запуск / Setup](../payment.md)

## Какие VPN проходят через один маршрутизатор?

Два туннеля ведут из одного офиса в разные ЦОД. У каждого туннеля свой маршрут внутри ребра. Обратный поиск по R1 находит оба маршрута, а резервный туннель через R3 в выборку не попадает.

**Which VPNs share a router?** Two tunnels from one office share R1. Each edge owns its route. Reverse membership finds both tunnels and excludes the backup via R3.

### 1. Данные / Sample data

Выполните блок один раз в демобазе. / Run this block once in the demo database.

```text
WRITE {
  CREATE NODE AS hq SET site = 'HQ';
  CREATE NODE AS dc1 SET site = 'East';
  CREATE NODE AS dc2 SET site = 'West';
  CREATE NODE AS r1 SET router = 'R1';
  CREATE NODE AS r2 SET router = 'R2';
  CREATE NODE AS r3 SET router = 'R3';
  CREATE EDGE FROM hq TO dc1 AS a SET vpn = 'east';
  CREATE EDGE FROM hq TO dc2 AS b SET vpn = 'west';
  CREATE EDGE FROM hq TO dc2 AS c SET vpn = 'backup';
  CREATE EDGE FROM r1 TO r2 AS hop SET link = 'fiber';
  CREATE FRAGMENT FOR a AS f_a;
  ADD r1 TO f_a; ADD r2 TO f_a; ADD hop TO f_a;
  CREATE FRAGMENT FOR b AS f_b;
  ADD r1 TO f_b;
  CREATE FRAGMENT FOR c AS f_c;
  ADD r3 TO f_c;
  RETURN a, b, c
}
```

### 2. Запрос / Query

```text
FROM NODE AS r WHERE r.router = 'R1'
MATCH FRAGMENT f CONTAINING r DIRECTLY
RETURN EDGE(f._owner).vpn AS tunnel
ORDER BY tunnel
```

### 3. Результат / Result

| tunnel |
| --- |
| east |
| west |
