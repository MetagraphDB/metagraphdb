# Коммуникации

[Все примеры](README.md) · [Запуск](../payment.md) · [Каталог моделей](../systems/README.md) · [English](discussion.en.md)

## В каких обсуждениях цитировали одно сообщение?

У каждой дискуссии свой граф реплик. Цитаты из двух обсуждений ведут к сообщению M17. Запрос отбирает связи цитирования и пропускает обычный ответ.

### 1. Данные

Выполните блок один раз в демобазе.

```text
WRITE {
  CREATE NODE AS msg SET msg_id = 'M17';
  CREATE NODE AS a SET topic = 'бюджет';
  CREATE NODE AS b SET topic = 'расписание';
  CREATE NODE AS r1 SET msg_id = 'M18';
  CREATE NODE AS r2 SET msg_id = 'M19';
  CREATE NODE AS r3 SET msg_id = 'M20';
  CREATE NODE AS c SET topic = 'общий';
  CREATE EDGE FROM r1 TO msg AS q1 SET action = 'цитата';
  CREATE EDGE FROM r2 TO msg AS q2 SET action = 'цитата';
  CREATE EDGE FROM r3 TO msg AS q3 SET action = 'ответ';
  CREATE FRAGMENT FOR a AS f_a;
  ADD r1 TO f_a; ADD msg TO f_a; ADD q1 TO f_a;
  CREATE FRAGMENT FOR b AS f_b;
  ADD r2 TO f_b; ADD msg TO f_b; ADD q2 TO f_b;
  CREATE FRAGMENT FOR c AS f_c;
  ADD r3 TO f_c; ADD msg TO f_c; ADD q3 TO f_c;
  RETURN a, b, c
}
```

### 2. Запрос

```text
FROM EDGE AS q
WHERE q.action = 'цитата' AND NODE(q._to).msg_id = 'M17'
MATCH FRAGMENT f CONTAINING q DIRECTLY
RETURN DISTINCT NODE(f._owner).topic AS topic
ORDER BY topic
```

### 3. Результат

| topic |
| --- |
| бюджет |
| расписание |
