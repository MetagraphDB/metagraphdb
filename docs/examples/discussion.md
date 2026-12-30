# Коммуникации

[Все примеры](README.md) · [Запуск](../payment.md) · [Каталог моделей](../systems/README.md) · [English](discussion.en.md)

## В каких обсуждениях цитировали одно сообщение?

У каждой дискуссии свой граф реплик. Цитаты из двух обсуждений ведут к сообщению M17. Запрос отбирает связи цитирования и пропускает обычный ответ.

### 1. Данные

Откройте [отдельную пустую базу](../getting-started.md#новая-база) в Workspace. Выполните блок записи один раз.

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
  ADD (a) >> (r1); ADD (a) >> (msg); ADD (a) >> [q1];
  ADD (b) >> (r2); ADD (b) >> (msg); ADD (b) >> [q2];
  ADD (c) >> (r3); ADD (c) >> (msg); ADD (c) >> [q3];
  RETURN a, b, c
}
```

### 2. Запрос

```text
FROM EDGE AS q
WHERE q.action = 'цитата' AND NODE(q._to).msg_id = 'M17'
MATCH [q] << (container)
RETURN DISTINCT container.topic AS topic
ORDER BY topic
```

### 3. Результат

| topic |
| --- |
| бюджет |
| расписание |
