# Bird migration atlas

[All models](README.en.md) · [Setup](../payment.en.md) · [MDB Query](../query.en.md) · [Русский](biology.md)

Three survey teams pool satellite tracks from two migration seasons. Each flight edge holds a sequence of stopovers connected by numbered legs. The teams match locations before import. A shared delta can then be traced back to individual flights and the flyways they belong to.

![Two western tracks and one central track pass through the delta. Both eastern tracks bypass it.](../brand/biology.en.png)

## Sample data

Open a [separate empty database](../getting-started.en.md#fresh-database) in Workspace. Run each write block once and each read separately.

<details>
<summary>Show the WRITE block</summary>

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

## Flights that stop at the delta

**List tracks that include the delta.**

```text
FROM NODE AS x WHERE x.stopover = 'Delta'
MATCH (x) << [container]
RETURN container.season AS year, container.track_id AS track
ORDER BY year, track
```

| year | track |
| --- | --- |
| 2025 | T1 |
| 2026 | T2 |
| 2026 | T3 |

Three records represent three flights. The number of individual birds is unknown.

## Which teams need the survey plan?

**Count the relevant tracks by flyway.**

```text
FROM NODE AS route WHERE route.flyway IS NOT NULL
MATCH (route) >> [flight]
MATCH [flight] >> (site)
WHERE site.stopover = 'Delta'
RETURN route.flyway AS flyway, COUNT(DISTINCT flight._id) AS tracks
GROUP BY flyway ORDER BY tracks DESC
```

| flyway | tracks |
| --- | --- |
| West | 2 |
| Central | 1 |

The central route went through the lake in 2025 and the delta in 2026. Neither eastern track stops at the delta.

[All models](README.en.md) · [Fragments and nesting](../fragments.en.md) · [MDB Query](../query.en.md)
