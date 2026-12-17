# Зависимости ПО

[Все примеры](README.md) · [Запуск](../payment.md) · [Каталог моделей](../systems/README.md) · [English](dependencies.en.md)

## Как сборка получила конкретную версию библиотеки?

В сборку `checkout` входят прямые и транзитивные зависимости. В графе пакетов путь от `checkout` к `codec@1.2` проходит через `client@3`. Соседняя ветка ведёт к другой версии codec.

### 1. Данные

Выполните блок один раз в демобазе.

```text
WRITE {
  CREATE NODE AS bundle SET artifact = 'checkout-linux';
  CREATE NODE AS app SET pkg = 'checkout';
  CREATE NODE AS client SET pkg = 'client@3';
  CREATE NODE AS other SET pkg = 'metrics@2';
  CREATE NODE AS lib SET pkg = 'codec@1.2';
  CREATE NODE AS newlib SET pkg = 'codec@2.0';
  CREATE EDGE FROM app TO client AS a SET kind = 'requires';
  CREATE EDGE FROM client TO lib AS b SET kind = 'requires';
  CREATE EDGE FROM app TO other AS c SET kind = 'requires';
  CREATE EDGE FROM other TO newlib AS e SET kind = 'requires';
  CREATE FRAGMENT FOR bundle AS f_bundle;
  ADD app TO f_bundle; ADD client TO f_bundle; ADD other TO f_bundle; ADD lib TO f_bundle; ADD newlib TO f_bundle; ADD a TO f_bundle; ADD b TO f_bundle; ADD c TO f_bundle; ADD e TO f_bundle;
  RETURN bundle
}
```

### 2. Запрос

```text
FROM NODE AS build WHERE build.artifact = 'checkout-linux'
MATCH MEMBER NODE app IN FRAGMENT FRAGMENT_BY_ID(build._fragment)
WHERE app.pkg = 'checkout'
MATCH (app)-[a]->(via)-[b]->(lib)
WHERE lib.pkg = 'codec@1.2'
RETURN via.pkg AS dependency
```

### 3. Результат

| dependency |
| --- |
| `client@3` |
