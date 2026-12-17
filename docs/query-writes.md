# WRITE — выборка целей, создание по ключу и изменение связей

[Справочник MDB Query](query.md) · [Блок WRITE, ссылки, SET и пакеты](write.md) · [Типы узлов и рёбер](query-types.md) · [Каталог](query-catalog.md) · [English](query-writes.en.md)

| Задача | Оператор | Что определяет цель |
|---|---|---|
| Изменить свойство или удалить все найденные объекты | [MATCH … UPDATE или DELETE](#как-обновить-каждую-цель-один-раз) | Одно имя из шаблона, по одному выполнению на уникальный GraphID |
| Назначить тип существующим объектам или снять его | [MATCH … ADD TYPE или REMOVE TYPE](#назначение-и-снятие-типа-по-выборке) | Узел или ребро из выборки и явный тип того же вида |
| Заполнить состав нового фрагмента | [WITH MEMBERS](#выборка-для-состава-фрагмента) | Имя в `RETURN` внутренней выборки |
| Найти по ключу или создать | [MERGE](#создание-по-ключу) | Одно свойство. У ребра дополнительно оба конца и направление |
| Перенести прямое включение | [MOVE](#move) | Участник и пара фрагментов |
| Создать копию объекта | [COPY](#copy) | Исходный объект, у копии фрагмента также новый владелец |
| Изменить концы ребра | [REWIRE](#rewire) | Ребро и два узла |

[Условные варианты](#условные-изменения-и-словари) · [Проверки перед фиксацией](#ограничения-для-свойств) · [Лимиты и откат](write.md#лимиты-и-откат)

В новой базе с `machine_id = 1` один раз выполните [блок создания маршрута](model.md#маршрут-в-одной-транзакции), затем запускайте примеры этой главы отдельными запросами по порядку. В ответах объекты показаны сокращённо, по GraphID. В вашей базе номера могут отличаться.

## Как обновить каждую цель один раз

```ebnf
MatchMutation = WriteSelection ( "UPDATE" Identifier SetClause
              | "DELETE" Identifier [ "CASCADE" ]
              | "ADD" [ "IF" "NOT" "EXISTS" ] "TYPE" TypeName "TO" Identifier
              | "REMOVE" [ "IF" "EXISTS" ] "TYPE" TypeName "FROM" Identifier ) .
WriteSelection = "MATCH" ( NamedNode | FixedPattern
               | ( "NODE" | "EDGE" | "FRAGMENT" ) "AS" Identifier
               | "NODE" "AS" Identifier FixedStep { FixedStep } { "," FixedBranch } )
               [ WhereClause ] .
```

Команда `MATCH` в блоке записи состоит из шаблона, необязательного условия и действия над **одной** привязанной целью. Ставьте её последней перед необязательным `RETURN`. В одном блоке разрешена одна такая команда. Перед ней можно создавать и изменять данные.

### Источники и области имён

| Начало выборки | Что можно адресовать |
|---|---|
| `MATCH (n)` или `MATCH NODE AS n` | Все узлы. У узлов в скобках допустимы тип и карта свойств, например `(n:Order {paid: TRUE})` |
| `MATCH (a)-[e]->(b)` | Источник `a`, ребро `e` либо цель `b`. Направление задаёт стрелка |
| `MATCH NODE AS a <--(b)` | Связанная пара узлов, переход начинается с `a` |
| `MATCH EDGE AS e` | Все рёбра, в том числе параллельные |
| `MATCH FRAGMENT AS f` | Фрагменты. Для них доступно удаление. Свойств и назначаемых типов у фрагментов нет |

Для графовых условий доступны [фиксированные шаблоны](paths.md) с именами, типами, картами свойств, входящими и исходящими рёбрами и ветвями. Путь переменной длины, `OPTIONAL MATCH`, `WITH`, `ORDER BY`, `LIMIT` или `OFFSET` между этой выборкой и действием не допускаются.

1. Выборка читает состояние после предыдущих команд блока. Имена в шаблоне и `WHERE` локальны. Привязки предшествующего `LET` и текущая строка `WRITE FOR` там недоступны. Параметры запроса доступны.
2. Исполнитель собирает уникальные GraphID цели до начала изменений. Если несколько совпадений указали на один объект, действие выполняется один раз. В разных итерациях пакета тот же ID может быть выбран снова.
3. Исполнитель обрабатывает цели в порядке их числовых GraphID. Из имён шаблона в присваиваниях и внешнем `RETURN` доступна только цель. Её имя не должно совпадать с именем, уже занятым в блоке. Предшествующие привязки блока доступны в присваиваниях и результате.
4. После всех изменений текущей итерации `RETURN` формирует по строке на выбранный ID. Если совпадений нет, результат пуст. Команды, выполненные до `MATCH`, всё равно фиксируются при успехе блока.

### UPDATE по шаблону

Цель `UPDATE` должна быть узлом или ребром. Формы `SET` те же, что для [обычного UPDATE](write.md#несколько-свойств-в-одной-команде). Условие `WHERE` может обращаться ко всем именам шаблона, но `UPDATE b SET source = a.name` недопустим. Для переноса значений из других привязок получите их отдельным чтением с группировкой по цели и передайте [таблицу изменений](write.md#пакетная-запись) в `WRITE FOR`. Это две транзакции.
```text
WRITE {
  MATCH (a)-[e]->(b)
  UPDATE b SET visits = COALESCE(int(b.visits), 0) + 1;
  RETURN b.name, b.visits
}
```

**Ответ** — `(name = 'Казань', visits = 1)`, `(name = 'Нижний Новгород', visits = 1)`.

```text
WRITE {
  LET origin = NODE('node-1:1');
  MATCH EDGE AS e WHERE e.hours IS NOT NULL
  UPDATE e SET {origin: origin.name, minutes: int(e.hours) * 60};
  RETURN e.hours, e.minutes, e.origin
}
```

**Ответ** — `(hours = 4, minutes = 240, origin = 'Москва')`, `(hours = 6, minutes = 360, origin = 'Москва')`.

### Назначение и снятие типа по выборке

`ADD TYPE` назначает явный тип, `REMOVE TYPE` снимает его. Вид типа должен соответствовать цели — узлу или ребру. Тип объявляют отдельным запросом. Если после назначения типа у любой цели отсутствует обязательное свойство, при фиксации откатывается весь блок. `IF NOT EXISTS` пропускает повторное назначение. Другие условные формы перечислены [ниже](#условные-изменения-и-словари).

```text
CREATE TYPE Leg ON EDGE EXPLICIT (minutes int NOT NULL)
```

**Ответ** — `action = CREATE, kind = TYPE, name = LEG`.

```text
WRITE {
  MATCH EDGE AS e WHERE e.minutes IS NOT NULL
  ADD IF NOT EXISTS TYPE Leg TO e;
  RETURN e.minutes, TYPES(e) AS assigned
}
```

**Ответ** — `(minutes = 240, assigned = ['LEG'])`, `(minutes = 360, assigned = ['LEG'])`.

Снятие типа сохраняет объект, его связи и свойства. Для [вычисляемого типа](query-types.md) изменяйте поля, от которых зависит условие.
```text
WRITE {
  MATCH (a)-[e:Leg]->(b) WHERE e.minutes > 300
  REMOVE TYPE Leg FROM e;
  RETURN e.minutes, TYPES(e) AS remaining
}
```

**Ответ** — `minutes = 360, remaining = []`.

### DELETE по выборке

`DELETE` удаляет каждую выбранную цель. Для имени из `MATCH` форма `DELETE IF EXISTS` недоступна. При отсутствии совпадений результат пуст. Удалённая цель в `RETURN` даёт `NULL`, а её `_id` сохраняет прежний GraphID.
```text
WRITE {
  CREATE NODE AS place;
  CREATE EDGE FROM place TO place AS temp SET status = 'expired';
  MATCH EDGE AS e WHERE e.status = 'expired'
  DELETE e;
  RETURN e._id AS deletedId, e
}
```

**Ответ** — `deletedId = edge-4:1, e = NULL`.

У фрагмента `_owner` содержит GraphID узла или ребра. Условие `IN` принимает [подзапрос](query-subqueries.md) со списком ID владельцев. `DELETE f CASCADE` удаляет фрагмент вместе с участниками. Проверьте [последствия для общих участников и защиту владельца](write.md#каскад).
```text
WRITE {
  CREATE NODE AS owner SET marker = 'archive';
  CREATE NODE AS child;
  CREATE FRAGMENT FOR owner AS detail;
  ADD child TO detail;
  MATCH FRAGMENT AS f
  WHERE f._owner IN (FROM NODE AS n WHERE n.marker = 'archive' RETURN n._id)
  DELETE f CASCADE;
  RETURN owner, f, child
}
```

**Ответ** — `owner = node-5:1, f = NULL, child = NULL`.

## Выборка для состава фрагмента

```ebnf
MemberSelection = "{" WriteSelection "RETURN" Identifier "}" .
```

У `CREATE FRAGMENT … WITH MEMBERS` та же выборка, что и у изменения по `MATCH`. Вместо действия требуется `RETURN` с одним именем узла или ребра. Уточнять свойство, возвращать `_id`, переименовывать столбец или указывать два имени нельзя. Повторяющиеся GraphID устраняются. Выборка без совпадений создаёт пустой фрагмент.

Связанные объекты автоматически не включаются. Для смешанного набора узлов и рёбер используйте [список GraphID](write.md#список-graphid) или несколько `ADD`. Выборки для состава и заключительная команда `MATCH` расходуют общий лимит числа целей.
```text
WRITE {
  CREATE NODE AS owner;
  CREATE FRAGMENT FOR owner WITH MEMBERS {
    MATCH (a)-->(b) WHERE b.name = 'Казань' RETURN b
  } AS f;
  RETURN f._id AS groupId
}
```

**Ответ** — `fragment-3:1`.

## Создание по ключу

```ebnf
MergeNode = "MERGE" "NODE" "KEY" AttributeName "=" AttributeValue
            "AS" Identifier [ SetClause ] .
MergeEdge = "MERGE" "EDGE" "FROM" NodeReference "TO" NodeReference
            "KEY" AttributeName "=" AttributeValue "AS" Identifier [ SetClause ] .
```

`MERGE` ищет объект по одному свойству. Должны совпасть имя свойства, тип значения и само значение. Например, строка `'1'` и число `1` образуют разные ключи. Для ребра дополнительно должны совпасть обе вершины в заданном направлении. Рёбра в противоположных направлениях различны даже при равных ключах.

| Число совпадений | Поведение |
|---|---|
| 0 | Создать объект, записать свойство-ключ, связать с именем из `AS`, затем выполнить `SET` |
| 1 | Связать найденный объект с именем из `AS`, затем выполнить `SET` |
| Больше 1 | Прервать блок с `FailedPrecondition`. Ни один из кандидатов не выбирается |

### Условия и стоимость MERGE

- Допустим один ключ. Литерал `NULL` недопустим уже при компиляции. Если вычисленное значение ключа оказывается `NULL`, команда завершается ошибкой. Объекты без ключа или со значением `NULL` не считаются совпадениями.
- В том же `SET` нельзя менять ключ, даже передав его в словаре. Встроенного `OF TYPE` у `MERGE` нет. Используйте `ADD IF NOT EXISTS TYPE` после привязки.
- Поиск просматривает объекты выбранного вида внутри транзакции. При обработке таблицы такой поиск повторяется для каждой строки. Другие команды могут создать дубликаты ключа. Для общей гарантии уникальности свойства задайте [UNIQUE](query-catalog.md#ограничения-для-свойств). Учитывайте, что для `MERGE EDGE` важны концы, а ограничение на одно свойство само по себе их не учитывает.
- Повторяемость зависит от `SET`. Повторное присваивание `km = 820` даёт прежнее значение, а выражение с прибавлением единицы изменит его снова.

```text
WRITE {
  MERGE NODE KEY code = 'A' AS a SET name = 'Север';
  MERGE NODE KEY code = 'B' AS b SET name = 'Юг';
  MERGE EDGE FROM a TO b KEY route = 'direct' AS e SET km = 820;
  RETURN a._id AS fromId, b._id AS toId, e._id AS edgeId, e.km
}
```

**Ответ** — `fromId = node-8:1, toId = node-9:1, edgeId = edge-5:1, km = 820`.

```text
WRITE {
  MERGE NODE KEY code = 'A' AS a;
  MERGE NODE KEY code = 'B' AS b;
  MERGE EDGE FROM b TO a KEY route = 'direct' AS back;
  RETURN back
}
```

**Ответ** — `edge-6:1 (node-9:1 → node-8:1, route = 'direct')`.

## Состав фрагментов, копирование и переназначение концов

### MOVE

```ebnf
MoveCommand = "MOVE" MetaReference "FROM" FragmentReference "TO" FragmentReference .
```

`MOVE` снимает одно прямое включение и создаёт другое. Перемещается ссылка на узел или ребро. Не меняются GraphID участника, его свойства, связи, владение и включения в другие фрагменты.

Участник и оба фрагмента должны существовать. Если включения в исходном фрагменте нет или целевой уже содержит участника, запрос завершается ошибкой. Обе части переноса и остальные изменения блока откатываются. Для условного поведения используйте пару `REMOVE IF EXISTS` и `ADD IF NOT EXISTS`, учитывая различие в проверках.
```text
WRITE {
  CREATE NODE AS a;
  CREATE NODE AS b;
  CREATE NODE AS child SET code = 'X';
  CREATE FRAGMENT FOR a AS src;
  CREATE FRAGMENT FOR b AS dst;
  ADD child TO src;
  MOVE child FROM src TO dst;
  RETURN src._id AS sourceId, dst._id AS destinationId, child._id AS memberId
}
```

**Ответ** — `sourceId = fragment-4:1, destinationId = fragment-5:1, memberId = node-12:1`.

### COPY

```ebnf
CopyCommand = "COPY" ( MetaReference "AS" Identifier [ SetClause ]
                     | FragmentReference "FOR" MetaReference "AS" Identifier ) .
```

Копия получает новый GraphID. `SET` на копии узла или ребра выполняется **после** копирования свойств, поэтому может читать уже скопированные значения. К ним применимы [правила смены типа](write.md#несколько-свойств-в-одной-команде).

| Исходный объект | Что переносится | Что остаётся общим или не переносится |
|---|---|---|
| Узел | Пользовательские свойства | Новых рёбер у копии нет |
| Ребро | Свойства и направление между теми же двумя узлами | Узлы-концы сохраняют свои ID |
| Фрагмент | Прямые включения для указанного нового владельца | Участники и их вложенные фрагменты остаются общими |

У нового узла или ребра нет прежних явных назначений типов, включений и собственного фрагмента. Вычисляемые типы зависят от свойств получившегося объекта. Свойства типа GraphID копируются с прежним значением, ссылки в них не перенаправляются. Если копия нарушает ограничения, например повторяет уникальный код, скорректируйте его в `SET` до фиксации.

Владельцем копии может стать узел или ребро без собственного фрагмента. Снятие включения в копии не меняет исходный фрагмент. Удаление общего объекта затрагивает оба фрагмента.
```text
WRITE {
  COPY NODE('node-1:1') AS city SET name = 'Копия Москвы';
  COPY EDGE('edge-1:1') AS express SET name = 'Дублёр';
  COPY FRAGMENT('fragment-1:1') FOR city AS detail;
  REMOVE NODE('node-2:1') FROM detail;
  RETURN city, express, detail
}
```

**Ответ** — `city = node-13:1, express = edge-7:1, detail = fragment-6:1`.

### REWIRE

```ebnf
RewireCommand = "REWIRE" EdgeReference "FROM" NodeReference "TO" NodeReference .
```

Операция заменяет оба конца существующего ребра. Нужно указать оба узла, даже когда меняется один. Направление задаётся заново от `FROM` к `TO`. Ребро сохраняет GraphID, свойства, назначения типов, прямые включения и собственный фрагмент. Направления рёбер внутри этого фрагмента не меняются. Если хотя бы один из трёх объектов отсутствует, сервер вернёт `NotFound` и откатит блок.

```text
WRITE {
  LET e = EDGE('edge-1:1');
  REWIRE e FROM NODE('node-2:1') TO NODE('node-1:1');
  RETURN e
}
```

**Ответ** — `edge-1:1 (node-2:1 → node-1:1)`.

## Условные изменения и словари

`IF EXISTS` и `IF NOT EXISTS` применяются к конкретной операции. Они не скрывают синтаксические ошибки, неверную схему параметров, несовместимые типы или нарушение условий каталога.

| Форма | При каком условии допускается пропуск |
|---|---|
| `CREATE FRAGMENT IF NOT EXISTS FOR a AS f` | У `a` уже есть фрагмент. Его ID связывается с `f`, начальный состав повторно не применяется |
| `UPDATE IF EXISTS NODE($id) SET x = 1` | Узел отсутствует |
| `REMOVE IF EXISTS n.x` | Уже связанный объект удалён. Отсутствие ключа на существующем объекте допустимо и без оговорки |
| `ADD IF NOT EXISTS n TO f` | Прямое включение уже есть |
| `REMOVE IF EXISTS n FROM f` | Включения, объекта или фрагмента нет |
| `ADD IF NOT EXISTS TYPE T TO n` | Явный тип уже назначен существующему объекту |
| `REMOVE IF EXISTS TYPE T FROM n` | Явный тип не назначен или объект отсутствует |
| `DELETE IF EXISTS NODE($id)` | Цель отсутствует. Обычное удаление по ID тоже допускает повтор |

`SET` со словарём обновляет только перечисленные поля. Подробнее о [параметре mapValue](write.md#словарь-и-параметр).
```text
WRITE {
  LET a = NODE('node-2:1');
  CREATE FRAGMENT IF NOT EXISTS FOR a AS f;
  ADD IF NOT EXISTS NODE('node-1:1') TO f;
  UPDATE IF EXISTS a SET {active: TRUE, rank: 1};
  RETURN f._id, a.active, a.rank
}
```

**Ответ** — `_id = fragment-7:1, active = TRUE, rank = 1`.

## Ограничения для свойств

Сервер проверяет итоговое состояние всех изменений перед фиксацией. Если одно из них нарушает правило, не фиксируется ни одно. Определения и примеры `CREATE CONSTRAINT`, `NOT NULL`, `TYPE`, `UNIQUE`, `CHECK`, `SHOW CONSTRAINTS` и `DROP CONSTRAINT` собраны в [каталоге](query-catalog.md#ограничения-для-свойств).

## Именованные типы узлов и рёбер

В [справочнике типов](query-types.md) описано, как `CREATE TYPE`, `OF TYPE`, `IS TYPE`, `TYPES` и `FROM TYPE` взаимодействуют с присваиваниями. Для перехода со старого условия по свойствам к явному назначению см. [назначение типа по выборке](query-types.md#назначить-тип-существующим-заказам).

[Блок WRITE и пакетная запись](write.md) · [Транзакции](transactions.md) · [Справочник MDB Query](query.md)
