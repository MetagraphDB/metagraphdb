# Управление доступом в облачной инфраструктуре (IAM)

[Все модели](../../README.md#что-можно-построить-на-metagraphdb) · [Загрузка данных](#загрузка-данных) · [English](#english)

Система управления доступом объединяет каталоги сотрудников, служебные учётные записи, группы, роли и политики облачных проектов. Владельцам ресурсов нужен перечень действующих прав. Администраторам важны основания каждого назначения, аудиторам — пересечения прав и исключения из общих правил.

**Ребро «имеет доступ» раскрывается в граф оснований.** В него входят только назначения, которые дают этому субъекту конкретное право на конкретный ресурс. Одно правило роли может входить в графы доступа целой команды и нескольких сервисов.

![Два ребра чтения журнала раскрыты в пересекающиеся графы. Правило роли общее. Личное разрешение есть только у сотрудника.](../brand/access.png)

В учебной инфраструктуре **1 000 проектов, 1 000 сотрудников и два сервиса сбора журналов**. В каждом проекте есть своя группа, роль и журнал. Сотрудник получает роль через группу, сервис — напрямую. У сотрудника есть и личное разрешение. На схеме закрашенная область пересечения содержит общие узлы и одно общее ребро.

Приложение загружает снимок действующих прав и их оснований. В модели учитываются разрешения на чтение без запретов и временных условий. Пересчёт прав при изменении политик выполняет приложение. [Права пользователей самой MetagraphDB](../domain-rbac.md) настраиваются отдельно.

## English

**Cloud identity and access management**

An IAM inventory connects people and service accounts to groups, roles and cloud resources. Each effective access edge owns a graph of the grants that explain it. Multiple access edges can include the very same role grant. This supports access reviews, tracing inherited permissions, finding exceptions and assessing changes to shared policies.

<details>
<summary>Diagram in English</summary>

![The two read edges share a role grant. The employee also has an individual grant.](../brand/access.en.png)

</details>

The sample covers 1,000 projects, 1,000 employees and two regional log collectors. Employees inherit a role through a group and also have an individual grant. Collectors receive the role directly. The application supplies a snapshot of effective read permissions. The model omits deny rules and expiry. It is independent of database authentication.

## Загрузка данных

Это самостоятельный пример с синтетическими данными. Для него достаточно [демосервера и Workspace](../payment.md#запуск) и Python 3 со стандартной библиотекой. Примеры из других разделов загружать не нужно.

Start a fresh [demo and Workspace](../payment.md#english). This example uses synthetic data and runs independently. Expand the setup below. Run the first block once. Replace the two IDs in the Python 3 snippet with the returned values in column order. Paste the JSON output into the Workspace parameters field. Run the batch once, clear the field and run the read queries separately.

<details>
<summary>Подготовить граф в Workspace / Load the graph</summary>

Создайте две служебные учётные записи. Каждый сборщик читает журналы 500 проектов. Генератор выбирает сборщик по чётности номера проекта.

```text
WRITE {
  CREATE NODE AS east SET iam_id = 'collector-east', principal_kind = 'service';
  CREATE NODE AS west SET iam_id = 'collector-west', principal_kind = 'service';
  RETURN east._id AS id_0, west._id AS id_1
}
```

Скопируйте значения `id_0` и `id_1` из ответа в список `ids` в том же порядке. Запустите программу в Python 3. Скопируйте весь JSON в поле «Параметры» Workspace.

```python
import json

ids = ["node-12:1", "node-13:1"]
names = "engineer squad role logs policy".split()
prefixes = "user team reader logs rule".split()
cols = [{"name": k, "type": "QUERY_INPUT_TYPE_STRING"} for k in names]
cols.append({"name": "shared_id", "type": "QUERY_INPUT_TYPE_GRAPH_ID"})
rows = []
for i in range(1000):
    cells = [{"stringValue": f"{p}-{i:04d}"} for p in prefixes]
    cells.append({"graphId": ids[i % 2]})
    rows.append({"values": cells})
print(json.dumps({"projects": {"rowBatch": {"columns": cols, "rows": rows}}}))
```

Выполните [пакетную запись](../write.md#пакетная-запись) один раз. В ответе будет 1 000 строк. Очистите поле «Параметры». Для повторной загрузки перезапустите демосервер и начните с первого блока. Повторная запись в прежнюю базу создаст дубликаты.

```text
WRITE FOR r IN $projects {
  CREATE NODE AS human SET iam_id = r.engineer, principal_kind = 'employee';
  LET bot = NODE(r.shared_id);
  CREATE NODE AS squad SET iam_id = r.squad;
  CREATE NODE AS role SET iam_id = r.role;
  CREATE NODE AS logs SET iam_id = r.logs;
  CREATE EDGE FROM human TO squad AS membership SET basis = 'member';
  CREATE EDGE FROM squad TO role AS inherited SET basis = 'assigned';
  CREATE EDGE FROM bot TO role AS assigned SET basis = 'assigned';
  CREATE EDGE FROM role TO logs AS policy SET basis = 'read', policy_id = r.policy;
  CREATE EDGE FROM human TO logs AS specialGrant SET basis = 'exception';
  CREATE EDGE FROM human TO logs AS a SET effective = 'read';
  CREATE FRAGMENT FOR a AS fa;
  ADD human TO fa; ADD squad TO fa; ADD role TO fa; ADD logs TO fa;
  ADD membership TO fa; ADD inherited TO fa; ADD policy TO fa; ADD specialGrant TO fa;
  CREATE EDGE FROM bot TO logs AS b SET effective = 'read';
  CREATE FRAGMENT FOR b AS fb;
  ADD bot TO fb; ADD role TO fb; ADD logs TO fb;
  ADD assigned TO fb; ADD policy TO fb;
  RETURN logs.iam_id AS resource_id
}
```

</details>

## Инвентаризация прав

List effective permissions without expanding the underlying grants.

```text
FROM NODE AS u WHERE u.iam_id = 'user-0042'
MATCH (u)-[a]->(dst) WHERE a.effective IS NOT NULL
RETURN dst.iam_id AS resource_id, a.effective AS permission
```

| resource_id | permission |
| --- | --- |
| logs-0042 | read |

У сотрудника одно право чтения журнала. Число оснований на этом уровне не влияет на количество строк.

## Объяснение доступа

Expand the access edge into group membership, role assignments, policy grants and exceptions.

```text
FROM EDGE AS a WHERE a.effective = 'read' AND NODE(a._from).iam_id = 'user-0042'
MATCH MEMBER EDGE e IN FRAGMENT FRAGMENT_BY_ID(a._fragment)
RETURN e.basis AS reason, NODE(e._from).iam_id AS origin,
       NODE(e._to).iam_id AS destination
ORDER BY reason
```

| reason | origin | destination |
| --- | --- | --- |
| assigned | team-0042 | reader-0042 |
| exception | user-0042 | logs-0042 |
| member | user-0042 | team-0042 |
| read | reader-0042 | logs-0042 |

Три ребра образуют путь от пользователя через группу и роль к журналу. Четвёртое ребро связывает пользователя с журналом напрямую.

## Последствия изменения политики

Trace a role grant back to every effective permission that uses it.

```text
FROM EDGE AS p WHERE p.policy_id = 'rule-0042'
MATCH FRAGMENT f CONTAINING p DIRECTLY
RETURN NODE(EDGE(f._owner)._from).iam_id AS principal,
       NODE(EDGE(f._owner)._to).iam_id AS resource_id
ORDER BY principal
```

| principal | resource_id |
| --- | --- |
| collector-east | logs-0042 |
| user-0042 | logs-0042 |

В пересмотр попадут обе записи. Если убрать это правило, у сотрудника сохранится личное разрешение. У сервиса другого основания в снимке нет.

## Поиск дублирующих назначений

Count effective permissions with one or two independent grant paths.

```text
FROM EDGE AS a WHERE a.effective = 'read'
MATCH MEMBER EDGE e IN FRAGMENT FRAGMENT_BY_ID(a._fragment)
WHERE e.basis IN ['read', 'exception']
WITH a._id AS grant_id, COUNT(*) AS routes
GROUP BY grant_id
RETURN routes, COUNT(*) AS grants
GROUP BY routes ORDER BY routes
```

| routes | grants |
| --- | --- |
| 1 | 1000 |
| 2 | 1000 |

В этой схеме каждая цепочка завершается одним из двух рёбер — правилом роли или личным разрешением. Поэтому здесь можно считать последние рёбра. Для произвольной иерархии ролей несколько путей могут иметь общее последнее ребро.

## Охват служебных учётных записей

Measure how many distinct resources each collector can read.

```text
FROM NODE AS bot WHERE bot.principal_kind = 'service'
MATCH (bot)-[a]->(dst) WHERE a.effective = 'read'
RETURN bot.iam_id AS service_id, COUNT(DISTINCT dst._id) AS resources
GROUP BY service_id ORDER BY service_id
```

| service_id | resources |
| --- | --- |
| collector-east | 500 |
| collector-west | 500 |

У одной служебной учётной записи один идентификатор во всех проектах региона. По нему можно собрать перечень ресурсов для пересмотра прав.

[Фрагменты и вложенность](../fragments.md) · [MDB Query](../query.md) · [Все модели](../../README.md#что-можно-построить-на-metagraphdb) · [All models](../../README.en.md#what-can-you-build-with-metagraphdb)
