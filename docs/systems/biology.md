# Атлас миграций птиц

[Все модели](README.md) · [Запуск](../payment.md) · [MDB Query](../query.md) · [English](biology.en.md)

Три исследовательские группы сводят в один атлас спутниковые треки перелётных птиц. В отчётах за два года одна дельта фигурирует на западном и центральном пролётных путях. Для планирования полевых наблюдений нужны и сами треки, и перечень путей, которые они представляют.

Один перелёт — ребро между северным и южным ареалами. Внутри ребра хранится маршрут по местам остановок, с отдельным ребром для каждого участка. Полевые группы привязывают координаты к общему справочнику мест до загрузки. Поэтому дельту можно найти по одному идентификатору даже в материалах разных лет.

![Через дельту проходят два западных трека и один центральный. Восточные треки обходят её.](../brand/biology.png)

## Данные

Откройте [отдельную пустую базу](../getting-started.md#новая-база) в Workspace. Выполните каждый блок записи один раз, затем запускайте запросы чтения по отдельности.

<details>
<summary>Показать блок записи</summary>

```text
WRITE {
  CREATE NODE AS delta SET stopover = 'Дельта';
  CREATE NODE AS lake SET stopover = 'Озеро';
  CREATE NODE AS coast SET stopover = 'Берег';
  CREATE NODE AS marsh SET stopover = 'Болото';
  CREATE NODE AS ridge SET stopover = 'Хребет';
  CREATE NODE AS wayWest SET flyway = 'Западный';
  CREATE NODE AS wayCentral SET flyway = 'Центральный';
  CREATE NODE AS wayEast SET flyway = 'Восточный';
  CREATE NODE AS endNorth SET range_id = 'Север';
  CREATE NODE AS endSouth SET range_id = 'Юг';
  CREATE EDGE FROM endNorth TO endSouth AS flight0 SET track_id = 'T1', season = 2025;
  CREATE EDGE FROM lake TO delta AS leg00 SET leg_no = 1;
  CREATE EDGE FROM delta TO coast AS leg01 SET leg_no = 2;
  ADD [flight0] >> (lake); ADD [flight0] >> (delta); ADD [flight0] >> (coast);
  ADD [flight0] >> [leg00]; ADD [flight0] >> [leg01];
  CREATE EDGE FROM endNorth TO endSouth AS flight1 SET track_id = 'T2', season = 2026;
  CREATE EDGE FROM lake TO delta AS leg10 SET leg_no = 1;
  CREATE EDGE FROM delta TO coast AS leg11 SET leg_no = 2;
  ADD [flight1] >> (lake); ADD [flight1] >> (delta); ADD [flight1] >> (coast);
  ADD [flight1] >> [leg10]; ADD [flight1] >> [leg11];
  CREATE EDGE FROM endNorth TO endSouth AS flight2 SET track_id = 'T3', season = 2026;
  CREATE EDGE FROM ridge TO delta AS leg20 SET leg_no = 1;
  CREATE EDGE FROM delta TO marsh AS leg21 SET leg_no = 2;
  ADD [flight2] >> (ridge); ADD [flight2] >> (delta); ADD [flight2] >> (marsh);
  ADD [flight2] >> [leg20]; ADD [flight2] >> [leg21];
  CREATE EDGE FROM endNorth TO endSouth AS flight3 SET track_id = 'T4', season = 2025;
  CREATE EDGE FROM ridge TO lake AS leg30 SET leg_no = 1;
  CREATE EDGE FROM lake TO marsh AS leg31 SET leg_no = 2;
  ADD [flight3] >> (ridge); ADD [flight3] >> (lake); ADD [flight3] >> (marsh);
  ADD [flight3] >> [leg30]; ADD [flight3] >> [leg31];
  CREATE EDGE FROM endNorth TO endSouth AS flight4 SET track_id = 'T5', season = 2026;
  CREATE EDGE FROM ridge TO marsh AS leg40 SET leg_no = 1;
  CREATE EDGE FROM marsh TO coast AS leg41 SET leg_no = 2;
  ADD [flight4] >> (ridge); ADD [flight4] >> (marsh); ADD [flight4] >> (coast);
  ADD [flight4] >> [leg40]; ADD [flight4] >> [leg41];
  CREATE EDGE FROM endNorth TO endSouth AS flight5 SET track_id = 'T6', season = 2025;
  CREATE EDGE FROM ridge TO marsh AS leg50 SET leg_no = 1;
  ADD [flight5] >> (ridge); ADD [flight5] >> (marsh); ADD [flight5] >> [leg50];
  ADD (wayWest) >> [flight0]; ADD (wayWest) >> [flight1];
  ADD (wayCentral) >> [flight2]; ADD (wayCentral) >> [flight3];
  ADD (wayEast) >> [flight4]; ADD (wayEast) >> [flight5];
  CREATE NODE AS survey SET survey = '2025-2026';
  ADD (survey) >> (wayWest); ADD (survey) >> (wayCentral); ADD (survey) >> (wayEast);
  RETURN survey
}
```

</details>

## Перелёты с остановкой в дельте

```text
FROM NODE AS x WHERE x.stopover = 'Дельта'
MATCH (x) << [container]
RETURN container.season AS year, container.track_id AS track
ORDER BY year, track
```

| year | track |
| --- | --- |
| 2025 | T1 |
| 2026 | T2 |
| 2026 | T3 |

Три записи означают три перелёта. По этим данным нельзя установить число разных птиц.

## Каким группам передать план наблюдений

```text
FROM NODE AS route WHERE route.flyway IS NOT NULL
MATCH (route) >> [flight]
MATCH [flight] >> (site)
WHERE site.stopover = 'Дельта'
RETURN route.flyway AS flyway, COUNT(DISTINCT flight._id) AS tracks
GROUP BY flyway ORDER BY tracks DESC
```

| flyway | tracks |
| --- | --- |
| Западный | 2 |
| Центральный | 1 |

В 2025 году центральный маршрут шёл через озеро. В 2026 году его трек проходит через дельту. У восточной группы нет треков с этой остановкой.

[Все модели](README.md) · [Фрагменты и вложенность](../fragments.md) · [MDB Query](../query.md)
