# CI/CD

[Все примеры](README.md) · [Запуск](../payment.md) · [Каталог моделей](../systems/README.md) · [English](release.en.md)

## Какой шаг заблокировал релиз?

Ребро между тестовой и рабочей средами хранит граф проверок одного выпуска. Запрос отбирает обязательные проверки со статусом `failed`. Сбой необязательного линтера релиз не блокирует.

### 1. Данные

Откройте [отдельную пустую базу](../getting-started.md#новая-база) в Workspace. Выполните блок записи один раз.

```text
WRITE {
  CREATE NODE AS src SET env = 'staging';
  CREATE NODE AS dst SET env = 'production';
  CREATE NODE AS buildjob SET job = 'build', state = 'passed', mandatory = true;
  CREATE NODE AS testjob SET job = 'integration', state = 'failed', mandatory = true;
  CREATE NODE AS lint SET job = 'lint', state = 'failed', mandatory = false;
  CREATE EDGE FROM src TO dst AS run SET release_id = 'v42';
  CREATE EDGE FROM buildjob TO testjob AS dep SET relation = 'precedes';
  ADD [run] >> (buildjob); ADD [run] >> (testjob); ADD [run] >> (lint); ADD [run] >> [dep];
  RETURN run
}
```

### 2. Запрос

```text
FROM EDGE AS run WHERE run.release_id = 'v42'
MATCH [run] >> (j)
WHERE j.mandatory = true AND j.state = 'failed'
RETURN j.job AS blocker
```

### 3. Результат

| blocker |
| --- |
| integration |
