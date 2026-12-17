![MetagraphDB](docs/brand/header.png)

# Описывайте мир таким, какой он есть

MetagraphDB — открытая метаграфовая СУБД общего назначения. **Внутри узла или направленного ребра можно хранить целый граф.** Его называют фрагментом. Фрагменты могут вкладываться друг в друга и иметь общие узлы и рёбра.

[Запустить пример](docs/payment.md) · [Быстрый старт](docs/getting-started.md) · [Workspace](docs/workspace.md) · [Документация](docs/README.md) · [MDB Query](docs/query.md) · [Docker](docs/getting-started.md#docker) · [English](README.en.md)

## Что можно построить на MetagraphDB?

**[Цифровой двойник сети](docs/systems/twin.md)**. У города два провайдера. Почему ремонт одного моста может оставить город без связи? В модели каждый канал — ребро, внутри которого хранится трасса кабеля. Обе трассы проходят через один и тот же узел «Мост».

[Проверить всю магистраль](docs/systems/backbone.md) · [Модели с данными и запросами](docs/README.md#модели-прикладных-систем)

<p align="center">
  <a href="docs/systems/mdm.md"><img src="docs/brand/card-mdm.png" width="400" alt="Мастер-данные. В состав насоса входят корпус, уплотнение и двигатель. Внутри двигателя связаны записи PLM и ERP с мощностью 30 и 31 кВт."></a>
  <a href="docs/systems/access.md"><img src="docs/brand/card-access.png" width="400" alt="Доступ. Ребро «читает» раскрывается в два пути от сотрудника к журналу. Один ведёт напрямую, второй проходит через группу и роль."></a>
</p>

<p align="center">
  <a href="docs/systems/knowledge.md"><img src="docs/brand/card-knowledge.png" width="400" alt="Граф знаний. В контексте гида есть ребро авторства картины. Внутри него каталог ссылается на цитату из тома A."></a>
  <a href="docs/systems/release.md"><img src="docs/brand/card-release.png" width="400" alt="Релизы. Ребро развёртывания из реестра в регион EU содержит сборку orders. Внутри неё есть зависимость от runtime:17."></a>
</p>

<p align="center">
  <a href="docs/systems/biology.md"><img src="docs/brand/card-biology.png" width="400" alt="Миграции птиц. Внутри рёбер перелётов T1 и T3 лежат маршруты от озера к берегу и от хребта к болоту. Оба включают узел «Дельта»."></a>
  <a href="docs/systems/social.md"><img src="docs/brand/card-social.png" width="400" alt="Социальные сети. Узлы Studio и Lab содержат участников. Мира из Studio общается с Ли в Research и с Ари в Design. Сэм общается с Ари только в Design."></a>
</p>

Это лишь несколько примеров того, как в MetagraphDB можно описать внутреннее устройство объектов и связей.

## Что происходит внутри платежа?

Магазин ждал ответа 84 мс. Сколько из них заняла проверка карты? [Запустите демобазу](docs/payment.md) и выполните запрос в Workspace. Первая строка находит ребро платежа, вторая выбирает вызовы внутри него.

```text
FROM EDGE AS payment WHERE payment.name = 'платёж'
MATCH MEMBER EDGE step IN FRAGMENT FRAGMENT_BY_ID(payment._fragment)
RETURN payment.latency_ms AS payment_ms,
       step.name AS operation, step.latency_ms AS step_ms
```

| payment_ms | operation | step_ms |
| ---: | --- | ---: |
| 84 | проверка | 41 |

[Найти все фрагменты с участием банка](docs/payment.md#reverse) · [11 коротких примеров MDB Query](docs/examples/README.md)

## Workspace

[Workspace](docs/workspace.md) — веб-интерфейс для работы с MetagraphDB. На снимке открыта [встроенная демобаза магазина](docs/payment.md). Раскройте ребро «платёж», чтобы увидеть вызов банка внутри него. Результат запроса можно посмотреть на графе или в таблице. Инспектор показывает свойства объекта, его связи и участие во фрагментах. Если сервер использует ролевой доступ, нажмите «Вход» и выберите домен.

![Workspace с редактором MDB Query и интерактивным графом. Сплошной контур показывает раскрытый узел, пунктирный — раскрытое ребро](docs/workspace.png)

## Как устроена MetagraphDB

**Модель данных.** В [метаграфе](docs/model.md) собственный граф может быть и у узла «Магазин», и у ребра «платёж». Оба графа включают один и тот же узел банка, поэтому при переходе от схемы магазина к деталям платежа банк сохраняет свой идентификатор.

**Запросы.** [MDB Query 0.12](docs/query.md) позволяет [обходить связи](docs/paths.md), [искать объекты по составу фрагментов](docs/fragments.md) и [группировать результаты](docs/query-aggregation.md). Между двумя узлами можно найти [кратчайшие пути](docs/query-paths.md#shortest-и-all-shortest). [PROFILE](docs/query-profile.md) покажет, сколько работы потребовало чтение.

**Типы и доступ.** [Каталог](docs/query-catalog.md) задаёт требования к [свойствам](docs/attribute-types.md) узлов и рёбер. Например, для рёбер [типа](docs/query-types.md) «Вызов» можно потребовать целое значение `latency_ms`. [Домены и роли](docs/domain-rbac.md) определяют, кто видит схему сервисов и вправе её изменять.

**Транзакции и хранение.** [Изменения](docs/write.md) сервиса и его зависимостей можно объединить в одну [транзакцию](docs/transactions.md). Ведущий сервер подтверждает запись после синхронизации журнала [Pebble](docs/operations.md). [Репликация](docs/replication.md) асинхронная. При включённом ролевом доступе клиентские запросы обслуживает ведущий сервер.

**Подключение приложений.** Через [gRPC API v2](docs/grpc.md) приложение может выполнить тот же запрос, что и Workspace. В [запросе о составе изделий](docs/systems/mdm.md#применяемость-комплектующих) код двигателя можно передать как [параметр](docs/query-parameters.md). Для этого замените `'M-0042'` на `$motor_id` и укажите в поле «Параметры» Workspace `{"motor_id":{"stringValue":"M-0042"}}`.

## С чего начать

- [Запустить MetagraphDB](docs/getting-started.md) из исходников или в Docker. Для знакомства с Workspace есть [демобаза с готовым графом](docs/getting-started.md#демонстрационная-база).
- [Изучить MDB Query по разделам](docs/query.md) или [найти команду или функцию по имени](docs/query-index.md).
- [Запустить локальную базу с паролем без сертификатов](docs/domain-rules.md#локальный-запуск-без-сертификатов) или [настроить TLS и файловые правила](docs/domain-rules.md#настройка-сервера).
- [Настроить сервер](docs/configuration.md), [проверить его работу](docs/operations.md) или [собрать проект и запустить тесты](docs/development.md).

## Участие в проекте

[Как предложить изменение](CONTRIBUTING.md) · [Сообщить об ошибке](https://github.com/MetagraphDB/metagraphdb/issues/new) · [Что нового в 5.6.1](docs/release-5.6.1.md) · [Apache 2.0](LICENSE)
