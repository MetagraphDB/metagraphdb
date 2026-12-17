# Магистральная сеть связи

[Все модели](README.md) · [Запуск](../payment.md) · [MDB Query](../query.md) · [English](twin.en.md)

Оператор арендует основной и резервный каналы у разных поставщиков. Перед ремонтом моста нужно выяснить, какие города останутся без связи с центральным узлом, если работы затронут все кабели на мосту.

На логической схеме у каждого города два канала. Разверните ребро канала в физическую трассу. Внутри — кабель, переход через реку и связь между ними. У разных кабелей может быть один и тот же переход. В модели он представлен одним узлом.

На схеме показаны два направления из четырёх. В северном и западном направлениях оба кабеля проложены по мосту. На востоке резерв идёт через тоннель. На юге мост вообще не используется.

![Два канала на север пересекают реку по одному мосту. На восток резервный канал уходит в тоннель.](../brand/twin.png)

## Данные

В [демобазе](../payment.md) выполните блок один раз. Затем запускайте запросы по отдельности. Все данные условные.

<details>
<summary>Показать блок записи</summary>

```text
WRITE {
  CREATE NODE AS hub SET city = 'Центр';
  CREATE NODE AS north SET city = 'Север';
  CREATE NODE AS east SET city = 'Восток';
  CREATE NODE AS south SET city = 'Юг';
  CREATE NODE AS west SET city = 'Запад';
  CREATE NODE AS viaBridge SET crossing = 'Мост';
  CREATE NODE AS viaTunnel SET crossing = 'Тоннель';
  CREATE NODE AS viaRail SET crossing = 'Железная дорога';
  CREATE EDGE FROM hub TO north AS main0 SET circuit = 'Север', path_role = 'основной';
  CREATE NODE AS fibermain0 SET fiber = 'Север-основной';
  CREATE EDGE FROM fibermain0 TO viaBridge AS spanmain0 SET link_kind = 'пересекает';
  CREATE FRAGMENT FOR main0 AS f_main0;
  ADD fibermain0 TO f_main0; ADD spanmain0 TO f_main0; ADD viaBridge TO f_main0;
  CREATE EDGE FROM hub TO north AS backup0 SET circuit = 'Север', path_role = 'резервный';
  CREATE NODE AS fiberbackup0 SET fiber = 'Север-резервный';
  CREATE EDGE FROM fiberbackup0 TO viaBridge AS spanbackup0 SET link_kind = 'пересекает';
  CREATE FRAGMENT FOR backup0 AS f_backup0;
  ADD fiberbackup0 TO f_backup0; ADD spanbackup0 TO f_backup0; ADD viaBridge TO f_backup0;
  CREATE EDGE FROM hub TO east AS main1 SET circuit = 'Восток', path_role = 'основной';
  CREATE NODE AS fibermain1 SET fiber = 'Восток-основной';
  CREATE EDGE FROM fibermain1 TO viaBridge AS spanmain1 SET link_kind = 'пересекает';
  CREATE FRAGMENT FOR main1 AS f_main1;
  ADD fibermain1 TO f_main1; ADD spanmain1 TO f_main1; ADD viaBridge TO f_main1;
  CREATE EDGE FROM hub TO east AS backup1 SET circuit = 'Восток', path_role = 'резервный';
  CREATE NODE AS fiberbackup1 SET fiber = 'Восток-резервный';
  CREATE EDGE FROM fiberbackup1 TO viaTunnel AS spanbackup1 SET link_kind = 'пересекает';
  CREATE FRAGMENT FOR backup1 AS f_backup1;
  ADD fiberbackup1 TO f_backup1; ADD spanbackup1 TO f_backup1; ADD viaTunnel TO f_backup1;
  CREATE EDGE FROM hub TO south AS main2 SET circuit = 'Юг', path_role = 'основной';
  CREATE NODE AS fibermain2 SET fiber = 'Юг-основной';
  CREATE EDGE FROM fibermain2 TO viaRail AS spanmain2 SET link_kind = 'пересекает';
  CREATE FRAGMENT FOR main2 AS f_main2;
  ADD fibermain2 TO f_main2; ADD spanmain2 TO f_main2; ADD viaRail TO f_main2;
  CREATE EDGE FROM hub TO south AS backup2 SET circuit = 'Юг', path_role = 'резервный';
  CREATE NODE AS fiberbackup2 SET fiber = 'Юг-резервный';
  CREATE EDGE FROM fiberbackup2 TO viaTunnel AS spanbackup2 SET link_kind = 'пересекает';
  CREATE FRAGMENT FOR backup2 AS f_backup2;
  ADD fiberbackup2 TO f_backup2; ADD spanbackup2 TO f_backup2; ADD viaTunnel TO f_backup2;
  CREATE EDGE FROM hub TO west AS main3 SET circuit = 'Запад', path_role = 'основной';
  CREATE NODE AS fibermain3 SET fiber = 'Запад-основной';
  CREATE EDGE FROM fibermain3 TO viaBridge AS spanmain3 SET link_kind = 'пересекает';
  CREATE FRAGMENT FOR main3 AS f_main3;
  ADD fibermain3 TO f_main3; ADD spanmain3 TO f_main3; ADD viaBridge TO f_main3;
  CREATE EDGE FROM hub TO west AS backup3 SET circuit = 'Запад', path_role = 'резервный';
  CREATE NODE AS fiberbackup3 SET fiber = 'Запад-резервный';
  CREATE EDGE FROM fiberbackup3 TO viaBridge AS spanbackup3 SET link_kind = 'пересекает';
  CREATE FRAGMENT FOR backup3 AS f_backup3;
  ADD fiberbackup3 TO f_backup3; ADD spanbackup3 TO f_backup3; ADD viaBridge TO f_backup3;
  RETURN hub
}
```

</details>

## Все каналы на мосту

```text
FROM NODE AS x WHERE x.crossing = 'Мост'
MATCH FRAGMENT f CONTAINING x DIRECTLY
RETURN EDGE(f._owner).circuit AS city, EDGE(f._owner).path_role AS route
ORDER BY city, route
```

| city | route |
| --- | --- |
| Восток | основной |
| Запад | основной |
| Запад | резервный |
| Север | основной |
| Север | резервный |

Узел моста входит в пять фрагментов. Владельцы этих фрагментов — пять разных рёбер каналов.

## Направления без обходного пути

```text
FROM NODE AS x WHERE x.crossing = 'Мост'
MATCH FRAGMENT f CONTAINING x DIRECTLY
RETURN EDGE(f._owner).circuit AS city,
       COUNT(DISTINCT EDGE(f._owner).path_role) AS lost
GROUP BY city HAVING lost = 2
ORDER BY city
```

| city | lost |
| --- | --- |
| Запад | 2 |
| Север | 2 |

Здесь у каждого направления ровно два пути с разными ролями. Если оператор добавит третий путь, сравнивайте число затронутых путей с полным составом направления.

[Повторить на 1 000 направлениях](backbone.md)

[Все модели](README.md) · [Фрагменты и вложенность](../fragments.md) · [MDB Query](../query.md)
