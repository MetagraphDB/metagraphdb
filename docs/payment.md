# Платёж и вызов банка

[MetagraphDB](../README.md) · [Примеры](examples/README.md) · [English](payment.en.md)

В графе магазина ребро «платёж» ведёт от сервиса «Оплата» к банку. Раскройте ребро, чтобы увидеть вызов от сервиса «Проверка» к тому же банку. Затем найдите все фрагменты, в которые входит банк.

## Загрузка данных

Выполните блок один раз в [отдельной пустой базе](getting-started.md#новая-база). В [Workspace](http://localhost:3000/?lang=ru) вставьте запрос в редактор и нажмите **Ctrl+Enter**. Состав и связи сохраняются после перезапуска.

<details>
<summary>Создать граф магазина</summary>

```text
WRITE {
  CREATE NODE AS shop;
  CREATE NODE IN shop AS client;
  CREATE NODE IN shop AS gateway;
  CREATE NODE IN shop AS catalog;
  CREATE NODE IN shop AS orders;
  CREATE NODE IN shop AS stock;
  CREATE NODE IN shop AS payment;
  CREATE NODE IN shop AS bank;
  CREATE NODE IN orders AS queue;
  CREATE NODE IN orders AS storage;
  CREATE NODE AS checkcard;
  UPDATE shop SET kind = 'Магазин';
  UPDATE shop SET name = 'Магазин';
  UPDATE client SET name = 'Покупатель';
  UPDATE client SET kind = 'Клиент';
  UPDATE gateway SET name = 'API';
  UPDATE gateway SET kind = 'Шлюз';
  UPDATE catalog SET name = 'Каталог';
  UPDATE catalog SET kind = 'Сервис';
  UPDATE orders SET name = 'Заказы';
  UPDATE orders SET kind = 'Сервис';
  UPDATE orders SET team = 'Commerce';
  UPDATE orders SET replicas = 3;
  UPDATE stock SET name = 'Склад';
  UPDATE stock SET kind = 'Хранилище';
  UPDATE payment SET name = 'Оплата';
  UPDATE payment SET kind = 'Сервис';
  UPDATE bank SET name = 'Банк';
  UPDATE bank SET kind = 'Партнёр';
  UPDATE queue SET name = 'Очередь';
  UPDATE queue SET kind = 'Шлюз';
  UPDATE storage SET name = 'Заказы БД';
  UPDATE storage SET kind = 'Хранилище';
  UPDATE checkcard SET name = 'Проверка';
  UPDATE checkcard SET kind = 'Сервис';

  CREATE EDGE FROM client TO gateway IN shop AS request;
  CREATE EDGE FROM gateway TO catalog IN shop AS list;
  CREATE EDGE FROM gateway TO orders IN shop AS createOrder;
  CREATE EDGE FROM catalog TO stock IN shop AS lookup;
  CREATE EDGE FROM orders TO stock IN shop AS reserve;
  CREATE EDGE FROM orders TO payment IN shop AS pay;
  CREATE EDGE FROM payment TO bank IN shop AS auth;
  CREATE EDGE FROM queue TO storage IN orders AS save;
  CREATE EDGE FROM storage TO stock IN orders AS syncStock;
  CREATE EDGE FROM checkcard TO bank IN auth AS verify;
  CREATE EDGE FROM storage TO checkcard AS audit;
  CREATE EDGE FROM gateway TO queue IN orders AS publish;
  UPDATE audit SET latency_ms = 0;
  UPDATE audit SET name = 'аудит';
  UPDATE publish SET latency_ms = 18;
  UPDATE publish SET name = 'передача';
  UPDATE request SET latency_ms = 12;
  UPDATE request SET name = 'запрос';
  UPDATE list SET latency_ms = 7;
  UPDATE list SET name = 'поиск';
  UPDATE createOrder SET latency_ms = 24;
  UPDATE createOrder SET name = 'создание';
  UPDATE lookup SET latency_ms = 11;
  UPDATE lookup SET name = 'остатки';
  UPDATE reserve SET latency_ms = 36;
  UPDATE reserve SET name = 'резерв';
  UPDATE pay SET latency_ms = 16;
  UPDATE pay SET name = 'счёт';
  UPDATE auth SET latency_ms = 84;
  UPDATE auth SET name = 'платёж';
  UPDATE save SET latency_ms = 5;
  UPDATE save SET name = 'запись';
  UPDATE syncStock SET latency_ms = 10;
  UPDATE syncStock SET name = 'сверка';
  UPDATE verify SET latency_ms = 41;
  UPDATE verify SET name = 'проверка';

  ADD (orders) >> (stock);
  ADD [auth] >> (checkcard);
  ADD [auth] >> (bank);
}
```

</details>

Для просмотра связей выполните `FROM METAGRAPH AS x RETURN x` и выберите **Граф** над результатом. Чтобы сверить строки следующих запросов, переключитесь на **Таблица**.

## От API до банка

В графе магазина есть два пути от API до банка. Запрос ищет [пути без повторения узлов](query-paths.md#acyclic) длиной до четырёх рёбер. `NODES(p)` возвращает идентификаторы узлов в порядке обхода, а `MAP` заменяет их именами.

```text
FROM NODE AS api WHERE api.name = 'API'
MATCH p = ACYCLIC (api)-->{1,4}(bank)
WHERE bank.name = 'Банк'
RETURN LENGTH(p) AS hops,
       MAP(id IN NODES(p) | NODE(id).name) AS route
ORDER BY hops
```

| hops | route |
| ---: | --- |
| 3 | API → Заказы → Оплата → Банк |
| 4 | API → Очередь → Заказы БД → Проверка → Банк |

**Как путь пересекает границы фрагментов.** Ребро «передача» ведёт от API магазина к очереди внутри узла «Заказы». Из очереди ребро «запись» ведёт в базу заказов. Ребро «аудит» связывает эту базу с сервисом «Проверка» внутри ребра «платёж». Сервис обращается к тому же банку, что и «Оплата».

В этом графе ребро «аудит» создано между узлами разных фрагментов. Само ребро не входит ни в один из них. Обычный обход находит оба пути. Если ограничить поиск прямыми участниками фрагмента «Магазин» с помощью [`IN FRAGMENT`](fragments.md#поиск-внутри-фрагмента), останется только путь через «Заказы» и «Оплату».

## Внутри ребра

Выполните `FROM METAGRAPH AS x RETURN x`. Если «Магазин» свёрнут, нажмите на него правой кнопкой и выберите **Раскрыть фрагмент**. Так же раскройте ребро «платёж» между «Оплатой» и «Банком». Внутри вы увидите вызов от «Проверки» к банку. Получите задержки отдельным запросом.

```text
FROM EDGE AS payment WHERE payment.name = 'платёж'
MATCH [payment] >> [step]
RETURN payment.latency_ms AS payment_ms,
       step.name AS operation, step.latency_ms AS step_ms
```

| payment_ms | operation | step_ms |
| ---: | --- | ---: |
| 84 | проверка | 41 |

`[payment] >> [step]` выбирает рёбра внутри платежа. Обе задержки заданы в миллисекундах.

## Принадлежность банка

В какие графы входит банк?

```text
FROM NODE AS bank WHERE bank.name = 'Банк'
MATCH (bank) << (shop)
RETURN shop._id AS owner, bank._id AS bank_id
UNION ALL
FROM NODE AS bank WHERE bank.name = 'Банк'
MATCH (bank) << [payment]
RETURN payment._id AS owner, bank._id AS bank_id
```

В двух строках совпадает `bank_id`, а `owner` различается. В одном случае граф принадлежит узлу магазина, в другом — ребру платежа.
