# Управление релизами / Release Management

[Все модели](../../README.md#что-можно-построить-на-metagraphdb) · [All models](../../README.en.md#what-can-you-build-with-metagraphdb) · [Запуск / Setup](../payment.md) · [MDB Query](../query.md)

В пятницу команда выпускает два сервиса. У каждого перехода из тестовой среды в рабочую свой граф со сборкой и проверкой. План выпуска объединяет оба перехода. На схеме видны две ветви одного релиза. Проверка схемы для `orders` завершилась ошибкой. Базовая проверка `cart` прошла.

![Управление релизами / Release Management](../brand/release.png)

Оркестратор CI передаёт статусы проверок. Панель релизов раскрывает нужный переход и показывает блокирующую проверку. Решение о выпуске остальных сервисов принимает оркестратор по правилам команды.

## English

The Friday release groups two promotions from stage to prod. Each promotion edge owns a build and its checks. The schema check failed for orders while the cart smoke test passed.

CI supplies check results. The release dashboard expands each promotion to explain a failure. The orchestrator applies the team’s rollout policy.

## Данные / Sample data

Запустите демобазу и Workspace по [инструкции](../payment.md). Выполните блок `WRITE` один раз, затем каждый запрос отдельно. Все данные вымышлены.

Start the [demo and Workspace](../payment.md#english). Execute the write block once, then run each read query separately. All data is fictional.

```text
WRITE {
  CREATE NODE AS stage SET env = 'stage';
  CREATE NODE AS prod SET env = 'prod';
  CREATE NODE AS gate SET check_id = 'schema', status = 'failed';
  CREATE NODE AS ok SET check_id = 'smoke', status = 'passed';
  CREATE NODE AS svc SET build_id = 'orders-7';
  CREATE NODE AS other SET build_id = 'cart-3';
  CREATE NODE AS wave SET wave = 'Friday';
  CREATE EDGE FROM stage TO prod AS a SET deploy = 'orders';
  CREATE EDGE FROM stage TO prod AS b SET deploy = 'cart';
  CREATE EDGE FROM svc TO gate AS dep SET kind = 'needs';
  CREATE EDGE FROM other TO ok AS dep2 SET kind = 'needs';
  CREATE FRAGMENT FOR a AS f_a;
  ADD svc TO f_a;
  ADD gate TO f_a;
  ADD dep TO f_a;
  CREATE FRAGMENT FOR b AS f_b;
  ADD other TO f_b;
  ADD ok TO f_b;
  ADD dep2 TO f_b;
  CREATE FRAGMENT FOR wave AS f_wave;
  ADD stage TO f_wave;
  ADD prod TO f_wave;
  ADD a TO f_wave;
  ADD b TO f_wave;
  RETURN a, b, wave
}
```

## Какая проверка завершилась ошибкой в пятницу? / Which check failed on Friday?

```text
FROM NODE AS w WHERE w.wave = 'Friday'
MATCH MEMBER EDGE deploy IN FRAGMENT FRAGMENT_BY_ID(w._fragment)
MATCH MEMBER NODE job IN FRAGMENT FRAGMENT_BY_ID(deploy._fragment)
WHERE job.status = 'failed'
RETURN deploy.deploy AS service, job.check_id AS blocker
```

| service | blocker |
| --- | --- |
| orders | schema |

## Какой релиз затрагивает ошибка проверки схемы? / Which release does the failed schema check affect?

```text
FROM NODE AS job WHERE job.check_id = 'schema'
MATCH FRAGMENT f CONTAINING job TRANSITIVELY WITH DEPTH AS d
WHERE d = 2
RETURN NODE(f._owner).wave AS affected_wave
```

| affected_wave |
| --- |
| Friday |
