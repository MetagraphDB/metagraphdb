# Управление мастер-данными промышленного каталога (MDM)

[Все модели](../../README.md#что-можно-построить-на-metagraphdb) · [Загрузка данных](#загрузка-данных) · [English](#english)

Производитель ведёт линейки оборудования, спецификации изделий и справочник комплектующих. Конструкторы описывают детали в PLM, заводы используют собственные коды ERP. Каталог связывает эти коды, хранит исходные и эталонные характеристики, показывает применяемость деталей и позволяет оценить масштаб изменения спецификации.

**Узел серии содержит модели изделий. Внутри каждой модели — её состав.** У двух моделей разные корпуса, но один и тот же двигатель. В узле двигателя хранится граф соответствий между записями PLM и ERP. Обе спецификации включают этот узел целиком.

![В серию F-0042 входят два насоса с разными корпусами. В пересечении их спецификаций находятся уплотнение X и двигатель M-0042 со связанными записями PLM и ERP.](../brand/mdm.png)

В каталоге **1 000 серий, 2 000 моделей насосов, 1 000 типов двигателей и два типа уплотнений**. Двигатель общий для двух моделей одной серии. Уплотнение встречается сразу во многих сериях. Узлы обозначают типы деталей в справочнике. У каждого физического экземпляра изделия может быть свой серийный номер.

Загрузчик задаёт соответствие кодов и выбирает мощность из PLM как эталон. Исходная характеристика ERP остаётся доступной для проверки. Система сопоставления записей и правила приоритета источников находятся на стороне приложения.

## English

**Industrial master data management**

An industrial catalogue reconciles product families, bills of materials and part identifiers from engineering and manufacturing. A family node contains product nodes. Each product owns a bill of materials. Two products can include the very same motor node, which in turn contains the mapping between PLM and ERP records. This supports identity resolution, source reconciliation and where-used analysis across product families.

<details>
<summary>Diagram in English</summary>

![Two pumps in F-0042 share seal X and motor M-0042. The motor contains the PLM and ERP source records.](../brand/mdm.en.png)

</details>

The sample has 1,000 families, 2,000 pump models, 1,000 motor types and two seal types. Shared components represent catalogue entries. The import supplies the identity mappings and uses PLM power ratings as the reference while retaining the original ERP values.

## Загрузка данных

Это самостоятельный пример с синтетическими данными. Для него достаточно [демосервера и Workspace](../payment.md#запуск) и Python 3 со стандартной библиотекой. Примеры из других разделов загружать не нужно.

Start a fresh [demo and Workspace](../payment.md#english). This example uses synthetic data and runs independently. Expand the setup below. Run the first block once. Replace the two IDs in the Python 3 snippet with the returned values in column order. Paste the JSON output into the Workspace parameters field. Run the batch once, clear the field and run the read queries separately.

<details>
<summary>Подготовить граф в Workspace / Load the graph</summary>

Создайте две общие записи уплотнений. Для каждой серии загрузчик создаст две модели и один двигатель. У двигателей с номером, кратным семи, мощность в ERP на 1 кВт выше эталона.

```text
WRITE {
  CREATE NODE AS sealX SET seal_id = 'X';
  CREATE NODE AS sealY SET seal_id = 'Y';
  RETURN sealX._id AS id_0, sealY._id AS id_1
}
```

Скопируйте значения `id_0` и `id_1` из ответа в список `ids` в том же порядке. Запустите программу в Python 3. Скопируйте весь JSON в поле «Параметры» Workspace.

```python
import json

ids = ["node-12:1", "node-13:1"]
names = "series compact industrial motor erp plm small large".split()
prefixes = "F A B M ERP PLM C D".split()
cols = [{"name": k, "type": "QUERY_INPUT_TYPE_STRING"} for k in names]
cols += [{"name": k, "type": "QUERY_INPUT_TYPE_INT64"} for k in ("rated", "local")]
cols.append({"name": "shared_id", "type": "QUERY_INPUT_TYPE_GRAPH_ID"})
rows = []
for i in range(1000):
    cells = [{"stringValue": f"{p}-{i:04d}"} for p in prefixes]
    rated = [15, 22, 30, 45][i % 4]
    local = rated if i % 7 else rated + 1
    cells += [{"integerValue": str(v)} for v in (rated, local)]
    cells.append({"graphId": ids[i % 2]})
    rows.append({"values": cells})
print(json.dumps({"families": {"rowBatch": {"columns": cols, "rows": rows}}}))
```

Выполните [пакетную запись](../write.md#пакетная-запись) один раз. В ответе будет 1 000 строк. Очистите поле «Параметры». Для повторной загрузки перезапустите демосервер и начните с первого блока. Повторная запись в прежнюю базу создаст дубликаты.

```text
WRITE FOR r IN $families {
  CREATE NODE AS family SET series_id = r.series;
  CREATE NODE AS pumpA SET sku = r.compact;
  CREATE NODE AS pumpB SET sku = r.industrial;
  CREATE NODE AS motor SET component_id = r.motor, power_kw = r.rated;
  CREATE NODE AS erp SET source_system = 'ERP', external_code = r.erp, power_kw = r.local;
  CREATE NODE AS plm SET source_system = 'PLM', external_code = r.plm, power_kw = r.rated;
  CREATE EDGE FROM plm TO erp AS mapping SET link_type = 'same_component';
  CREATE FRAGMENT FOR motor AS codes;
  ADD erp TO codes; ADD plm TO codes; ADD mapping TO codes;
  CREATE NODE AS bodyA SET casing = r.small;
  CREATE NODE AS bodyB SET casing = r.large;
  CREATE FRAGMENT FOR pumpA AS specA;
  ADD motor TO specA; ADD bodyA TO specA;
  CREATE FRAGMENT FOR pumpB AS specB;
  ADD motor TO specB; ADD bodyB TO specB;
  LET seal = NODE(r.shared_id);
  ADD seal TO specA; ADD seal TO specB;
  CREATE FRAGMENT FOR family AS catalog;
  ADD pumpA TO catalog; ADD pumpB TO catalog;
  RETURN family.series_id AS series_id
}
```

</details>

## Поиск эталонной записи по внешнему коду

Resolve an ERP code to the canonical component and its power rating.

```text
FROM NODE AS erp WHERE erp.external_code = 'ERP-0042'
MATCH FRAGMENT f CONTAINING erp DIRECTLY
RETURN NODE(f._owner).component_id AS part, NODE(f._owner).power_kw AS kw
```

| part | kw |
| --- | --- |
| M-0042 | 30 |

Карточка ERP входит во фрагмент двигателя. По владельцу фрагмента можно получить код детали и эталонную мощность.

## Сопоставление источников

Compare source identifiers and original ratings for one component.

```text
FROM NODE AS item WHERE item.component_id = 'M-0042'
MATCH MEMBER NODE rec IN FRAGMENT FRAGMENT_BY_ID(item._fragment)
RETURN rec.external_code AS source_id, rec.power_kw AS kw
ORDER BY source_id
```

| source_id | kw |
| --- | --- |
| ERP-0042 | 31 |
| PLM-0042 | 30 |

В обеих системах описан один тип двигателя. В справочнике сохранены оба исходных значения.

## Применяемость комплектующих

Find every product that directly uses a component.

```text
FROM NODE AS motor WHERE motor.component_id = 'M-0042'
MATCH FRAGMENT f CONTAINING motor DIRECTLY
RETURN NODE(f._owner).sku AS product ORDER BY product
```

| product |
| --- |
| A-0042 |
| B-0042 |

Обе спецификации ссылаются на один узел M-0042. Для поиска не нужны коды насосов.

## Переход от заводского кода к серии

Trace a source record through the component and the products to the family.

```text
FROM NODE AS src WHERE src.external_code = 'ERP-0042'
MATCH FRAGMENT f CONTAINING src TRANSITIVELY WITH DEPTH AS d
WHERE d = 3
RETURN NODE(f._owner).series_id AS series_id, d AS depth
```

| series_id | depth |
| --- | --- |
| F-0042 | 3 |

На глубине 1 находится двигатель, на глубине 2 — две модели, на глубине 3 — серия. Обратный обход возвращает общий фрагмент серии один раз.

## Контроль качества справочников

Group discrepancies by source system for the entire catalogue.

```text
FROM NODE AS motor WHERE motor.component_id IS NOT NULL
MATCH MEMBER NODE rec IN FRAGMENT FRAGMENT_BY_ID(motor._fragment)
WHERE rec.power_kw <> motor.power_kw
RETURN rec.source_system AS system_name, COUNT(*) AS mismatches
GROUP BY system_name
```

| system_name | mismatches |
| --- | --- |
| ERP | 143 |

В 143 записях ERP мощность расходится с эталоном. При загрузке это расхождение было задано для номеров 0, 7, …, 994.

## Оценка масштаба замены детали

Count affected bills of materials and product families separately.

```text
FROM NODE AS seal WHERE seal.seal_id = 'X'
MATCH FRAGMENT f CONTAINING seal TRANSITIVELY WITH DEPTH AS d
RETURN d AS depth, COUNT(*) AS containers
GROUP BY depth ORDER BY depth
```

| depth | containers |
| --- | --- |
| 1 | 1000 |
| 2 | 500 |

Уплотнение X входит в 1 000 спецификаций из 500 серий. Подсчёт по уровням позволяет отдельно планировать пересмотр моделей и выпуск новых редакций каталога.

[Фрагменты и вложенность](../fragments.md) · [MDB Query](../query.md) · [Все модели](../../README.md#что-можно-построить-на-metagraphdb) · [All models](../../README.en.md#what-can-you-build-with-metagraphdb)
