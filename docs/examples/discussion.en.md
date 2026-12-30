# Communication

[All examples](README.en.md) · [Setup](../payment.en.md) · [Model catalog](../systems/README.en.md) · [Русский](discussion.md)

## Which discussions quoted the same message?

Each thread owns a graph of messages. Two quotes point to M17. The query excludes a plain reply.

### 1. Sample data

Open a [separate empty database](../getting-started.en.md#fresh-database) in Workspace. Run the write block once.

```text
WRITE {
  CREATE NODE AS msg SET msg_id = 'M17';
  CREATE NODE AS a SET topic = 'budget';
  CREATE NODE AS b SET topic = 'schedule';
  CREATE NODE AS r1 SET msg_id = 'M18';
  CREATE NODE AS r2 SET msg_id = 'M19';
  CREATE NODE AS r3 SET msg_id = 'M20';
  CREATE NODE AS c SET topic = 'general';
  CREATE EDGE FROM r1 TO msg AS q1 SET action = 'quote';
  CREATE EDGE FROM r2 TO msg AS q2 SET action = 'quote';
  CREATE EDGE FROM r3 TO msg AS q3 SET action = 'reply';
  ADD (a) >> (r1); ADD (a) >> (msg); ADD (a) >> [q1];
  ADD (b) >> (r2); ADD (b) >> (msg); ADD (b) >> [q2];
  ADD (c) >> (r3); ADD (c) >> (msg); ADD (c) >> [q3];
  RETURN a, b, c
}
```

### 2. Query

```text
FROM EDGE AS q
WHERE q.action = 'quote' AND NODE(q._to).msg_id = 'M17'
MATCH [q] << (container)
RETURN DISTINCT container.topic AS topic
ORDER BY topic
```

### 3. Result

| topic |
| --- |
| budget |
| schedule |
