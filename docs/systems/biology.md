# Атлас миграций птиц

[Все модели](../../README.md#что-можно-построить-на-metagraphdb) · [English](#english) · [Запуск в Workspace](../payment.md)

Три исследовательские группы сводят в один атлас спутниковые треки перелётных птиц. В отчётах за два года одна дельта фигурирует на западном и центральном пролётных путях. Для планирования полевых наблюдений нужны и сами треки, и перечень путей, которые они представляют.

Один перелёт — ребро между северным и южным ареалами. Внутри ребра хранится маршрут по местам остановок, с отдельным ребром для каждого участка. Полевые группы привязывают координаты к общему справочнику мест до загрузки. Поэтому дельту можно найти по одному идентификатору даже в материалах разных лет.

![Через дельту проходят два западных трека и один центральный. Восточные треки обходят её.](../brand/biology.png)

## English

**A migration atlas spanning two seasons**

Three survey teams pool satellite tracks from two migration seasons. Each flight edge holds a sequence of stopovers connected by numbered legs. The teams match locations before import. A shared delta can then be traced back to individual flights and the flyways they belong to.

<details>
<summary>Diagram in English</summary>

![Two western tracks and one central track pass through the delta. Both eastern tracks bypass it.](../brand/biology.en.png)

</details>

## Данные / Sample data

В [демобазе](../payment.md) выполните блок один раз. Затем запускайте запросы по отдельности. Все данные условные.

Run this block once in the [demo database](../payment.md#english), then run each query separately. All data is fictional.

<details>
<summary>Показать блок записи / Show the WRITE block</summary>

```text
WRITE {
  CREATE NODE AS delta SET stopover = 'Delta';
  CREATE NODE AS lake SET stopover = 'Lake';
  CREATE NODE AS coast SET stopover = 'Coast';
  CREATE NODE AS marsh SET stopover = 'Marsh';
  CREATE NODE AS ridge SET stopover = 'Ridge';
  CREATE NODE AS wayWest SET flyway = 'West';
  CREATE NODE AS wayCentral SET flyway = 'Central';
  CREATE NODE AS wayEast SET flyway = 'East';
  CREATE NODE AS endNorth SET range_id = 'North';
  CREATE NODE AS endSouth SET range_id = 'South';
  CREATE EDGE FROM endNorth TO endSouth AS flight0 SET track_id = 'T1', season = 2025;
  CREATE EDGE FROM lake TO delta AS leg00 SET leg_no = 1;
  CREATE EDGE FROM delta TO coast AS leg01 SET leg_no = 2;
  CREATE FRAGMENT FOR flight0 AS f_flight0;
  ADD lake TO f_flight0; ADD delta TO f_flight0; ADD coast TO f_flight0;
  ADD leg00 TO f_flight0; ADD leg01 TO f_flight0;
  CREATE EDGE FROM endNorth TO endSouth AS flight1 SET track_id = 'T2', season = 2026;
  CREATE EDGE FROM lake TO delta AS leg10 SET leg_no = 1;
  CREATE EDGE FROM delta TO coast AS leg11 SET leg_no = 2;
  CREATE FRAGMENT FOR flight1 AS f_flight1;
  ADD lake TO f_flight1; ADD delta TO f_flight1; ADD coast TO f_flight1;
  ADD leg10 TO f_flight1; ADD leg11 TO f_flight1;
  CREATE EDGE FROM endNorth TO endSouth AS flight2 SET track_id = 'T3', season = 2026;
  CREATE EDGE FROM ridge TO delta AS leg20 SET leg_no = 1;
  CREATE EDGE FROM delta TO marsh AS leg21 SET leg_no = 2;
  CREATE FRAGMENT FOR flight2 AS f_flight2;
  ADD ridge TO f_flight2; ADD delta TO f_flight2; ADD marsh TO f_flight2;
  ADD leg20 TO f_flight2; ADD leg21 TO f_flight2;
  CREATE EDGE FROM endNorth TO endSouth AS flight3 SET track_id = 'T4', season = 2025;
  CREATE EDGE FROM ridge TO lake AS leg30 SET leg_no = 1;
  CREATE EDGE FROM lake TO marsh AS leg31 SET leg_no = 2;
  CREATE FRAGMENT FOR flight3 AS f_flight3;
  ADD ridge TO f_flight3; ADD lake TO f_flight3; ADD marsh TO f_flight3;
  ADD leg30 TO f_flight3; ADD leg31 TO f_flight3;
  CREATE EDGE FROM endNorth TO endSouth AS flight4 SET track_id = 'T5', season = 2026;
  CREATE EDGE FROM ridge TO marsh AS leg40 SET leg_no = 1;
  CREATE EDGE FROM marsh TO coast AS leg41 SET leg_no = 2;
  CREATE FRAGMENT FOR flight4 AS f_flight4;
  ADD ridge TO f_flight4; ADD marsh TO f_flight4; ADD coast TO f_flight4;
  ADD leg40 TO f_flight4; ADD leg41 TO f_flight4;
  CREATE EDGE FROM endNorth TO endSouth AS flight5 SET track_id = 'T6', season = 2025;
  CREATE EDGE FROM ridge TO marsh AS leg50 SET leg_no = 1;
  CREATE FRAGMENT FOR flight5 AS f_flight5;
  ADD ridge TO f_flight5; ADD marsh TO f_flight5; ADD leg50 TO f_flight5;
  CREATE FRAGMENT FOR wayWest AS f_wayWest;
  ADD flight0 TO f_wayWest; ADD flight1 TO f_wayWest;
  CREATE FRAGMENT FOR wayCentral AS f_wayCentral;
  ADD flight2 TO f_wayCentral; ADD flight3 TO f_wayCentral;
  CREATE FRAGMENT FOR wayEast AS f_wayEast;
  ADD flight4 TO f_wayEast; ADD flight5 TO f_wayEast;
  CREATE NODE AS survey SET survey = '2025-2026';
  CREATE FRAGMENT FOR survey AS f_survey;
  ADD wayWest TO f_survey; ADD wayCentral TO f_survey; ADD wayEast TO f_survey;
  RETURN survey
}
```

</details>

## Перелёты с остановкой в дельте

**List tracks that include the delta.**

```text
FROM NODE AS x WHERE x.stopover = 'Delta'
MATCH FRAGMENT f CONTAINING x DIRECTLY
RETURN EDGE(f._owner).season AS year, EDGE(f._owner).track_id AS track
ORDER BY year, track
```

| year | track |
| --- | --- |
| 2025 | T1 |
| 2026 | T2 |
| 2026 | T3 |

Три записи означают три перелёта. По этим данным нельзя установить число разных птиц.

## Каким группам передать план наблюдений

**Count the relevant tracks by flyway.**

```text
FROM NODE AS route WHERE route.flyway IS NOT NULL
MATCH MEMBER EDGE flight IN FRAGMENT FRAGMENT_BY_ID(route._fragment)
MATCH MEMBER NODE site IN FRAGMENT FRAGMENT_BY_ID(flight._fragment)
WHERE site.stopover = 'Delta'
RETURN route.flyway AS flyway, COUNT(DISTINCT flight._id) AS tracks
GROUP BY flyway ORDER BY tracks DESC
```

| flyway | tracks |
| --- | --- |
| West | 2 |
| Central | 1 |

В 2025 году центральный маршрут шёл через озеро. В 2026 году его трек проходит через дельту. У восточной группы нет треков с этой остановкой.

[Другие модели](../../README.md#что-можно-построить-на-metagraphdb) · [All models](../../README.en.md#what-can-you-build-with-metagraphdb) · [MDB Query](../query.md)
