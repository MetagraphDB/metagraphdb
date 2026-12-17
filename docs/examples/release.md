# CI/CD

[Все примеры / All examples](README.md) · [Запуск / Setup](../payment.md)

## Какой шаг заблокировал релиз?

Ребро между тестовой и рабочей средами хранит граф проверок одного выпуска. Запрос отбирает обязательные проверки со статусом `failed`. Сбой необязательного линтера релиз не блокирует.

**Which failed check blocked the release?** The promotion edge owns a graph of checks for one release. Only failed mandatory checks block it. A failed optional lint job is excluded.

### 1. Данные / Sample data

Выполните блок один раз в демобазе. / Run this block once in the demo database.

```text
WRITE {
  CREATE NODE AS src SET env = 'staging';
  CREATE NODE AS dst SET env = 'production';
  CREATE NODE AS buildjob SET job = 'build', state = 'passed', mandatory = true;
  CREATE NODE AS testjob SET job = 'integration', state = 'failed', mandatory = true;
  CREATE NODE AS lint SET job = 'lint', state = 'failed', mandatory = false;
  CREATE EDGE FROM src TO dst AS run SET release_id = 'v42';
  CREATE EDGE FROM buildjob TO testjob AS dep SET relation = 'precedes';
  CREATE FRAGMENT FOR run AS f_run;
  ADD buildjob TO f_run; ADD testjob TO f_run; ADD lint TO f_run; ADD dep TO f_run;
  RETURN run
}
```

### 2. Запрос / Query

```text
FROM EDGE AS run WHERE run.release_id = 'v42'
MATCH MEMBER NODE j IN FRAGMENT FRAGMENT_BY_ID(run._fragment)
WHERE j.mandatory = true AND j.state = 'failed'
RETURN j.job AS blocker
```

### 3. Результат / Result

| blocker |
| --- |
| integration |
