# Управление мастер-данными (MDM) поставщиков

[Загрузить данные](suppliers.md) · [Все модели](../../README.md#что-можно-построить-на-metagraphdb) · [English](#english)

Поставщик сменил склад возврата. В ERP и на портале уже указан WH-12, а служба поддержки по-прежнему видит в CRM склад WH-07. В заявке поставщика есть только номер карточки на портале — `P-0040`. Сотруднику нужно найти соответствующую запись в CRM и проверить адрес по договору.

Одна мастер-запись объединяет три исходные карточки. В её фрагмент входит и подтверждённый факт со ссылкой на действующую редакцию договора. В этой модели приоритет имеет договор. Исходные значения сохраняются, поэтому расхождение можно проследить до конкретной системы.

![У поставщика S-0040 договор V2-0040 указывает склад WH-12. Из трёх записей исправление требуется только в CRM.](../brand/mdm.png)

## English

**Supplier master data management (MDM)**

A supplier reports a warehouse change using portal ID P-0040. Support needs the corresponding CRM ID. Each master record contains the original CRM, ERP and portal records alongside a fact backed by a contract revision. The contract determines the canonical warehouse. The import supplies the identity mappings and preserves conflicting values for review.

<details>
<summary>Diagram in English</summary>

![The contract specifies WH-12. Only CRM record C-0040 still lists WH-07.](../brand/mdm.en.png)

</details>

## Запросы / Queries

[Загрузите справочник поставщиков](suppliers.md) один раз для всех трёх примеров. Запускайте запросы по отдельности в Workspace.

[Load the supplier data](suppliers.md#english) once for all three examples. Run the queries separately in Workspace.

### От номера на портале к мастер-записи

Resolve portal ID P-0040 to the supplier ID.

```text
FROM NODE AS p WHERE p.ref_code = 'P-0040'
MATCH FRAGMENT card CONTAINING p DIRECTLY
RETURN NODE(card._owner).supplier_id AS vendor
```

| vendor |
| --- |
| S-0040 |

Обратный поиск находит фрагмент, в который входит карточка портала. Его владелец — поставщик.

### Сверка карточек

Read the original identifiers and warehouse values side by side.

```text
FROM NODE AS v WHERE v.supplier_id = 'S-0040'
MATCH MEMBER NODE rec IN FRAGMENT FRAGMENT_BY_ID(v._fragment)
WHERE rec.app IS NOT NULL
RETURN rec.app AS system_name, rec.ref_code AS record_id, rec.depot AS depot
ORDER BY system_name
```

| system_name | record_id | depot |
| --- | --- | --- |
| CRM | C-0040 | WH-07 |
| ERP | E-0040 | WH-12 |
| Portal | P-0040 | WH-12 |

Исправить нужно запись `C-0040`. Проверить [пункт договора, из которого взят WH-12](knowledge.md), можно в том же графе.

### Масштаб расхождения

Count suppliers with a mismatch by source system.

```text
FROM NODE AS v WHERE v.supplier_id IS NOT NULL
MATCH MEMBER NODE rec IN FRAGMENT FRAGMENT_BY_ID(v._fragment)
MATCH MEMBER NODE fact IN FRAGMENT FRAGMENT_BY_ID(v._fragment)
WHERE rec.app IS NOT NULL AND fact.return_site IS NOT NULL
  AND rec.depot <> fact.return_site
RETURN rec.app AS system_name, COUNT(DISTINCT v._id) AS vendors
GROUP BY system_name
```

| system_name | vendors |
| --- | --- |
| CRM | 200 |

В 200 карточках CRM остался прежний склад. Чтобы получить список для исправления, замените последние две строки на `RETURN rec.ref_code AS record_id, rec.depot AS before_site, fact.return_site AS after_site`.

Соответствие идентификаторов задаётся на этапе загрузки. Запрос не объединяет организации по сходству названий. Обновление CRM выполняет интеграция.

[Управление доступом](access.md) · [MDM](mdm.md) · [База знаний для ИИ](knowledge.md) · [MDB Query](../query.md)
