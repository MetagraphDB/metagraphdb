# Анализ социальных сетей / Social Network Analysis

[Все модели](README.md) · [English](#english) · [Запуск / Setup](../payment.md) · [MDB Query](../query.md)

Две команды работают над Research и Design. В каком проекте вся переписка с партнёром проходит через Миру?

В программе Atlas между Studio и Lab идут два ребра, по одному на проект. Внутри каждого ребра хранится граф контактов. Узел Миры входит в оба графа, узел Сэма — только в Design.

![Анализ социальных сетей / Social Network Analysis](../brand/social.png)

Аналитик сравнивает состав команд с фактическими контактами. Второй запрос исключает исходящие сообщения Миры из выборки. В модели остаётся контакт Сэма и Ари в Design. Такой срез показывает зависимость от участника в пределах записанных контактов.

## English

Which project relies on Mira for every recorded exchange between Studio and Lab? Each project is an edge between the two organizations. Its fragment holds people and their exchanges. Both fragments share Mira’s node. Only Design includes Sam.

An analyst compares team membership and observed exchanges. Filtering out Mira’s outgoing messages leaves a Design contact between Sam and Ari. This is a snapshot of recorded interactions.

## Данные / Sample data

Запустите демобазу и Workspace по [инструкции](../payment.md). Выполните блок `WRITE` один раз, затем каждый запрос отдельно. Все данные вымышлены.

Start the [demo and Workspace](../payment.md#english). Execute the write block once, then run each read query separately. All data is fictional.

```text
WRITE {
  CREATE NODE AS a SET org = 'Studio';
  CREATE NODE AS b SET org = 'Lab';
  CREATE NODE AS x SET person = 'Mira';
  CREATE NODE AS y SET person = 'Lee';
  CREATE NODE AS z SET person = 'Ari';
  CREATE NODE AS u SET person = 'Sam';
  CREATE NODE AS project SET program = 'Atlas';
  CREATE EDGE FROM a TO b AS p SET channel = 'Research';
  CREATE EDGE FROM a TO b AS q SET channel = 'Design';
  CREATE EDGE FROM x TO y AS e SET contact = 'review';
  CREATE EDGE FROM x TO z AS e2 SET contact = 'brief';
  CREATE EDGE FROM u TO z AS e3 SET contact = 'sync';
  CREATE FRAGMENT FOR a AS f_a;
  ADD x TO f_a;
  ADD u TO f_a;
  CREATE FRAGMENT FOR b AS f_b;
  ADD y TO f_b;
  ADD z TO f_b;
  CREATE FRAGMENT FOR p AS f_p;
  ADD x TO f_p;
  ADD y TO f_p;
  ADD e TO f_p;
  CREATE FRAGMENT FOR q AS f_q;
  ADD x TO f_q;
  ADD z TO f_q;
  ADD u TO f_q;
  ADD e2 TO f_q;
  ADD e3 TO f_q;
  CREATE FRAGMENT FOR project AS f_project;
  ADD p TO f_project;
  ADD q TO f_project;
  RETURN a, b, p, q, project
}
```

## С кем и по какому поводу общалась Мира? / Who heard from Mira and why?

```text
FROM NODE AS person WHERE person.person = 'Mira'
MATCH (person)-[e]->(peer)
MATCH FRAGMENT f CONTAINING e DIRECTLY
RETURN peer.person AS colleague, e.contact AS contact
ORDER BY colleague
```

| colleague | contact |
| --- | --- |
| Ari | brief |
| Lee | review |

## В каких проектах остаются контакты других участников? / Which projects retain exchanges from other senders?

```text
FROM EDGE AS e WHERE e.contact IS NOT NULL AND NODE(e._from).person <> 'Mira'
MATCH FRAGMENT f CONTAINING e DIRECTLY
RETURN EDGE(f._owner).channel AS channel, NODE(e._from).person AS sender,
       NODE(e._to).person AS recipient
```

| channel | sender | recipient |
| --- | --- | --- |
| Design | Sam | Ari |

[Все модели](README.md) · [All models](README.en.md)
