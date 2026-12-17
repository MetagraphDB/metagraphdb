# Отзыв базового образа в трёх регионах

[Все модели](../../README.md#что-можно-построить-на-metagraphdb) · [English](#english) · [Запуск в Workspace](../payment.md)

В реестре отозвали образ `runtime:17`. Команда платформы должна найти сервисы, которые надо пересобрать, и передать дежурным список действующих развёртываний по регионам. В истории остались и уже остановленные версии.

Одну сборку сервиса разворачивают в нескольких регионах. Ребро от реестра к региону хранит состояние развёртывания. Внутри ребра находится узел сборки, а в его фрагменте — зависимость от базового образа. От одного узла `runtime:17` можно подняться ко всем местам его использования.

![Образы заказов и платежей используют runtime:17. Из шести развёртываний этих сервисов четыре действуют.](../brand/release.png)

## English

**A base image recall across three regions**

The registry withdrew runtime:17. Four service builds were deployed across three regions. Each deployment edge contains a build whose own fragment records its base image. Find the builds to replace, then exclude retired deployments from the rollout list.

<details>
<summary>Diagram in English</summary>

![Orders and payments share runtime:17. Four of their six deployments are live.](../brand/release.en.png)

</details>

## Данные / Sample data

В [демобазе](../payment.md) выполните блок один раз. Затем запускайте запросы по отдельности. Все данные условные.

Run this block once in the [demo database](../payment.md#english), then run each query separately. All data is fictional.

<details>
<summary>Показать блок записи / Show the WRITE block</summary>

```text
WRITE {
  CREATE NODE AS registry SET registry_id = 'central';
  CREATE NODE AS base17 SET base_image = 'runtime:17';
  CREATE NODE AS base18 SET base_image = 'runtime:18';
  CREATE NODE AS imgorders SET service_id = 'orders';
  CREATE EDGE FROM imgorders TO base17 AS deporders SET kind = 'built_from';
  CREATE FRAGMENT FOR imgorders AS f_imgorders;
  ADD base17 TO f_imgorders; ADD deporders TO f_imgorders;
  CREATE NODE AS imgcart SET service_id = 'cart';
  CREATE EDGE FROM imgcart TO base18 AS depcart SET kind = 'built_from';
  CREATE FRAGMENT FOR imgcart AS f_imgcart;
  ADD base18 TO f_imgcart; ADD depcart TO f_imgcart;
  CREATE NODE AS imgpay SET service_id = 'pay';
  CREATE EDGE FROM imgpay TO base17 AS deppay SET kind = 'built_from';
  CREATE FRAGMENT FOR imgpay AS f_imgpay;
  ADD base17 TO f_imgpay; ADD deppay TO f_imgpay;
  CREATE NODE AS imgsearch SET service_id = 'search';
  CREATE EDGE FROM imgsearch TO base18 AS depsearch SET kind = 'built_from';
  CREATE FRAGMENT FOR imgsearch AS f_imgsearch;
  ADD base18 TO f_imgsearch; ADD depsearch TO f_imgsearch;
  CREATE NODE AS zone0 SET region_id = 'eu';
  CREATE EDGE FROM registry TO zone0 AS roll00 SET workload = 'orders', phase = 'live';
  CREATE FRAGMENT FOR roll00 AS f_roll00;
  ADD imgorders TO f_roll00;
  CREATE EDGE FROM registry TO zone0 AS roll01 SET workload = 'cart', phase = 'live';
  CREATE FRAGMENT FOR roll01 AS f_roll01;
  ADD imgcart TO f_roll01;
  CREATE EDGE FROM registry TO zone0 AS roll02 SET workload = 'pay', phase = 'retired';
  CREATE FRAGMENT FOR roll02 AS f_roll02;
  ADD imgpay TO f_roll02;
  CREATE EDGE FROM registry TO zone0 AS roll03 SET workload = 'search', phase = 'live';
  CREATE FRAGMENT FOR roll03 AS f_roll03;
  ADD imgsearch TO f_roll03;
  CREATE NODE AS zone1 SET region_id = 'us';
  CREATE EDGE FROM registry TO zone1 AS roll10 SET workload = 'orders', phase = 'live';
  CREATE FRAGMENT FOR roll10 AS f_roll10;
  ADD imgorders TO f_roll10;
  CREATE EDGE FROM registry TO zone1 AS roll11 SET workload = 'cart', phase = 'live';
  CREATE FRAGMENT FOR roll11 AS f_roll11;
  ADD imgcart TO f_roll11;
  CREATE EDGE FROM registry TO zone1 AS roll12 SET workload = 'pay', phase = 'live';
  CREATE FRAGMENT FOR roll12 AS f_roll12;
  ADD imgpay TO f_roll12;
  CREATE EDGE FROM registry TO zone1 AS roll13 SET workload = 'search', phase = 'live';
  CREATE FRAGMENT FOR roll13 AS f_roll13;
  ADD imgsearch TO f_roll13;
  CREATE NODE AS zone2 SET region_id = 'ap';
  CREATE EDGE FROM registry TO zone2 AS roll20 SET workload = 'orders', phase = 'retired';
  CREATE FRAGMENT FOR roll20 AS f_roll20;
  ADD imgorders TO f_roll20;
  CREATE EDGE FROM registry TO zone2 AS roll21 SET workload = 'cart', phase = 'live';
  CREATE FRAGMENT FOR roll21 AS f_roll21;
  ADD imgcart TO f_roll21;
  CREATE EDGE FROM registry TO zone2 AS roll22 SET workload = 'pay', phase = 'live';
  CREATE FRAGMENT FOR roll22 AS f_roll22;
  ADD imgpay TO f_roll22;
  CREATE EDGE FROM registry TO zone2 AS roll23 SET workload = 'search', phase = 'live';
  CREATE FRAGMENT FOR roll23 AS f_roll23;
  ADD imgsearch TO f_roll23;
  RETURN registry
}
```

</details>

## Какие сервисы пересобрать

**Find builds that use the withdrawn image.**

```text
FROM NODE AS x WHERE x.base_image = 'runtime:17'
MATCH FRAGMENT f CONTAINING x DIRECTLY
RETURN NODE(f._owner).service_id AS service
ORDER BY service
```

| service |
| --- |
| orders |
| pay |

Корзина и поиск собраны на `runtime:18`. Они не попадают в список.

## Где заменить работающие версии

**Locate live deployments by region.**

```text
FROM NODE AS x WHERE x.base_image = 'runtime:17'
MATCH FRAGMENT f CONTAINING x TRANSITIVELY WITH DEPTH AS d
WHERE d = 2 AND EDGE(f._owner).phase = 'live'
RETURN NODE(EDGE(f._owner)._to).region_id AS region,
       EDGE(f._owner).workload AS service
ORDER BY region, service
```

| region | service |
| --- | --- |
| ap | pay |
| eu | orders |
| us | orders |
| us | pay |

На первом уровне находятся две сборки, на втором — шесть развёртываний. Два уже остановлены, остаются четыре.

[Другие модели](../../README.md#что-можно-построить-на-metagraphdb) · [All models](../../README.en.md#what-can-you-build-with-metagraphdb) · [MDB Query](../query.md)
