# Управление мастер-данными / Master Data Management

[Все модели](../../README.md#что-можно-построить-на-metagraphdb) · [All models](../../README.en.md#what-can-you-build-with-metagraphdb) · [Запуск / Setup](../payment.md) · [MDB Query](../query.md)

В портфеле Coast две организации используют адрес Dock-4. CRM хранит его как адрес офиса North, ERP — как адрес доставки Harbor. Внутри каждой мастер-записи хранится связь с общим адресом. Назначение адреса записано на этой связи.

![Управление мастер-данными / Master Data Management](../brand/mdm.png)

После сопоставления идентификаторов интеграционный сервис записывает связи с CRM и ERP. Перед исправлением адреса оператор видит затронутые записи и назначение адреса в каждой из них. Если переезжает только офис, для North можно указать новый адрес, сохранив Dock-4 для Harbor.

## English

Two Coast accounts share Dock-4. The CRM record uses it as North’s office and the ERP record as Harbor’s shipping address. Each master record owns a graph in which the edge carries the address role.

An integration service supplies matched records. A data steward checks address roles before editing. If only the office moves, North can use a new address while Harbor keeps Dock-4.

## Данные / Sample data

Запустите демобазу и Workspace по [инструкции](../payment.md). Выполните блок `WRITE` один раз, затем каждый запрос отдельно. Все данные вымышлены.

Start the [demo and Workspace](../payment.md#english). Execute the write block once, then run each read query separately. All data is fictional.

```text
WRITE {
  CREATE NODE AS hq SET account = 'North';
  CREATE NODE AS branch SET account = 'Harbor';
  CREATE NODE AS crm SET system_id = 'CRM-17';
  CREATE NODE AS erp SET system_id = 'ERP-88';
  CREATE NODE AS addr SET address_id = 'Dock-4';
  CREATE NODE AS area SET portfolio = 'Coast';
  CREATE EDGE FROM crm TO addr AS e SET usage = 'office';
  CREATE EDGE FROM erp TO addr AS e2 SET usage = 'shipping';
  CREATE FRAGMENT FOR hq AS f_hq;
  ADD crm TO f_hq;
  ADD addr TO f_hq;
  ADD e TO f_hq;
  CREATE FRAGMENT FOR branch AS f_branch;
  ADD erp TO f_branch;
  ADD addr TO f_branch;
  ADD e2 TO f_branch;
  CREATE FRAGMENT FOR area AS f_area;
  ADD hq TO f_area;
  ADD branch TO f_area;
  RETURN hq, branch, area
}
```

## Какие записи используют Dock-4 и для чего? / Which records use Dock-4 and why?

```text
FROM EDGE AS e WHERE NODE(e._to).address_id = 'Dock-4'
MATCH FRAGMENT f CONTAINING e DIRECTLY
RETURN NODE(f._owner).account AS account,
       NODE(e._from).system_id AS record_id, e.usage AS purpose
ORDER BY account
```

| account | record_id | purpose |
| --- | --- | --- |
| Harbor | ERP-88 | shipping |
| North | CRM-17 | office |

## Какому портфелю принадлежит запись CRM через мастер-запись? / Which portfolio contains the CRM record?

```text
FROM NODE AS rec WHERE rec.system_id = 'CRM-17'
MATCH FRAGMENT f CONTAINING rec TRANSITIVELY WITH DEPTH AS d
WHERE d = 2
RETURN NODE(f._owner).portfolio AS portfolio
```

| portfolio |
| --- |
| Coast |
