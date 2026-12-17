# Биологические сети / Biological Networks

[Все модели](../../README.md#что-можно-построить-на-metagraphdb) · [All models](../../README.en.md#what-can-you-build-with-metagraphdb) · [Запуск / Setup](../payment.md) · [MDB Query](../query.md)

В исследовании Wetlands один меченый шмель B7 встречается на двух участках. На восточном участке зафиксированы посещения клевера, на западном — шалфея. Каждое ребро между шмелём и растением содержит полевые записи об этой паре. Участки объединены в региональный граф.

![Биологические сети / Biological Networks](../brand/biology.png)

Исследователь видит число наблюдений по каждой паре и может проследить отдельную запись до участка. В примере используются условные наблюдения за посещениями цветов. Для вывода об опылении нужны дополнительные данные.

## English

A tagged bee B7 appears in two Wetlands plots. Each bee–plant edge owns the field records for that interaction. The regional survey groups both plots.

Researchers compare observation counts and trace any field record back to its plot. This fictional dataset records flower visits only. Establishing pollination requires additional evidence.

## Данные / Sample data

Запустите демобазу и Workspace по [инструкции](../payment.md). Выполните блок `WRITE` один раз, затем каждый запрос отдельно. Все данные вымышлены.

Start the [demo and Workspace](../payment.md#english). Execute the write block once, then run each read query separately. All data is fictional.

```text
WRITE {
  CREATE NODE AS region SET survey = 'Wetlands';
  CREATE NODE AS east SET plot_id = 'East';
  CREATE NODE AS west SET plot_id = 'West';
  CREATE NODE AS bee SET tag_id = 'B7';
  CREATE NODE AS flower SET taxon = 'clover';
  CREATE NODE AS sage SET taxon = 'sage';
  CREATE NODE AS obs SET observation = 'O1';
  CREATE NODE AS obs2 SET observation = 'O2';
  CREATE NODE AS obs3 SET observation = 'O3';
  CREATE EDGE FROM bee TO flower AS v SET visit_id = 'V1';
  CREATE EDGE FROM bee TO sage AS v2 SET visit_id = 'V2';
  CREATE FRAGMENT FOR v AS f_v;
  ADD obs TO f_v;
  ADD obs2 TO f_v;
  CREATE FRAGMENT FOR v2 AS f_v2;
  ADD obs3 TO f_v2;
  CREATE FRAGMENT FOR east AS f_east;
  ADD bee TO f_east;
  ADD flower TO f_east;
  ADD v TO f_east;
  CREATE FRAGMENT FOR west AS f_west;
  ADD bee TO f_west;
  ADD sage TO f_west;
  ADD v2 TO f_west;
  CREATE FRAGMENT FOR region AS f_region;
  ADD east TO f_region;
  ADD west TO f_region;
  RETURN v, v2, east, west, region
}
```

## Какие связи B7 наблюдали на каждом участке и сколько раз? / How many records support each B7 interaction?

```text
FROM EDGE AS visit WHERE NODE(visit._from).tag_id = 'B7'
MATCH FRAGMENT f CONTAINING visit DIRECTLY
RETURN NODE(f._owner).plot_id AS plot, NODE(visit._to).taxon AS flower,
       SIZE(MEMBERS(FRAGMENT(visit._fragment))) AS records
ORDER BY plot
```

| plot | flower | records |
| --- | --- | --- |
| East | clover | 2 |
| West | sage | 1 |

## На каком участке сделали запись O2? / Which plot produced record O2?

```text
FROM NODE AS o WHERE o.observation = 'O2'
MATCH FRAGMENT f CONTAINING o TRANSITIVELY WITH DEPTH AS d
WHERE d = 2
RETURN NODE(f._owner).plot_id AS plot
```

| plot |
| --- |
| East |
