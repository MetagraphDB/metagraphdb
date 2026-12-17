# Прослеживаемость серийных изделий

[Все модели](../../README.md#что-можно-построить-на-metagraphdb) · [English](#english) · [Запуск в Workspace](../payment.md)

Поставщик отзывает партию ячеек L42. Два завода установили их в аккумуляторы одной модели. У каждого аккумулятора есть серийный номер, у каждой отгрузки — накладная. В одной отгрузке могут оказаться изделия с ячейками из разных партий.

Партия — общий узел в справочнике обоих заводов. Серийное изделие включает её в свой состав. Отгрузка — ребро между заводом и складом, внутри которого лежат изделия из накладной. Сначала найдём все накладные с этой партией, затем выделим в них конкретные серийные номера.

![Из четырёх накладных три включают изделия с ячейками L42. На центральном складе таких изделий два.](../brand/mdm.png)

## English

**Tracing serialized products across two plants**

A supplier recalls cell lot L42. Two plants used it to assemble battery packs of the same model. Each pack contains a reference to its lot. Each shipment edge contains the packs on its manifest. Find the affected warehouses and give each one the serial numbers to inspect.

<details>
<summary>Diagram in English</summary>

![Three manifests include L42 packs. Central received two of them.](../brand/mdm.en.png)

</details>

## Данные / Sample data

В [демобазе](../payment.md) выполните блок один раз. Затем запускайте запросы по отдельности. Все данные условные.

Run this block once in the [demo database](../payment.md#english), then run each query separately. All data is fictional.

<details>
<summary>Показать блок записи / Show the WRITE block</summary>

```text
WRITE {
  CREATE NODE AS lot41 SET cell_lot = 'L41';
  CREATE NODE AS lot42 SET cell_lot = 'L42';
  CREATE NODE AS lot43 SET cell_lot = 'L43';
  CREATE NODE AS plantEast SET factory = 'East';
  CREATE NODE AS plantWest SET factory = 'West';
  CREATE NODE AS depotPort SET warehouse = 'Port';
  CREATE NODE AS depotCentral SET warehouse = 'Central';
  CREATE NODE AS depotSouth SET warehouse = 'South';
  CREATE NODE AS pack00 SET pack_id = 'E-11', sku = 'B80';
  CREATE FRAGMENT FOR pack00 AS f_pack00;
  ADD lot41 TO f_pack00;
  CREATE NODE AS pack01 SET pack_id = 'E-12', sku = 'B80';
  CREATE FRAGMENT FOR pack01 AS f_pack01;
  ADD lot42 TO f_pack01;
  CREATE EDGE FROM plantEast TO depotPort AS ship0 SET manifest = 'S1';
  CREATE FRAGMENT FOR ship0 AS f_ship0;
  ADD pack00 TO f_ship0; ADD pack01 TO f_ship0;
  CREATE NODE AS pack10 SET pack_id = 'W-21', sku = 'B80';
  CREATE FRAGMENT FOR pack10 AS f_pack10;
  ADD lot42 TO f_pack10;
  CREATE NODE AS pack11 SET pack_id = 'W-22', sku = 'B80';
  CREATE FRAGMENT FOR pack11 AS f_pack11;
  ADD lot42 TO f_pack11;
  CREATE NODE AS pack12 SET pack_id = 'W-23', sku = 'B80';
  CREATE FRAGMENT FOR pack12 AS f_pack12;
  ADD lot43 TO f_pack12;
  CREATE EDGE FROM plantWest TO depotCentral AS ship1 SET manifest = 'S2';
  CREATE FRAGMENT FOR ship1 AS f_ship1;
  ADD pack10 TO f_ship1; ADD pack11 TO f_ship1; ADD pack12 TO f_ship1;
  CREATE NODE AS pack20 SET pack_id = 'W-31', sku = 'B80';
  CREATE FRAGMENT FOR pack20 AS f_pack20;
  ADD lot43 TO f_pack20;
  CREATE NODE AS pack21 SET pack_id = 'W-32', sku = 'B80';
  CREATE FRAGMENT FOR pack21 AS f_pack21;
  ADD lot43 TO f_pack21;
  CREATE EDGE FROM plantWest TO depotSouth AS ship2 SET manifest = 'S3';
  CREATE FRAGMENT FOR ship2 AS f_ship2;
  ADD pack20 TO f_ship2; ADD pack21 TO f_ship2;
  CREATE NODE AS pack30 SET pack_id = 'E-41', sku = 'B80';
  CREATE FRAGMENT FOR pack30 AS f_pack30;
  ADD lot41 TO f_pack30;
  CREATE NODE AS pack31 SET pack_id = 'E-42', sku = 'B80';
  CREATE FRAGMENT FOR pack31 AS f_pack31;
  ADD lot42 TO f_pack31;
  CREATE EDGE FROM plantEast TO depotSouth AS ship3 SET manifest = 'S4';
  CREATE FRAGMENT FOR ship3 AS f_ship3;
  ADD pack30 TO f_ship3; ADD pack31 TO f_ship3;
  RETURN lot42
}
```

</details>

## Накладные для проверки

**Find affected manifests.**

```text
FROM NODE AS lot WHERE lot.cell_lot = 'L42'
MATCH FRAGMENT f CONTAINING lot TRANSITIVELY WITH DEPTH AS d
WHERE d = 2
RETURN EDGE(f._owner).manifest AS shipment,
       NODE(EDGE(f._owner)._to).warehouse AS depot
ORDER BY shipment
```

| shipment | depot |
| --- | --- |
| S1 | Port |
| S2 | Central |
| S4 | South |

В накладной S2 два затронутых изделия. Обратный обход возвращает общий фрагмент отгрузки один раз.

## Серийные номера для каждого склада

**List the individual packs to inspect.**

```text
FROM NODE AS depotNode WHERE depotNode.warehouse IS NOT NULL
MATCH (depotNode)<-[s]-(factory) WHERE s.manifest IS NOT NULL
MATCH MEMBER NODE pack IN FRAGMENT FRAGMENT_BY_ID(s._fragment)
MATCH MEMBER NODE lot IN FRAGMENT FRAGMENT_BY_ID(pack._fragment)
WHERE lot.cell_lot = 'L42'
RETURN depotNode.warehouse AS depot, s.manifest AS shipment,
       pack.pack_id AS serial
ORDER BY depot, serial
```

| depot | shipment | serial |
| --- | --- | --- |
| Central | S2 | W-21 |
| Central | S2 | W-22 |
| Port | S1 | E-12 |
| South | S4 | E-42 |

Переход через каждый аккумулятор сохраняет оба номера из S2. На склад South пришли две накладные, но изделия из S3 собраны на ячейках L43.

[Другие модели](../../README.md#что-можно-построить-на-metagraphdb) · [All models](../../README.en.md#what-can-you-build-with-metagraphdb) · [MDB Query](../query.md)
