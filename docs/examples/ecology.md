# Биология

[Все примеры](README.md) · [Запуск](../payment.md) · [Каталог моделей](../systems/README.md) · [English](ecology.en.md)

## Какие растения посещал один шмель на двух участках?

Каждый участок представлен графом наблюдений. Метка B7 связывает наблюдения за одним шмелём. Место визита определяется по принадлежности ребра участку. Визит к цветку сам по себе не доказывает опыление.

### 1. Данные

Откройте [отдельную пустую базу](../getting-started.md#новая-база) в Workspace. Выполните блок записи один раз.

```text
WRITE {
  CREATE NODE AS m SET site_code = 'луг';
  CREATE NODE AS g SET site_code = 'сад';
  CREATE NODE AS bee SET tag = 'B7';
  CREATE NODE AS other SET tag = 'B8';
  CREATE NODE AS c SET plant = 'клевер';
  CREATE NODE AS s SET plant = 'шалфей';
  CREATE EDGE FROM bee TO c AS v1 SET activity = 'посещение';
  CREATE EDGE FROM bee TO s AS v2 SET activity = 'посещение';
  CREATE EDGE FROM other TO s AS v3 SET activity = 'посещение';
  ADD (m) >> (bee); ADD (m) >> (other); ADD (m) >> (c); ADD (m) >> (s); ADD (m) >> [v1]; ADD (m) >> [v3];
  ADD (g) >> (bee); ADD (g) >> (s); ADD (g) >> [v2];
  RETURN m, g
}
```

### 2. Запрос

```text
FROM EDGE AS visit
WHERE visit.activity = 'посещение' AND NODE(visit._from).tag = 'B7'
MATCH [visit] << (container)
MATCH (srcNode)-[visit]->(dstNode)
RETURN container.site_code AS site, dstNode.plant AS flower
ORDER BY site
```

### 3. Результат

| site | flower |
| --- | --- |
| луг | клевер |
| сад | шалфей |
