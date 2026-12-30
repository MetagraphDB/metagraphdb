# Отзыв базового образа в трёх регионах

[Все модели](README.md) · [Запуск](../payment.md) · [MDB Query](../query.md) · [English](release.en.md)

В реестре отозвали образ `runtime:17`. Команда платформы должна найти сервисы, которые надо пересобрать, и передать дежурным список действующих развёртываний по регионам. В истории остались и уже остановленные версии.

Одну сборку сервиса разворачивают в нескольких регионах. Ребро от реестра к региону хранит состояние развёртывания. Внутри ребра находится узел сборки, а в его фрагменте — зависимость от базового образа. От одного узла `runtime:17` можно подняться ко всем местам его использования.

![Образы заказов и платежей используют runtime:17. Из шести развёртываний этих сервисов четыре действуют.](../brand/release.png)

## Данные

Откройте [отдельную пустую базу](../getting-started.md#новая-база) в Workspace. Выполните каждый блок записи один раз, затем запускайте запросы чтения по отдельности.

<details>
<summary>Показать блок записи</summary>

```text
WRITE {
  CREATE NODE AS registry SET registry_id = 'central';
  CREATE NODE AS base17 SET base_image = 'runtime:17';
  CREATE NODE AS base18 SET base_image = 'runtime:18';
  CREATE NODE AS imgorders SET service_id = 'orders';
  CREATE EDGE FROM imgorders TO base17 AS deporders SET kind = 'built_from';
  ADD (imgorders) >> (base17); ADD (imgorders) >> [deporders];
  CREATE NODE AS imgcart SET service_id = 'cart';
  CREATE EDGE FROM imgcart TO base18 AS depcart SET kind = 'built_from';
  ADD (imgcart) >> (base18); ADD (imgcart) >> [depcart];
  CREATE NODE AS imgpay SET service_id = 'pay';
  CREATE EDGE FROM imgpay TO base17 AS deppay SET kind = 'built_from';
  ADD (imgpay) >> (base17); ADD (imgpay) >> [deppay];
  CREATE NODE AS imgsearch SET service_id = 'search';
  CREATE EDGE FROM imgsearch TO base18 AS depsearch SET kind = 'built_from';
  ADD (imgsearch) >> (base18); ADD (imgsearch) >> [depsearch];
  CREATE NODE AS zone0 SET region_id = 'eu';
  CREATE EDGE FROM registry TO zone0 AS roll00 SET workload = 'orders', phase = 'live';
  ADD [roll00] >> (imgorders);
  CREATE EDGE FROM registry TO zone0 AS roll01 SET workload = 'cart', phase = 'live';
  ADD [roll01] >> (imgcart);
  CREATE EDGE FROM registry TO zone0 AS roll02 SET workload = 'pay', phase = 'retired';
  ADD [roll02] >> (imgpay);
  CREATE EDGE FROM registry TO zone0 AS roll03 SET workload = 'search', phase = 'live';
  ADD [roll03] >> (imgsearch);
  CREATE NODE AS zone1 SET region_id = 'us';
  CREATE EDGE FROM registry TO zone1 AS roll10 SET workload = 'orders', phase = 'live';
  ADD [roll10] >> (imgorders);
  CREATE EDGE FROM registry TO zone1 AS roll11 SET workload = 'cart', phase = 'live';
  ADD [roll11] >> (imgcart);
  CREATE EDGE FROM registry TO zone1 AS roll12 SET workload = 'pay', phase = 'live';
  ADD [roll12] >> (imgpay);
  CREATE EDGE FROM registry TO zone1 AS roll13 SET workload = 'search', phase = 'live';
  ADD [roll13] >> (imgsearch);
  CREATE NODE AS zone2 SET region_id = 'ap';
  CREATE EDGE FROM registry TO zone2 AS roll20 SET workload = 'orders', phase = 'retired';
  ADD [roll20] >> (imgorders);
  CREATE EDGE FROM registry TO zone2 AS roll21 SET workload = 'cart', phase = 'live';
  ADD [roll21] >> (imgcart);
  CREATE EDGE FROM registry TO zone2 AS roll22 SET workload = 'pay', phase = 'live';
  ADD [roll22] >> (imgpay);
  CREATE EDGE FROM registry TO zone2 AS roll23 SET workload = 'search', phase = 'live';
  ADD [roll23] >> (imgsearch);
  RETURN registry
}
```

</details>

## Какие сервисы пересобрать

```text
FROM NODE AS x WHERE x.base_image = 'runtime:17'
MATCH (x) << (container)
RETURN container.service_id AS service
ORDER BY service
```

| service |
| --- |
| orders |
| pay |

Корзина и поиск собраны на `runtime:18`. Они не попадают в список.

## Где заменить работающие версии

```text
FROM NODE AS x WHERE x.base_image = 'runtime:17'
MATCH (x) <<{1,2} [container] WITH DEPTH AS d
WHERE d = 2 AND container.phase = 'live'
MATCH (srcNode)-[container]->(dstNode)
RETURN dstNode.region_id AS region,
       container.workload AS service
ORDER BY region, service
```

| region | service |
| --- | --- |
| ap | pay |
| eu | orders |
| us | orders |
| us | pay |

На первом уровне находятся две сборки, на втором — шесть развёртываний. Два уже остановлены, остаются четыре.

[Все модели](README.md) · [Фрагменты и вложенность](../fragments.md) · [MDB Query](../query.md)
