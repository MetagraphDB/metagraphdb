# Типы узлов и рёбер в MDB Query 0.12

[Справочник MDB Query](query.md) · [Каталог](query-catalog.md) · [Ограничения свойств](query-catalog.md#ограничения-для-свойств) · [English](query-types.en.md)

Тип сущности задаёт **какие объекты входят в выборку** и **какие требования к их полям проверять при записи**. У `Order` можно потребовать цену `price decimal NOT NULL`. Само наличие цены ещё не означает, что узел относится к `Order`. Это решает способ объявления типа.

| Операция | Синтаксис |
| --- | --- |
| [Задать правила](#create-type) | `CREATE TYPE … ON NODE` или `ON EDGE` |
| [Создать объект с одним или несколькими типами](#of-type) | `CREATE NODE OF TYPE …`, `CREATE EDGE OF TYPE …` |
| [Выбрать все заказы](#from-type) | `FROM TYPE(Order) AS n RETURN n` |
| [Проверить принадлежность](#is-type) | `n IS TYPE Order`, `n IS NOT TYPE Order` |
| [Получить список имён](#types) | `TYPES(n)` |
| [Изменить назначение](#назначить-или-снять-явный-тип) | `ADD TYPE … TO`, `REMOVE TYPE … FROM` |
| [Отобрать узлы и рёбра в шаблоне](#найти-связь-по-типам) | `MATCH (a:Order)-[e:Delivery]->(b)` |
| [Изменить назначения по выборке](#назначить-тип-существующим-заказам) | `WRITE { MATCH … ADD TYPE … TO n; }` |
| [Посмотреть или удалить определение](#каталог-и-ограничения) | `SHOW TYPES`, `DROP TYPE …` |

Примеры от `CREATE TYPE` до поиска связей выполняйте по одному в указанном порядке на пустой базе с `machine_id = 1`. Для [перехода с 0.11](#назначить-тип-существующим-заказам) приведён отдельный набор данных. Версию языка показывает [Metadata](grpc.md). Поиск по имени типа и явные назначения доступны в [сервере и Workspace](getting-started.md) версии 5.6.0. При включённом RBAC право `USAGE` на тип позволяет использовать его имя. Доступ к экземплярам [выдаётся отдельно](query-access.md#права-на-данные).

## CREATE TYPE

```ebnf
CreateEntityType = "CREATE" "TYPE" TypeName "ON" ( "NODE" | "EDGE" )
                   ( "EXPLICIT" | "AS" Identifier [ "WHERE" Predicate ] )
                   "(" TypedField { "," TypedField } ")" .
TypeName = Identifier | "ORDER" .
TypedField = AttributeName ScalarType [ "NOT" "NULL" ] .
```

| Объявление | Какие объекты входят | Когда проверяется |
| --- | --- | --- |
| `ON NODE EXPLICIT` | Узлы, которым присвоен этот тип | После назначения и при последующих изменениях узла |
| `ON NODE AS n WHERE …` | Узлы, для которых условие истинно | На существующих данных при объявлении и при записи изменений |
| `ON NODE AS n` | Все узлы, включая уже записанные | При объявлении и при записи любого узла |

У `ON EDGE` те же правила для рёбер. Например, `CREATE TYPE Shipment ON EDGE AS e (weight int NOT NULL)` потребует целочисленный вес у каждого существующего и будущего ребра. Фрагменту тип назначить нельзя. Одно определение охватывает ровно один вид объектов. Имена типов общие для узлов и рёбер, регистр не учитывается. Поэтому после `CREATE TYPE Order ON NODE …` нельзя объявить `order` для рёбер. Слово `Order` допускается в позиции имени типа, хотя для имени привязки оно зарезервировано.

**Список полей.** Укажите от одного до `query.read_max_ids` разных пользовательских полей. Поддерживаются простые имена и имена в одинарных кавычках, например `'сумма заказа' decimal`. Регистр полей значим. `_id` объявлять нельзя. Дополнительные свойства разрешены. Подробнее о [скалярных типах](attribute-types.md).

| Объявление поля | Свойство отсутствует или равно NULL | Свойство присутствует и не равно NULL |
| --- | --- | --- |
| `price decimal` | Допустимо | Требуется значение Decimal |
| `price decimal NOT NULL` | Нарушение | Требуется значение Decimal |

Тип проверяет сохранённое значение без приведения. Используйте `decimal(100)` для Decimal. Литерал `100` сам по себе даёт Int. Значение по умолчанию не создаётся. Если объект подходит нескольким определениям, он должен удовлетворять каждому.

### Создать заказ и найти его по имени типа

Явное назначение хранится отдельно от свойств. Поле `kind` не требуется. Новый тип изначально никому не назначен.

```text
CREATE TYPE Order ON NODE EXPLICIT (price decimal NOT NULL, due date)
```

**Ответ** — `action = CREATE, kind = TYPE, name = ORDER`.

### Вычислять тип по свойствам

Условие проверяется для каждого объекта выбранного вида. Тип применяется только при истинном результате и автоматически перестаёт действовать, когда условие становится ложным или неизвестным. Проверка полей выполняется только для объектов, прошедших отбор. Доступны локальные свойства и идентификатор объекта. Ограничения на выражения те же, что для [WHERE в CREATE CONSTRAINT](query-catalog.md#ограничения-для-свойств).

```text
CREATE TYPE HighValue ON NODE AS n
WHERE n.price >= decimal(100) (price decimal NOT NULL)
```

**Ответ** — `action = CREATE, kind = TYPE, name = HIGHVALUE`.

## OF TYPE

```ebnf
OfType = "OF" "TYPE" TypeName { "," TypeName } .
NewNode = "CREATE" "NODE" OfType "AS" Identifier [ SetClause ] .
NewEdge = "CREATE" "EDGE" OfType "FROM" NodeReference "TO" NodeReference
          "AS" Identifier [ SetClause ] .
```

Формы используются внутри [WRITE](write.md). У ребра `OF TYPE` ставится перед `FROM`. Имена в списке должны быть разными и подходить создаваемому виду объекта. Имена типов указываются непосредственно в тексте запроса. Для значений полей можно использовать параметры.

`OF TYPE` присваивает явные типы и проверяет условия перечисленных вычисляемых типов **сразу после начального SET**. При несовпадении сервер возвращает `FailedPrecondition`. Значения свойств автоматически не подставляются. Вычисляемые типы, чьи условия выполнены, действуют и без перечисления в `OF TYPE`.

Требования к полям применимых типов проверяются по итоговому состоянию всего блока. Нарушение откатывает блок целиком. Каждое имя в списке `OF TYPE` дополнительно расходует шаг записи.

```text
WRITE {
  CREATE NODE OF TYPE Order AS n SET code = 'A', price = decimal('199.50');
  RETURN n._id, TYPES(n) AS memberships
}
```

**Ответ** — `_id = node-1:1, memberships = ['HIGHVALUE', 'ORDER']`.

```text
WRITE {
  CREATE NODE OF TYPE Order AS b SET code = 'B', price = decimal(40);
  CREATE NODE AS c SET code = 'C', price = decimal(120);
  RETURN TYPES(b) AS bTypes, TYPES(c) AS cTypes
}
```

**Ответ** — `bTypes = ['ORDER'], cTypes = ['HIGHVALUE']`.

```text
WRITE {
  CREATE NODE OF TYPE Order, HighValue AS d SET code = 'D', price = decimal(100);
  RETURN d.code, TYPES(d) AS memberships
}
```

**Ответ** — `code = 'D', memberships = ['HIGHVALUE', 'ORDER']`.

## FROM TYPE

```ebnf
TypedSource = "FROM" "TYPE" "(" TypeName ")" "AS" Identifier .
```

Источник определяет вид привязки по каталогу. Для узла доступны поля узла, для ребра — поля ребра, включая `_from` и `_to`. Выход содержит по одной строке на каждый подходящий объект независимо от того, сколько у него других типов.

Если совпадений нет, выборка пуста. Неизвестное имя даёт ошибку `InvalidArgument`. К источнику можно добавить [условия и сортировку](read.md), шаблоны, группировку и другие этапы чтения. Без `ORDER BY` порядок произвольный.

```text
FROM TYPE(Order) AS n RETURN n
```

**Ответ** — три узла `n` с кодами `'A'`, `'B'`, `'D'`.

```text
FROM TYPE(HighValue) AS n RETURN n.code ORDER BY n.code
```

**Ответ** — `('A')`, `('C')`, `('D')`.

## IS TYPE

```ebnf
TypeTest = Expression "IS" [ "NOT" ] "TYPE" TypeName .
```

Предикат проверяет уже полученную сущность, сохраняя кратность исходной выборки. Он применим в условиях `WHERE`, в том числе к результатам шаблона, и в `CASE WHEN`. Условие проверяет одно имя. Для пересечения используйте `AND`, для объединения — `OR`.

Для однородной привязки несовместимый вид объекта приводит к ошибке компиляции. В смешанном потоке `METAGRAPH` или `MEMBERS` объект другого вида даёт `FALSE` для `IS TYPE` и `TRUE` для `IS NOT TYPE`. Для NULL результат обеих форм неизвестен.

```text
FROM NODE AS n
WHERE n IS TYPE Order AND n IS NOT TYPE HighValue
RETURN n.code
```

**Ответ** — `code = 'B'`.

## TYPES

```ebnf
TypeNames = "TYPES" "(" Expression ")" .
```

Возвращает список имён **всех** применимых типов в верхнем регистре, по алфавиту. Результат можно вернуть как столбец, передать функциям [коллекций](query-lambdas.md) или раскрыть через [UNWIND](query-pipeline.md). Пустой список `[]` означает существующий объект без типов. Для NULL, включая поиск по отсутствующему GraphID, результат равен NULL.

`TYPEOF(n)` сообщает вид сущности графа. `SHOW TYPES` перечисляет определения базы. `TYPES(n)` принимает узел, ребро или элемент смешанного потока сущностей. Передавать `n._id` нельзя. Для идентификатора узла используйте `TYPES(NODE($id))`.

Номера объектов зависят от истории базы. Для другой базы передавайте [параметр GraphID](query.md#значения-из-приложения) со значением из `RETURN n._id`.

```text
FROM NODE AS n
RETURN n.code, TYPEOF(n) AS kind, TYPES(n) AS memberships
ORDER BY n.code
```

**Ответ** — 4 строки с `kind = NODE`. Списки `memberships` по коду — `(A, ['HIGHVALUE', 'ORDER'])`, `(B, ['ORDER'])`, `(C, ['HIGHVALUE'])`, `(D, ['HIGHVALUE', 'ORDER'])`.

```text
WRITE {
  LET n = NODE('node-1:1');
  UPDATE n SET price = decimal(90);
  RETURN n.code, TYPES(n) AS memberships
}
```

**Ответ** — `code = 'A', memberships = ['ORDER']`.

## Назначить или снять явный тип

```ebnf
Assign = "ADD" [ "IF" "NOT" "EXISTS" ] "TYPE" TypeName "TO" MetaReference .
Unassign = "REMOVE" [ "IF" "EXISTS" ] "TYPE" TypeName "FROM" MetaReference .
```

Обе команды входят в `WRITE`. Цель — привязка узла или ребра либо обращение к нему по ID. Изменять назначения можно только у `EXPLICIT`. Для вычисляемого типа измените свойства, участвующие в условии.

Одна команда меняет одно назначение. Можно объединить несколько команд в блоке. Снятие типа сохраняет объект и его свойства.

| Состояние перед командой | Без условия | С условием |
| --- | --- | --- |
| Тип уже назначен, повторяем `ADD` | `FailedPrecondition` | `IF NOT EXISTS` пропускает |
| Тип уже снят, повторяем `REMOVE` | `FailedPrecondition` | `IF EXISTS` пропускает |
| Объект не найден по ID в самой команде | `NotFound` | `ADD IF NOT EXISTS` возвращает `NotFound`, `REMOVE IF EXISTS` пропускает |

Неизвестный тип и неподходящий вид цели приводят к ошибке компиляции. Условные формы также проверяют требования к полям перед фиксацией.

```text
WRITE {
  LET c = NODE('node-3:1');
  ADD TYPE Order TO c;
  ADD IF NOT EXISTS TYPE Order TO c;
  RETURN c.code, TYPES(c) AS memberships
}
```

**Ответ** — `code = 'C', memberships = ['HIGHVALUE', 'ORDER']`.

```text
WRITE {
  REMOVE TYPE Order FROM NODE('node-3:1');
  REMOVE IF EXISTS TYPE Order FROM NODE('node-3:1');
}
```

**Ответ** — запись выполнена, строк нет.

## Найти связь по типам

```ebnf
TypedNode = "(" Identifier ":" TypeName [ PatternProperties ] ")" .
TypedEdge = "[" [ Identifier ] ":" TypeName [ PatternProperties ] "]" .
```

В начале запроса `MATCH (n:Order) RETURN n` выбирает те же узлы, что `FROM TYPE(Order) AS n RETURN n`. В самостоятельном `MATCH` первый узел должен иметь тип. После `FROM` шаблон начинается с уже связанного узла. Тип и карта свойств внутри одних скобок проверяются вместе.

Имя ребра можно опустить, если нужны только вершины. Для проверки типа ребра без привязки используйте `[:Delivery]`.

В [шаблонах пути](query-paths.md) тип ребра и тип достигнутого узла проверяются на каждом шаге. Для пути длины ноль начальный узел должен пройти проверку типа цели. Типизированные узлы и рёбра также работают в [поиске внутри фрагмента](query-fragment-patterns.md).

```text
CREATE TYPE Delivery ON EDGE EXPLICIT (days int NOT NULL)
```

**Ответ** — `action = CREATE, kind = TYPE, name = DELIVERY`.

```text
WRITE {
  LET a = NODE('node-1:1');
  CREATE NODE AS b SET city = 'Казань';
  CREATE EDGE OF TYPE Delivery FROM a TO b AS e SET days = 2;
  RETURN e._id, TYPES(e) AS memberships
}
```

**Ответ** — `_id = edge-1:1, memberships = ['DELIVERY']`.

```text
MATCH (a:Order)-[e:Delivery {days: 2}]->(b)
RETURN a.code, b.city, e.days, TYPES(b) AS targetTypes
```

**Ответ** — `a.code = 'A', b.city = 'Казань', e.days = 2, targetTypes = []`.

```text
FROM TYPE(Delivery) AS e RETURN e._from, e._to
```

**Ответ** — `_from = node-1:1, _to = node-5:1`.

## Каталог и ограничения

Столбцы и формат текста приведены в [описании SHOW](query-catalog.md#просмотр-схемы).

- Удаление типа сохраняет узлы, рёбра и свойства. Оно снимает требования этого определения. Если сохранённое представление ссылается на тип по имени, сначала [удалите зависимое представление](query-catalog.md#drop).
- При повторном создании **явного** типа с тем же именем прежние назначения не восстанавливаются. При создании вычисляемого типа заново проверяется текущее состояние данных.
- `COPY` копирует свойства. Явные типы копии назначайте отдельно. Вычисляемые определяются по свойствам копии. `REWIRE` сохраняет явные назначения ребра. Удаление объекта очищает его назначения, в том числе при каскаде.
- У типа нет отдельного индекса. Поиск по типу может потребовать просмотра всех узлов или всех рёбер. При вызове `TYPES` для каждой строки проверяются определения каталога. Учитывайте [бюджет работы и дедлайн](configuration.md).

```text
SHOW TYPES
```

**Ответ** — три определения с именами `ORDER`, `HIGHVALUE`, `DELIVERY`.

```text
DROP TYPE Order
```

**Ответ** — `action = DROP, kind = TYPE, name = ORDER`.

## Назначить тип существующим заказам

Для этого примера начните с **другой пустой базы**. Первые два запроса работают и в 0.11. При обновлении до 0.12 прежнее определение остаётся вычисляемым. Переход на явный тип нужен, если объект должен сохранять тип после изменения `kind`.

В [записи по выборке](query-writes.md) цель `ADD TYPE` и `REMOVE TYPE` должна быть связана в `MATCH`. Каждая цель обрабатывается один раз, даже при нескольких сопоставлениях. Ошибка у одной цели откатывает весь блок. Для повторного запуска используйте `IF NOT EXISTS` при добавлении и `IF EXISTS` при снятии.

При большом числе заказов учитывайте `query.write_max_rows`, `query.write_max_steps` и размер ответа. Разделите выборку на непересекающиеся диапазоны с помощью `WHERE n._id >= $first AND n._id < $next` после `MATCH (n:OrderType)`. Передавайте границы как GraphID. Каждый блок фиксируется отдельно.

```text
CREATE TYPE OrderType ON NODE AS n
WHERE n.kind = 'order' (price decimal NOT NULL, due date)
```

**Ответ** — `action = CREATE, kind = TYPE, name = ORDERTYPE`.

```text
WRITE {
  CREATE NODE AS a SET kind = 'order', price = decimal(101);
  CREATE NODE AS b SET kind = 'order', price = decimal(75);
  CREATE NODE AS c SET kind = 'other';
}
```

**Ответ** — запись выполнена, строк нет.

```text
FROM TYPE(OrderType) AS n RETURN n
```

**Ответ** — два узла `n` с ценами `101` и `75`.

```text
CREATE TYPE Order ON NODE EXPLICIT (price decimal NOT NULL, due date)
```

**Ответ** — `action = CREATE, kind = TYPE, name = ORDER`.

```text
WRITE {
  MATCH (n:OrderType)
  ADD IF NOT EXISTS TYPE Order TO n;
  RETURN n._id
}
```

**Ответ** — `(node-1:1)`, `(node-2:1)`.

Проверка оставшихся объектов без нового типа.

```text
FROM TYPE(OrderType) AS n WHERE n IS NOT TYPE Order RETURN n._id
```

**Ответ** — 0 строк.

Снятие по выборке затронет все совпадения, включая назначения до переноса. Выполните блок только для отмены назначения.

```text
WRITE {
  MATCH (n:OrderType)
  REMOVE IF EXISTS TYPE Order FROM n;
  RETURN n._id
}
```

**Ответ** — `(node-1:1)`, `(node-2:1)`.
