# Настройка RBAC

[Модель доменов](domain-rbac.md) · [Пример правил CRM](domain-rules.example.json) · [Проверки](domain-rbac-plan.md) · [English](domain-rules.en.md)

## Локальный запуск без сертификатов

Для новой базы из корня репозитория выполните в Bash следующие команды. Введите собственный непустой пароль. По умолчанию пользователя зовут `admin`. Готовить хеш вручную не нужно.

```bash
go build -o build/out ./cmd
export MDB_SECURITY_ENABLED=true
export MDB_SECURITY_TLS_ENABLED=false
export MDB_ADMIN_USER=admin
read -rsp 'Пароль администратора: ' MDB_ADMIN_PASSWORD
printf '\n'
export MDB_ADMIN_PASSWORD
./build/out -config config.yaml
```

С [config.yaml](../config.yaml) сервер доступен на `127.0.0.1:8001`. При запуске без YAML порт по умолчанию равен `8000`. В другом терминале запустите `go run ./cmd/workspace -connection 127.0.0.1:8001`. Откройте [Workspace](http://localhost:3000/?lang=ru), в меню подключения выберите «Войти…», снимите флажок «TLS между Workspace и базой», введите имя и пароль. Проверьте вход запросом `SHOW CURRENT USER`.

**Без TLS пароль, токены и данные передаются открыто.** При включённом RBAC в этом режиме сервер по умолчанию слушает только `127.0.0.1`. Для подключения извне используйте TLS. У канала репликации собственные обязательные настройки mTLS.

## Где живёт администратор

- **`identities.mode=catalog`**. При первом запуске сервер записывает в Pebble пользователя с хешем Argon2id и доменом `public`. После остановки можно выполнить `unset MDB_ADMIN_PASSWORD`. При следующем запуске сохраните настройки RBAC и TLS. Переменные первого запуска не меняют имя и пароль уже созданного администратора.
- **`identities.mode=file`**. Передавайте пароль при каждом старте. Сервер хранит хеш в памяти, добавляет пользователя к каждому снимку файлов и не пишет его в Pebble или YAML. В `bindings.yaml` ему можно назначать роли. Одноимённая запись в `users.yaml` может задавать роли, домен и `enabled: false`. Второй источник пароля или токена вызывает ошибку. Для полностью файлового управления пользователями можно по-прежнему описать запись с хешем только в YAML и указать её имя в `bootstrap_user`.

**Права зависят от `access_control.mode`.** В `catalog` у администратора есть все каталожные права. В `file` действуют только правила JSON. В `combined` файловые правила ограничивают и администратора. Для входа требуется `usage` в выбранном домене.

### Пример для файлового режима

Используйте переменные из примера локального запуска, включая пароль. Перед запуском сервера укажите отдельный каталог данных и создайте правила. Этот пример разрешает войти в `public` и выполнить `SHOW USERS`. Для других действий добавьте разрешения.

```bash
export MDB_SYSTEM_PEBBLE_DIRPATH=./data/file-example
export MDB_SECURITY_IDENTITIES_MODE=file
export MDB_SECURITY_ACCESS_CONTROL_MODE=file
export MDB_SECURITY_CONFIG_DIR="$(mktemp -d)"
cat > "$MDB_SECURITY_CONFIG_DIR/rules.json" <<'JSON'
{
  "version": 1,
  "rules": [
    {"id":"enter","user":"admin","resource":"domain","domain":"public","actions":["usage"],"effect":"allow"},
    {"id":"inspect","user":"admin","resource":"system","actions":["audit"],"effect":"allow"}
  ]
}
JSON
./build/out -config config.yaml
```

Для постоянной установки замените временную папку каталогом с вашими правилами. Если нужны каталожные права и пользователи из файлов, задайте `MDB_SECURITY_ACCESS_CONTROL_MODE=catalog` и используйте каталог с YAML без `rules.json`.

## Настройка сервера

Все параметры RBAC можно задать через окружение, даже когда нет файла конфигурации. ENV имеет приоритет над YAML. Без настроек защиты новая база работает без аутентификации. Раздел `security` из версии 5.6.0 по-прежнему включает RBAC с TLS. Для локального запуска в YAML можно указать `security: {enabled: true, tls: {enabled: false}}`. Пароль передавайте через окружение.

| Переменная | Поле YAML | Значение или назначение |
| --- | --- | --- |
| `MDB_SECURITY_ENABLED` | `security.enabled` | `true` включает RBAC. При отключённой защите сервер отклоняет параметры входа администратора. |
| `MDB_SECURITY_TLS_ENABLED` | `security.tls.enabled` | При RBAC по умолчанию `true`. Только явное `false` отключает TLS. |
| `MDB_SECURITY_CERT_FILE`, `MDB_SECURITY_KEY_FILE` | `security.cert_file`, `security.key_file` | Сертификат и ключ gRPC-сервера при TLS. |
| `MDB_SYSTEM_HOST`, `MDB_SYSTEM_PORT` | `system.host`, `system.port` | Адрес и порт gRPC. См. [запуск в Docker](getting-started.md#docker). |
| `MDB_ADMIN_USER` или `MDB_SECURITY_BOOTSTRAP_USER` | `security.bootstrap_user` | Имя первого пользователя. При указании обоих вариантов приоритет у длинного имени. |
| `MDB_ADMIN_PASSWORD` | — | Обычный пароль первого пользователя. Предустановленного пароля нет. |
| `MDB_SECURITY_BOOTSTRAP_PASSWORD_ENV` | `security.bootstrap_password_env` | Имя другой переменной с паролем вместо `MDB_ADMIN_PASSWORD`. |
| `MDB_SECURITY_BOOTSTRAP_HASH_ENV` | `security.bootstrap_hash_env` | Имя переменной с готовым хешем Argon2id. В `catalog` по умолчанию `MDB_ADMIN_HASH`. В `file` импорт хеша администратора включается явно, чтобы сохранить ссылки из YAML. |
| `MDB_SECURITY_IDENTITIES_MODE` | `security.identities.mode` | `catalog` по умолчанию, управление через Query. В `file` записи, роли и назначения читаются из YAML. |
| `MDB_SECURITY_ACCESS_CONTROL_MODE` | `security.access_control.mode` | `catalog` по умолчанию, `file` или `combined`. |
| `MDB_SECURITY_CONFIG_DIR` | `security.config_dir` | Обязателен при любом файловом источнике. Для `file` и `combined` в правах нужен `rules.json`. |
| `MDB_SECURITY_RECURSIVE` | `security.recursive` | По умолчанию `false`. Включите для обхода подпапок. |
| `MDB_SECURITY_REFRESH_PERIOD` | `security.refresh_period` | Период чтения файлов, по умолчанию `30s`. Требуется положительная длительность. |

Передавайте либо пароль, либо хеш. Если оба секрета заданы при создании пользователя, сервер остановится с ошибкой. Ограничьте доступ к окружению процесса. Избегайте записи секретов в Git, команды запуска и журналы.

Перед включением защиты сделайте резервную копию существующей базы. Оставьте `system.clear_on_start: false`. На первом запуске сервер записывает маркер защиты и каталог в Pebble. Существующие сущности и неквалифицированные определения принадлежат `public`. После этого запуск той же базы с отключённой защитой блокируется.

Пример YAML с TLS и файловыми источниками. Относительные пути отсчитываются от файла конфигурации.

```yaml
security:
  enabled: true
  tls: {enabled: true}
  cert_file: tls/server.crt
  key_file: tls/server.key
  identities: {mode: file}
  access_control: {mode: file}
  config_dir: security
  recursive: true
  refresh_period: 30s
```

Домены, определения, политики владельца и отображения хранятся в базе при любом режиме. Выбранный файловый источник доступен серверу только для чтения. Изменение его содержимого, права на каталог и публикация файлов из Git остаются у оператора.

## Пример с Васей

Вариант для полностью файлового режима на уже настроенной базе с доменами `mdm` и `crm`. Правила не создают домены и не публикуют узлы. Сначала настройте [политику владельца и отображение](domain-rbac.md#6-пример-настройки-crm) или выделите отдельной роли права на административные операции.

```text
security/
  common/users.yaml
  common/roles.yaml
  crm/roles.yaml
  crm/bindings.yaml
  crm/rules.json
```

`common/users.yaml` задаёт людей и сервисную запись. В переменных окружения хранятся хеши. Значение `password_hash_env` указывает на строку PHC Argon2id версии 19 с параметрами `m=65536,t=3,p=1`, солью 16 байт и результатом 32 байта в Base64 без дополнения. Для `token_hash_env` нужен SHA-256 случайного токена в виде 64 шестнадцатеричных символов. Передавайте клиенту исходный токен.

```yaml
users:
  - name: ivan
    default_domain: crm
    password_hash_env: IVAN_HASH
  - name: ext_olga
    default_domain: crm
    password_hash_env: OLGA_HASH
  - name: crm_sync
    kind: service
    default_domain: crm
    token_hash_env: CRM_SYNC_HASH
    roles: [crm_reader]
```

`common/roles.yaml` задаёт базовые роли.

```yaml
roles:
  - name: staff
  - name: operators
    inherits: [staff]
```

`crm/roles.yaml` расширяет роль с тем же именем.

```yaml
roles:
  - name: crm_reader
  - name: operators
    inherits: [crm_reader]
```

`crm/bindings.yaml` связывает пользователей с ролями.

```yaml
bindings:
  - role: operators
    users: [ivan]
  - role: crm_reader
    users: [ext_olga]
```

Для `crm/rules.json` используйте [готовый JSON](domain-rules.example.json). Если MDM открыл имя и телефон Васи, Иван увидит оба поля. Для Ольги первым сработает запрет на телефон. Другие узлы MDM без отображения останутся скрытыми. Чтобы раскрывать фрагмент Васи, роль и политика должны дополнительно разрешить `expand`.

## Слияние и выбор правила

Загрузчик читает только четыре указанных имени файлов. Пользователи и роли объединяются по имени с учётом регистра. Списки ролей, наследования и назначений объединяются без дублей. Любое `enabled: false` отключает пользователя. Требуется ровно один источник хеша на пользователя. Конфликты непустых значений вида записи, домена по умолчанию или описания роли, циклы и несуществующие ссылки в назначениях блокируют загрузку. Проверка ссылок выполняется после объединения файлов.

Каждый JSON содержит `version: 1` и массив `rules`. Идентификатор `id` уникален во всём дереве. Первое совпадение определяет результат. Сначала проверяется меньший целый `priority` (по умолчанию 0), затем лексикографический порядок путей и позиция в файле. Для общего запрета во всех папках задайте ему меньший приоритет по числу. При отсутствии совпадения действие запрещено.

Внутри правила должны совпасть все заданные условия. Допустимы `user` либо `user_regex` (Go RE2 на всё имя), `role` с учётом наследования, активный `domain` и `resource`. Для узлов и рёбер можно уточнить `scope` (`owned` или `exposed`), домен `owner` и полный явный `type`. Для именованных объектов используйте `name`. Пропущенное условие не ограничивает правило. Указывайте `effect` со значением `allow` или `deny` и непустой массив `actions`.

| Ресурс | Действия |
| --- | --- |
| `node`, `edge` | `read`, `read_field`, `update_field`, `create`, `delete`, `expand`, `references`, `include`, `exclude`, `alter_structure`, `assign_type`, `expose`, `unexpose`, `grant`, `revoke`. Для рёбер также `traverse`. |
| `domain`, `type`, `view`, `function`, `constraint`, `policy` | `create`, `alter`, `drop`, `grant`, `revoke` в пределах поддерживаемых команд. Для домена и типа также `usage`, для VIEW — `read`, для функции — `execute`. |
| `user`, `role` | `create`, `alter`, `drop`. Для ролей также `grant_role`, `revoke_role`. |
| `system` | `monitor` для планов и профилей, `audit` для диагностики доступа, `manage_catalog` для административных действий. |

Для разрешения `read_field` или `update_field` обязателен список `fields`. Правила полей задавайте отдельно от остальных действий. Изменение существующего свойства требует также права его чтения. Ограничения на чужие объекты и видимость концов рёбер обязательны при любом наборе правил.

## Каталог и первый вход

Для чисто каталожного режима замените раздел `security` следующим блоком.

```yaml
security:
  cert_file: tls/server.crt
  key_file: tls/server.key
  identities: {mode: catalog}
  access_control: {mode: catalog}
  bootstrap_user: admin
  bootstrap_hash_env: MDB_ADMIN_HASH
```

В этом варианте передайте готовый хеш в `MDB_ADMIN_HASH` или обычный пароль в `MDB_ADMIN_PASSWORD`. Оба способа описаны в разделе [о первом администраторе](#где-живёт-администратор).

Каждая строка ниже — отдельный вызов Query по TLS. Вместо примеров секретов передайте собственные. Не сохраняйте текст команд с секретами в журналах клиента.

```sql
CREATE USER ivan PASSWORD 'replace-with-a-random-password' DEFAULT DOMAIN public;
CREATE SERVICE ACCOUNT loader TOKEN 'replace-with-a-random-token-of-at-least-32-bytes';
CREATE ROLE reader;
CREATE ROLE operator;
GRANT reader TO operator;
GRANT operator TO ivan;
GRANT USAGE ON DOMAIN public TO reader;
GRANT READ, READ (name, phone) ON OWNED NODE IN DOMAIN public TO reader;
REVOKE READ (phone) ON OWNED NODE IN DOMAIN public FROM reader;
SHOW GRANTS FOR reader;
SHOW EFFECTIVE PRIVILEGES FOR ivan;
EXPLAIN ACCESS FOR ivan READ (name) ON NODE 'node-1:1';
ALTER USER ivan DISABLE;
ALTER USER ivan ENABLE;
REVOKE operator FROM ivan;
```

`SHOW EFFECTIVE PRIVILEGES` показывает каталожные выдачи через роли. Для оценки конкретной сущности с учётом правил и политики используйте `EXPLAIN ACCESS` в целевом домене с правом `audit`. В ответе указываются решение, владелец, основания, а для правил из файлов также ревизия и первое совпадение.

## Перезагрузка

При ошибке первичной загрузки сервер не стартует. При ошибке обновления защищённые вызовы получают `Unavailable`, активные сессии отзываются. После исправления загрузчик сам восстановит доступ. Снимок публикуется целиком между запросами. Ревизия SHA-256 учитывает пути и содержимое файлов. Формируйте согласованное дерево до публикации, поскольку промежуточный корректный набор тоже может быть принят. Замена файлов сертификата, параметров сервера и переменных окружения требует перезапуска процесса.
