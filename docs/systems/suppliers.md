# Закупки и возвраты в торговой сети

[Управление доступом](access.md) · [MDM](mdm.md) · [База знаний для ИИ](knowledge.md) · [English](#english)

Три примера используют один граф. Загрузите данные один раз в [новую демобазу](../payment.md). Понадобятся Workspace и Python 3 без дополнительных пакетов. Все данные вымышлены.

У 1 000 поставщиков по три карточки и два сохранённых ответа. В сети сменился склад возврата с WH-07 на WH-12. В справочнике сохранены утверждённые условия и исходные значения из каждой системы. Для разбора одного случая во всех примерах выбран поставщик `S-0040`.

## English

Start a fresh [demo and Workspace](../payment.md#english). This synthetic dataset has 1,000 suppliers, 3,000 source records and 2,000 saved replies. Run the first block once. Copy its three group IDs into the Python 3 snippet in column order. Paste the JSON output into the Workspace parameters field. Run the batch once, clear the field and follow any of the three links below. The examples share one graph.

[Access management](access.md#english) · [Master data](mdm.md#english) · [AI knowledge base](knowledge.md#english)

## 1. Создайте сотрудников и группы

Выполните первый блок в Workspace. В закупках (`Buyers`) работают Анна и Борис. В дежурную группу (`Duty`) входят Анна и Вера. В группе проверки (`Review`) состоит только Вера.

```text
WRITE {
  CREATE NODE AS anna SET login = 'anna';
  CREATE NODE AS boris SET login = 'boris';
  CREATE NODE AS vera SET login = 'vera';
  CREATE NODE AS buyers SET team = 'Buyers';
  CREATE FRAGMENT FOR buyers AS buy;
  ADD anna TO buy; ADD boris TO buy;
  CREATE NODE AS duty SET team = 'Duty';
  CREATE FRAGMENT FOR duty AS shift;
  ADD anna TO shift; ADD vera TO shift;
  CREATE NODE AS audit SET team = 'Review';
  CREATE FRAGMENT FOR audit AS reviewTeam;
  ADD vera TO reviewTeam;
  RETURN buyers._id AS buyers_id, duty._id AS duty_id, audit._id AS review_id
}
```

## 2. Подготовьте данные поставщиков

Подставьте значения `buyers_id`, `duty_id` и `review_id` из ответа вместо трёх идентификаторов в начале программы. Запустите её в Python 3. Скопируйте весь JSON в поле «Параметры» Workspace.

```python
import json

buyers, duty, review = 'node-15:1', 'node-16:1', 'node-17:1'
names = 'sid crm erp portal old_doc new_doc old_answer new_answer crm_site'
cols = [{"name": k, "type": "QUERY_INPUT_TYPE_STRING"} for k in names.split()]
cols += [{"name": k, "type": "QUERY_INPUT_TYPE_GRAPH_ID"} for k in ("editors", "reviewers")]
cols.append({"name": "published", "type": "QUERY_INPUT_TYPE_BOOL"})
rows = []
for i in range(1000):
    keys = [f"{p}-{i:04d}" for p in ("S", "C", "E", "P", "V1", "V2", "A", "B")]
    keys.append("WH-07" if i % 5 == 0 else "WH-12")
    cells = [{"stringValue": s} for s in keys]
    cells += [{"graphId": buyers}, {"graphId": duty if i % 10 == 0 else review}]
    cells.append({"boolValue": i % 4 == 0})
    rows.append({"values": cells})
print(json.dumps({"vendors": {"rowBatch": {"columns": cols, "rows": rows}}}))
```

У каждого десятого поставщика право утверждения передано дежурной группе. У каждого пятого остался старый склад в CRM. У каждого четвёртого в чате доступен ответ по прежней редакции договора. Для поставщика с номером 40 выполняются все три условия.

## 3. Загрузите граф

Выполните блок один раз. Он вернёт 1 000 строк с кодами поставщиков. Очистите поле «Параметры». Если нужно повторить загрузку, перезапустите демосервер и начните с первого шага. Повторная запись в ту же базу создаст дубликаты.

```text
WRITE FOR r IN $vendors {
  LET editors = NODE(r.editors);
  LET reviewers = NODE(r.reviewers);
  CREATE NODE AS supplier SET supplier_id = r.sid;
  CREATE NODE AS crm SET app = 'CRM', ref_code = r.crm, depot = r.crm_site;
  CREATE NODE AS erp SET app = 'ERP', ref_code = r.erp, depot = 'WH-12';
  CREATE NODE AS portal SET app = 'Portal', ref_code = r.portal, depot = 'WH-12';
  CREATE FRAGMENT FOR supplier AS card;
  ADD crm TO card; ADD erp TO card; ADD portal TO card;
  CREATE EDGE FROM editors TO portal AS edit SET permission = 'edit';
  CREATE EDGE FROM reviewers TO erp AS approve SET permission = 'approve';

  CREATE NODE AS oldDoc SET clause = r.old_doc, in_force = false;
  CREATE NODE AS newDoc SET clause = r.new_doc, in_force = true;
  CREATE NODE AS oldFact SET return_site = 'WH-07';
  CREATE NODE AS newFact SET return_site = 'WH-12';
  CREATE EDGE FROM oldFact TO oldDoc AS oldProof SET evidence = 'returns';
  CREATE EDGE FROM newFact TO newDoc AS newProof SET evidence = 'returns';
  ADD newFact TO card; ADD newDoc TO card; ADD newProof TO card;
  CREATE NODE AS a SET reply_id = r.old_answer, published = r.published;
  CREATE NODE AS b SET reply_id = r.new_answer, published = true;
  CREATE EDGE FROM supplier TO a AS first SET medium = 'chat';
  CREATE EDGE FROM supplier TO b AS second SET medium = 'web';
  CREATE FRAGMENT FOR first AS chat;
  ADD oldFact TO chat; ADD oldDoc TO chat; ADD oldProof TO chat;
  CREATE FRAGMENT FOR second AS web;
  ADD newFact TO web; ADD newDoc TO web; ADD newProof TO web;
  RETURN supplier.supplier_id AS vendor
}
```

## 4. Проверьте результат

- [Управление доступом](access.md) — у Анны 100 поставщиков, для которых она может и предложить, и утвердить изменение.
- [MDM](mdm.md) — у 200 поставщиков в CRM указан старый склад.
- [База знаний для ИИ](knowledge.md) — 250 опубликованных ответов в чате по-прежнему ссылаются на старые условия.

[Пакетная запись](../write.md#пакетная-запись) · [Параметры запросов](../query-parameters.md) · [Все модели](../../README.md#что-можно-построить-на-metagraphdb)
