# Сеть научного сотрудничества

[Все модели](../../README.md#что-можно-построить-на-metagraphdb) · [English](#english) · [Запуск в Workspace](../payment.md)

В годовом отчёте консорциума четыре института из разных стран отчитались о совместных публикациях. Статья трёх институтов попадает сразу в три пары соавторов. Если сложить отчёты по парам, результат окажется завышенным.

У каждой пары институтов есть одно ребро. Направление задаёт порядок в реестре и не означает старшинства. Внутри ребра собраны совместные статьи. У каждой статьи один узел на весь консорциум. Поэтому можно посчитать и активность каждой пары, и число уникальных работ.

![Три пары институтов учитывают статью Atlas. В шести отчётах девять записей о пяти разных статьях.](../brand/social.png)

## English

**A research consortium’s publication network**

Four institutes report joint papers by partner. A three-institute paper appears under three pairs. An edge represents an unordered partnership stored once, with a fragment of shared publication nodes. Compare the number of pair entries with the number of distinct papers across the consortium.

<details>
<summary>Diagram in English</summary>

![Three partnerships count Atlas. Six reports contain nine entries for five distinct papers.](../brand/social.en.png)

</details>

## Данные / Sample data

В [демобазе](../payment.md) выполните блок один раз. Затем запускайте запросы по отдельности. Все данные условные.

Run this block once in the [demo database](../payment.md#english), then run each query separately. All data is fictional.

<details>
<summary>Показать блок записи / Show the WRITE block</summary>

```text
WRITE {
  CREATE NODE AS labTokyo SET institute = 'Tokyo';
  CREATE NODE AS labParis SET institute = 'Paris';
  CREATE NODE AS labLima SET institute = 'Lima';
  CREATE NODE AS labCairo SET institute = 'Cairo';
  CREATE NODE AS paperAtlas SET publication = 'Atlas';
  CREATE NODE AS paperSpectra SET publication = 'Spectra';
  CREATE NODE AS paperOcean SET publication = 'Ocean';
  CREATE NODE AS paperSignal SET publication = 'Signal';
  CREATE NODE AS paperPolar SET publication = 'Polar';
  CREATE EDGE FROM labTokyo TO labParis AS pair0 SET pair_id = 'C1';
  CREATE FRAGMENT FOR pair0 AS f_pair0;
  ADD paperAtlas TO f_pair0; ADD paperSpectra TO f_pair0;
  CREATE EDGE FROM labParis TO labLima AS pair1 SET pair_id = 'C2';
  CREATE FRAGMENT FOR pair1 AS f_pair1;
  ADD paperAtlas TO f_pair1; ADD paperOcean TO f_pair1;
  CREATE EDGE FROM labTokyo TO labLima AS pair2 SET pair_id = 'C3';
  CREATE FRAGMENT FOR pair2 AS f_pair2;
  ADD paperAtlas TO f_pair2;
  CREATE EDGE FROM labCairo TO labParis AS pair3 SET pair_id = 'C4';
  CREATE FRAGMENT FOR pair3 AS f_pair3;
  ADD paperSpectra TO f_pair3; ADD paperSignal TO f_pair3;
  CREATE EDGE FROM labCairo TO labTokyo AS pair4 SET pair_id = 'C5';
  CREATE FRAGMENT FOR pair4 AS f_pair4;
  ADD paperSpectra TO f_pair4;
  CREATE EDGE FROM labLima TO labCairo AS pair5 SET pair_id = 'C6';
  CREATE FRAGMENT FOR pair5 AS f_pair5;
  ADD paperPolar TO f_pair5;
  CREATE NODE AS network SET network_id = 'Consortium';
  CREATE FRAGMENT FOR network AS f_network;
  ADD pair0 TO f_network; ADD pair1 TO f_network; ADD pair2 TO f_network;
  ADD pair3 TO f_network; ADD pair4 TO f_network; ADD pair5 TO f_network;
  RETURN network
}
```

</details>

## Откуда взялись три записи об одной статье

**Trace one paper to every partner pair.**

```text
FROM NODE AS paper WHERE paper.publication = 'Atlas'
MATCH FRAGMENT f CONTAINING paper DIRECTLY
RETURN NODE(EDGE(f._owner)._from).institute AS partner_a,
       NODE(EDGE(f._owner)._to).institute AS partner_b
ORDER BY partner_a, partner_b
```

| partner_a | partner_b |
| --- | --- |
| Paris | Lima |
| Tokyo | Lima |
| Tokyo | Paris |

Три связи описывают один коллектив авторов. В графе статья Atlas существует в одном экземпляре.

## Сколько работ включить в общий отчёт

**Count distinct publications across all six pairs.**

```text
FROM NODE AS net WHERE net.network_id = 'Consortium'
MATCH MEMBER EDGE pair IN FRAGMENT FRAGMENT_BY_ID(net._fragment)
MATCH MEMBER NODE paper IN FRAGMENT FRAGMENT_BY_ID(pair._fragment)
RETURN COUNT(DISTINCT pair._id) AS pairs, COUNT(*) AS entries,
       COUNT(DISTINCT paper._id) AS papers
```

| pairs | entries | papers |
| --- | --- | --- |
| 6 | 9 | 5 |

В отчёте консорциума пять статей. Atlas и Spectra встречаются по три раза, остальные три работы — по одному разу. Сопоставление публикаций по идентификаторам выполняется до загрузки.

[Другие модели](../../README.md#что-можно-построить-на-metagraphdb) · [All models](../../README.en.md#what-can-you-build-with-metagraphdb) · [MDB Query](../query.md)
