# Управление доступом (IAM) в системе закупок

[Загрузить данные](suppliers.md) · [Все модели](../../README.md#что-можно-построить-на-metagraphdb) · [English](#english)

В торговой сети адрес возврата меняют на портале поставщиков, а утверждают в ERP. По правилам сети эти действия должны выполнять разные сотрудники. Анна работает в закупках и подменяет коллегу в дежурной группе. На портале у неё есть только право на изменение. В ERP у неё есть только право на утверждение.

Внутри узла группы хранится состав сотрудников, внутри узла поставщика — его карточки из разных систем. Ребро от группы к карточке задаёт право. У Анны одна учётная запись в обеих группах. Карточки `P-0040` и `E-0040` входят в одну [мастер-запись](mdm.md). Поэтому Анна может сама утвердить своё изменение.

![У Анны есть право изменения через Buyers и право утверждения через Duty для одного поставщика S-0040.](../brand/access.png)

## English

**Identity and access management (IAM) for procurement**

A retailer requires two different people to submit and approve a change of return warehouse. Anna belongs to Buyers and covers a shift on Duty. Each group fragment contains its members. Permission edges point to records held in different systems. The supplier fragment ties both records to the same vendor. Checking each application separately misses the conflict.

<details>
<summary>Diagram in English</summary>

![Anna can edit P-0040 via Buyers and approve E-0040 via Duty. Both records belong to S-0040.](../brand/access.en.png)

</details>

## Запросы / Queries

[Загрузите справочник поставщиков](suppliers.md) один раз для всех трёх примеров. Запускайте запросы по отдельности в Workspace.

[Load the supplier data](suppliers.md#english) once for all three examples. Run the queries separately in Workspace.

### Откуда взялись права Анны

Trace both grants to their groups for supplier S-0040.

```text
FROM NODE AS v WHERE v.supplier_id = 'S-0040'
MATCH MEMBER NODE p IN FRAGMENT FRAGMENT_BY_ID(v._fragment)
MATCH (p)<-[g]-(team) WHERE g.permission IN ['edit', 'approve']
MATCH MEMBER NODE u IN FRAGMENT FRAGMENT_BY_ID(team._fragment)
WHERE u.login = 'anna'
RETURN p.ref_code AS record_id, team.team AS via, g.permission AS action
ORDER BY action
```

| record_id | via | action |
| --- | --- | --- |
| E-0040 | Duty | approve |
| P-0040 | Buyers | edit |

Начните с поставщика. Для каждой его карточки найдите группы, которым выданы права, затем проверьте, входит ли в них Анна.

### Проверка всех 1 000 поставщиков

Count suppliers where the same employee has both permissions.

```text
FROM NODE AS v WHERE v.supplier_id IS NOT NULL
MATCH MEMBER NODE p IN FRAGMENT FRAGMENT_BY_ID(v._fragment)
MATCH (p)<-[g]-(team) WHERE g.permission IN ['edit', 'approve']
MATCH MEMBER NODE u IN FRAGMENT FRAGMENT_BY_ID(team._fragment)
WITH v.supplier_id AS vendor, u.login AS employee,
     COUNT(DISTINCT g.permission) AS actions
GROUP BY vendor, employee HAVING actions = 2
RETURN employee, COUNT(*) AS conflicts
GROUP BY employee
```

| employee | conflicts |
| --- | --- |
| anna | 100 |

Для каждой пары «поставщик и сотрудник» запрос считает разные права. Два назначения на изменение сами по себе конфликта не создают.

**Проверка исправления.** В новой демобазе при подготовке данных замените `duty if i % 10 == 0 else review` на `review`. У Анны останется только `edit`, а второй запрос вернёт пустой список.

Пример проверяет снимок прав прикладной системы. В нём есть только разрешения через группы. Решение о доступе принимает приложение. [Роли самой MetagraphDB](../domain-rbac.md) настраиваются отдельно.

To test a reassignment, regenerate the data in a fresh demo with `review` instead of `duty if i % 10 == 0 else review`. Anna keeps only edit access. The conflict list is empty. This audit reads application grants. It does not configure database roles.

[Управление доступом](access.md) · [MDM](mdm.md) · [База знаний для ИИ](knowledge.md) · [MDB Query](../query.md)
