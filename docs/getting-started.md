# Быстрый старт

[Содержание](README.md) · [English](getting-started.en.md)

Для сборки из исходников используйте Go 1.22.9, указанный в [go.mod](../go.mod). Выполняйте команды из корня репозитория. Для запуска в контейнерах перейдите к разделу [Docker](#docker).

> Для локального входа с паролем перейдите к [запуску без сертификатов](domain-rules.md#локальный-запуск-без-сертификатов). Базовый пример ниже запускается без проверки пользователя. Перед открытием доступа другим пользователям [настройте TLS и RBAC](domain-rules.md). Сервер слушает на всех сетевых интерфейсах. Для локальной проверки используйте доверенную сеть и ограничьте входящие соединения. См. [сетевой доступ](operations.md#сетевой-доступ).

**1. Соберите и запустите сервер.** С конфигурацией из репозитория gRPC доступен на порту `8001`, данные сохраняются в `./data/pebble`.

```bash
go build -o build/out ./cmd
go build -o build/workspace ./cmd/workspace
./build/out -config config.yaml
```

**2. Запустите Workspace** во втором терминале и откройте [http://localhost:3000](http://localhost:3000/?lang=ru). Веб-интерфейс встроен в бинарник.

```bash
./build/workspace -connection localhost:8001
```

**3. Выполните запрос** в редакторе с помощью Ctrl+Enter. Следующий блок создаёт два узла и связь в одной транзакции.

```text
WRITE {
  CREATE NODE AS a SET a.name = 'A';
  CREATE NODE AS b SET b.name = 'B';
  CREATE EDGE FROM a TO b AS e SET e.weight = 10, e.active = true;
  RETURN a, e, b
}
```

В графе появится связь `A → B`, в таблице — строка с тремя объектами. Чтобы найти связи с весом от 10, выполните отдельный запрос.

```text
FROM NODE AS a
MATCH (a)-[e]->(b)
WHERE e.weight >= 10
RETURN a, e, b
LIMIT 50
```

## Демонстрационная база

Для знакомства с системой на готовых данных можно запустить `go run ./cmd/workspace/demo` и подключиться к `localhost:8011`. Демосервер использует временный каталог и удаляет его при штатной остановке.

## Docker

Соберите оба образа из текущей версии исходников. Контейнеры общаются по gRPC внутри сети Docker. На хосте доступен только [HTTP-порт Workspace](http://localhost:3000/?lang=ru). Если локальный Workspace уже запущен, сначала остановите его.

```bash
docker build -t metagraphdb:local .
docker build -f cmd/workspace/Dockerfile -t metagraphdb-workspace:local .
docker network create mdb
docker volume create mdb-data

docker run -d --name metagraphdb --network mdb \
  -v mdb-data:/var/lib/metagraphdb metagraphdb:local

docker run -d --name workspace --network mdb \
  -p 127.0.0.1:3000:3000 \
  -e NO_PROXY=metagraphdb,localhost,127.0.0.1 \
  -e MDB_WORKSPACE_CONNECTION=metagraphdb:8000 metagraphdb-workspace:local
```

В контейнере Workspace адрес `localhost` указывает на сам Workspace. База доступна по имени контейнера `metagraphdb`. Чтобы подключаться к ней ещё и с хоста, при создании контейнера базы добавьте `-p 127.0.0.1:8001:8000` и используйте на хосте `localhost:8001`.

Остановите сервисы командой `docker stop workspace metagraphdb`. Для повторного запуска с теми же данными выполните `docker start metagraphdb workspace`.

Образ сервера задаёт `MDB_SYSTEM_PORT=8000` и `MDB_SYSTEM_PEBBLE_DIRPATH=/var/lib/metagraphdb`. YAML из репозитория в образ не попадает. Для своего файла смонтируйте его при создании контейнера, например `-v "$PWD/config.yaml:/app/config.yaml:ro"` перед именем образа. Переменные окружения образа по-прежнему имеют приоритет.

### Локальный контейнер с паролем

Для отдельного запуска с RBAC используйте собранный выше образ сервера и новый том. Следующая команда Bash публикует порт только на локальном адресе хоста. Внутри контейнера для доступа через проброшенный порт нужен `MDB_SYSTEM_HOST=0.0.0.0`. Используйте доверенную сеть контейнеров.

```bash
read -rsp 'Пароль администратора: ' MDB_ADMIN_PASSWORD
printf '\n'
export MDB_ADMIN_PASSWORD
docker run --name mdb-local -p 127.0.0.1:8001:8000 \
  -e MDB_SYSTEM_HOST=0.0.0.0 \
  -e MDB_SECURITY_ENABLED=true -e MDB_SECURITY_TLS_ENABLED=false \
  -e MDB_ADMIN_USER=admin -e MDB_ADMIN_PASSWORD \
  -v mdb-local-data:/var/lib/metagraphdb metagraphdb:local
```

В [Workspace](workspace.md) на хосте выберите `127.0.0.1:8001` и снимите флажок TLS при входе. Docker сохраняет переменные в конфигурации контейнера. После инициализации каталога можно пересоздать контейнер с тем же томом и параметрами RBAC без `-e MDB_ADMIN_PASSWORD`. Для пользователя из окружения в файловом режиме пароль нужен при каждом запуске.

[Все настройки](configuration.md) · [Интерфейс Workspace](workspace.md) · [Проверка через gRPC](grpc.md)
