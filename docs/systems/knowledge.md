# Обновление ответов авиакомпании

[Все модели](../../README.md#что-можно-построить-на-metagraphdb) · [English](#english) · [Запуск в Workspace](../payment.md)

Авиакомпания изменила норму багажа для одного тарифа с 23 до 20 кг. Сайт, приложение и чат уже опубликовали ответы на трёх языках. Искать «23» в тексте ненадёжно. В переводе вес могут написать словами или дать ссылку на таблицу.

При генерации приложение записало для каждого ответа, на какую редакцию правил опирается каждое утверждение. Эти ссылки составляют граф внутри ребра от ассистента к ответу. У трёх переводов одно обоснование нормы в 23 кг. В тех же ответах есть сведения о ручной клади и регистрации. На схеме показаны пять ответов о багаже. Шестой ответ, A5, касается только регистрации.

![Три ответа используют отменённую норму в 23 кг. В испанском ответе ещё два утверждения с действующими источниками.](../brand/knowledge.png)

## English

**Revising an airline’s published answers**

An airline changed the checked bag allowance for one fare from 23 to 20 kg. Its website, app and chat publish answers in three languages. Each response edge contains claims linked to source revisions. Find translations that still cite the old rule and keep the parts backed by current sources. The diagram omits A5, which covers check-in only.

<details>
<summary>Diagram in English</summary>

![Three answers use the old 23 kg rule. Two other claims in the Spanish answer still have current sources.](../brand/knowledge.en.png)

</details>

## Данные / Sample data

В [демобазе](../payment.md) выполните блок один раз. Затем запускайте запросы по отдельности. Все данные условные.

Run this block once in the [demo database](../payment.md#english), then run each query separately. All data is fictional.

<details>
<summary>Показать блок записи / Show the WRITE block</summary>

```text
WRITE {
  CREATE NODE AS assistant SET assistant_id = 'travel';
  CREATE NODE AS bag SET fact = '23 kg';
  CREATE NODE AS bagdoc SET revision = 'bag-v3', active = false;
  CREATE EDGE FROM bag TO bagdoc AS bagcite SET relation = 'cites';
  CREATE NODE AS bagnew SET fact = '20 kg';
  CREATE NODE AS bagnewdoc SET revision = 'bag-v4', active = true;
  CREATE EDGE FROM bagnew TO bagnewdoc AS bagnewcite SET relation = 'cites';
  CREATE NODE AS cabin SET fact = '8 kg';
  CREATE NODE AS cabindoc SET revision = 'cab-v2', active = true;
  CREATE EDGE FROM cabin TO cabindoc AS cabincite SET relation = 'cites';
  CREATE NODE AS time SET fact = '40 min';
  CREATE NODE AS timedoc SET revision = 'check-v7', active = true;
  CREATE EDGE FROM time TO timedoc AS timecite SET relation = 'cites';
  CREATE NODE AS reply0 SET answer_code = 'A1', locale = 'ru';
  CREATE EDGE FROM assistant TO reply0 AS trace0 SET channel = 'web';
  CREATE FRAGMENT FOR trace0 AS f_trace0;
  ADD bag TO f_trace0; ADD bagdoc TO f_trace0; ADD bagcite TO f_trace0;
  ADD cabin TO f_trace0; ADD cabindoc TO f_trace0; ADD cabincite TO f_trace0;
  CREATE NODE AS reply1 SET answer_code = 'A2', locale = 'en';
  CREATE EDGE FROM assistant TO reply1 AS trace1 SET channel = 'app';
  CREATE FRAGMENT FOR trace1 AS f_trace1;
  ADD bag TO f_trace1; ADD bagdoc TO f_trace1; ADD bagcite TO f_trace1;
  ADD time TO f_trace1; ADD timedoc TO f_trace1; ADD timecite TO f_trace1;
  CREATE NODE AS reply2 SET answer_code = 'A3', locale = 'es';
  CREATE EDGE FROM assistant TO reply2 AS trace2 SET channel = 'chat';
  CREATE FRAGMENT FOR trace2 AS f_trace2;
  ADD bag TO f_trace2; ADD bagdoc TO f_trace2; ADD bagcite TO f_trace2;
  ADD cabin TO f_trace2; ADD cabindoc TO f_trace2; ADD cabincite TO f_trace2;
  ADD time TO f_trace2; ADD timedoc TO f_trace2; ADD timecite TO f_trace2;
  CREATE NODE AS reply3 SET answer_code = 'A4', locale = 'en';
  CREATE EDGE FROM assistant TO reply3 AS trace3 SET channel = 'web';
  CREATE FRAGMENT FOR trace3 AS f_trace3;
  ADD bagnew TO f_trace3; ADD bagnewdoc TO f_trace3; ADD bagnewcite TO f_trace3;
  ADD cabin TO f_trace3; ADD cabindoc TO f_trace3; ADD cabincite TO f_trace3;
  CREATE NODE AS reply4 SET answer_code = 'A5', locale = 'ru';
  CREATE EDGE FROM assistant TO reply4 AS trace4 SET channel = 'app';
  CREATE FRAGMENT FOR trace4 AS f_trace4;
  ADD time TO f_trace4; ADD timedoc TO f_trace4; ADD timecite TO f_trace4;
  CREATE NODE AS reply5 SET answer_code = 'A6', locale = 'ru';
  CREATE EDGE FROM assistant TO reply5 AS trace5 SET channel = 'chat';
  CREATE FRAGMENT FOR trace5 AS f_trace5;
  ADD bagnew TO f_trace5; ADD bagnewdoc TO f_trace5; ADD bagnewcite TO f_trace5;
  RETURN assistant
}
```

</details>

## Очередь на исправление

**Locate translations that cite the old rule.**

```text
FROM NODE AS doc WHERE doc.revision = 'bag-v3'
MATCH FRAGMENT f CONTAINING doc DIRECTLY
RETURN EDGE(f._owner).channel AS channel,
       NODE(EDGE(f._owner)._to).locale AS locale,
       NODE(EDGE(f._owner)._to).answer_code AS answer
ORDER BY channel
```

| channel | locale | answer |
| --- | --- | --- |
| app | en | A2 |
| chat | es | A3 |
| web | ru | A1 |

Английский ответ на сайте уже ссылается на новую редакцию. Исправление нужно только в английской версии приложения, испанском чате и русской версии сайта.

## Что сохранить в испанском ответе

**Keep claims with current sources in the Spanish reply.**

```text
FROM EDGE AS t WHERE NODE(t._to).answer_code = 'A3'
MATCH MEMBER EDGE c IN FRAGMENT FRAGMENT_BY_ID(t._fragment)
WHERE NODE(c._to).active = true
RETURN NODE(c._from).fact AS claim, NODE(c._to).revision AS source_id
ORDER BY source_id
```

| claim | source_id |
| --- | --- |
| 8 kg | cab-v2 |
| 40 min | check-v7 |

Редактор отдельно сверяет формулировки с источниками. Запрос проверяет только статус редакции, который загрузило приложение.

[Другие модели](../../README.md#что-можно-построить-на-metagraphdb) · [All models](../../README.en.md#what-can-you-build-with-metagraphdb) · [MDB Query](../query.md)
