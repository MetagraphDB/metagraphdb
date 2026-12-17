![MetagraphDB](docs/brand/header.png)

# Описывайте мир таким, какой он есть

MetagraphDB — открытая метаграфовая СУБД общего назначения. **Внутри узла или направленного ребра можно хранить целый граф.** Его называют фрагментом. Фрагменты могут вкладываться друг в друга и иметь общие узлы и рёбра.

[Запустить пример](docs/payment.md) · [Быстрый старт](docs/getting-started.md) · [Workspace](docs/workspace.md) · [Документация](docs/README.md) · [MDB Query](docs/query.md) · [Docker](docs/getting-started.md#docker) · [English](README.en.md)

## Что можно построить на MetagraphDB?

Это лишь шесть примеров. Откройте любую схему, чтобы проверить модель на двух запросах.

<table>
  <tr>
    <td width="33%" valign="top">
      <a href="docs/systems/release.md"><img src="docs/brand/release.png" alt="Управление релизами"><br><strong>Управление релизами</strong></a><br>
      Какая проверка блокирует выпуск сервиса orders?
    </td>
    <td width="33%" valign="top">
      <a href="docs/systems/knowledge.md"><img src="docs/brand/knowledge.png" alt="Граф знаний для ИИ"><br><strong>Граф знаний для ИИ</strong></a><br>
      Какие ответы опираются на старую версию регламента?
    </td>
    <td width="33%" valign="top">
      <a href="docs/systems/mdm.md"><img src="docs/brand/mdm.png" alt="Мастер-данные"><br><strong>Мастер-данные</strong></a><br>
      Для кого Dock-4 — офис, а для кого — адрес доставки?
    </td>
  </tr>
  <tr>
    <td width="33%" valign="top">
      <a href="docs/systems/twin.md"><img src="docs/brand/twin.png" alt="Цифровые двойники"><br><strong>Цифровые двойники</strong></a><br>
      Какие контуры зависят от одного уплотнения насоса?
    </td>
    <td width="33%" valign="top">
      <a href="docs/systems/biology.md"><img src="docs/brand/biology.png" alt="Биологические сети"><br><strong>Биологические сети</strong></a><br>
      На каком участке шмель B7 посещал клевер?
    </td>
    <td width="33%" valign="top">
      <a href="docs/systems/social.md"><img src="docs/brand/social.png" alt="Социальные сети"><br><strong>Социальные сети</strong></a><br>
      В каком проекте останется связь между командами без Миры?
    </td>
  </tr>
</table>

[Запуск в Workspace](docs/payment.md) · [Короткие примеры MDB Query](docs/examples/README.md)

## Что происходит внутри платежа?

На схеме магазина сервис «Оплата» связан с банком одним ребром «платёж». В демоданных платёж занимает 84 мс. Какой вызов скрывается внутри этого ребра и сколько времени он занимает?

```text
FROM EDGE AS payment WHERE payment.name = 'платёж'
MATCH MEMBER EDGE step IN FRAGMENT FRAGMENT_BY_ID(payment._fragment)
RETURN payment.latency_ms AS payment_ms,
       step.name AS operation, step.latency_ms AS step_ms
```

[Встроенное демо](docs/payment.md) вернёт одну строку.

| payment_ms | operation | step_ms |
| ---: | --- | ---: |
| 84 | проверка | 41 |

Сервис «Проверка» обращается к тому же банку. Для этого вызова в примере указана задержка 41 мс. [Обратный запрос](docs/payment.md#reverse) покажет, что на обоих уровнях у банка один идентификатор.

## Workspace

[Workspace](docs/workspace.md) — веб-интерфейс для работы с MetagraphDB. В редакторе можно читать и изменять данные, а результат исследовать на интерактивном графе или в таблице. Фрагменты раскрываются прямо на графе. Инспектор показывает свойства объекта, его связи и участие во фрагментах. Если сервер использует ролевой доступ, нажмите «Вход» и выберите домен.

![Workspace с редактором MDB Query и интерактивным графом. Сплошной контур показывает раскрытый узел, пунктирный — раскрытое ребро](docs/workspace.png)

## Как устроена MetagraphDB

**Модель данных.** В [метаграфе](docs/model.md) собственный граф может быть и у узла «Магазин», и у ребра «платёж». Оба графа включают один и тот же узел банка, поэтому при переходе от схемы магазина к деталям платежа банк сохраняет свой идентификатор.

**Запросы.** [MDB Query 0.12](docs/query.md) позволяет [обходить связи](docs/paths.md), [искать объекты по составу фрагментов](docs/fragments.md) и [группировать результаты](docs/query-aggregation.md). Для поиска между двумя узлами есть [кратчайшие пути](docs/query-paths.md#shortest-и-all-shortest). [PROFILE](docs/query-profile.md) покажет, сколько работы потребовало чтение.

**Типы и доступ.** [Каталог](docs/query-catalog.md) задаёт требования к [свойствам](docs/attribute-types.md) узлов и рёбер. Например, для рёбер [типа](docs/query-types.md) «Вызов» можно потребовать целое значение `latency_ms`. [Домены и роли](docs/domain-rbac.md) определяют, кто видит схему сервисов и вправе её изменять.

**Транзакции и хранение.** [Изменения](docs/write.md) сервиса и его зависимостей можно объединить в одну [транзакцию](docs/transactions.md). Ведущий сервер подтверждает запись после синхронизации журнала [Pebble](docs/operations.md). [Репликация](docs/replication.md) асинхронная, поэтому при ручном переключении на отстающую реплику часть подтверждённых записей может быть потеряна. При включённом ролевом доступе клиентские запросы обслуживает ведущий сервер.

**Подключение приложений.** Через [gRPC API v2](docs/grpc.md) приложение может выполнить тот же запрос, что и Workspace. Если заменить в условии строку `'платёж'` на `$name`, имя операции можно передать как [параметр](docs/query-parameters.md). В поле «Параметры» Workspace укажите `{"name":{"stringValue":"платёж"}}`.

## С чего начать

- [Запустить MetagraphDB](docs/getting-started.md) из исходников или в Docker. Для знакомства с Workspace есть [демобаза с готовым графом](docs/getting-started.md#демонстрационная-база).
- [Изучить MDB Query по разделам](docs/query.md) или [найти команду или функцию по имени](docs/query-index.md).
- [Запустить локальную базу с паролем без сертификатов](docs/domain-rules.md#локальный-запуск-без-сертификатов) или [настроить TLS и файловые правила](docs/domain-rules.md#настройка-сервера).
- [Настроить сервер](docs/configuration.md), [проверить его работу](docs/operations.md) или [собрать проект и запустить тесты](docs/development.md).

## Участие в проекте

[Как предложить изменение](CONTRIBUTING.md) · [Сообщить об ошибке](https://github.com/MetagraphDB/metagraphdb/issues/new) · [Что нового в 5.6.1](docs/release-5.6.1.md) · [Apache 2.0](LICENSE)
