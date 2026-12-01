# Finance Services — ДЗ 12Б

Gateway принимает HTTP/JSON-запросы и вызывает Ledger по gRPC.
Ledger проверяет бюджеты, записывает расходы в PostgreSQL и кэширует отчёты
в Redis на 30 секунд. В HTTP и gRPC денежные поля передаются в целых копейках.

## Подготовка

Команды выполняются в Linux или в терминале Ubuntu WSL из корня проекта.
Нужны Docker Compose v2 с поддержкой `--wait`, GNU Make, 64-битный Go и Goose.
Для генерации gRPC-кода также нужен protoc.

```bash
sudo apt update
sudo apt install -y make protobuf-compiler

export PATH="$(go env GOPATH)/bin:$PATH"

go install -tags='no_clickhouse no_mssql no_mysql no_sqlite3 no_vertica no_ydb' github.com/pressly/goose/v3/cmd/goose@v3.24.1
go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.12
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.2
```

Для установки protoc-gen-go-grpc v1.6.2 нужен Go 1.25 или новее.
При GOTOOLCHAIN=auto Go может загрузить подходящую версию автоматически.
В новом терминале каталог `$(go env GOPATH)/bin` также должен входить в PATH.

## Генерация, сборка и тестирование

```bash
make proto
go -C ledger mod tidy
go -C gateway mod tidy
make build
make test
```

Исходный контракт находится в `proto/ledger/v1/ledger.proto`.
Команда `make proto` генерирует пакеты для обоих модулей.
Бинарные файлы после `make build` находятся в `bin/`.

## Запуск

```bash
cp -n .env.example .env
make migrate-up
make compose-up
docker compose ps

curl -i http://localhost:8080/ping
curl -i http://localhost:8080/ready
curl -i http://localhost:8080/api/transactions
```

`make compose-up` также самостоятельно выполняет `migrate-up`.
Goose учитывает уже применённые миграции.

## Настройки

| Переменная | Стандартное значение и назначение |
|---|---|
| GATEWAY_PORT | 8080, HTTP-порт Gateway |
| LEDGER_PORT | 50051, внутренний gRPC-порт Ledger |
| LEDGER_ADDR | ledger:50051 в Compose, localhost:50051 при локальном запуске |
| DATABASE_URL | Строка подключения Goose к PostgreSQL с хоста |
| LEDGER_DATABASE_URL | Необязательная строка подключения контейнера Ledger к отдельной БД |
| DB_HOST_PORT | 15432, порт PostgreSQL на хосте |
| POSTGRES_USER / POSTGRES_PASSWORD / POSTGRES_DB | postgres / postgres / cashapp в учебном примере |
| REDIS_HOST_PORT | 6379, порт Redis на хосте |
| REDIS_DB | 0, номер логической базы Redis |
| REQUEST_TIMEOUT | 2s, время на обработку HTTP-запроса и связанного RPC |

Контейнер Ledger обращается к PostgreSQL по адресу db:5432, к Redis по адресу
redis:6379. При смене учётных данных или порта на хосте обновите DATABASE_URL
для Goose. Проверка соединения Gateway с Ledger на старте занимает до 15 секунд.
Внутренний предел операции Ledger — 5 секунд. HTTP-таймауты чтения и записи —
по 10 секунд.

## Проверка HTTP

Каждый запуск примера использует отдельную категорию.

```bash
base=http://localhost:8080
category="hw12-$(date +%s)"
day=2026-11-30

post() {
  curl -sS -i -H 'Content-Type: application/json' --data-binary "$2" "$base$1"
}

post /api/budgets "{\"category\":\"$category\",\"limit\":50000}"
curl -sS -i "$base/api/budgets"

post /api/transactions "{\"category\":\"$category\",\"amount\":12500,\"date\":\"$day\"}"
curl -sS -i "$base/api/transactions"

post /api/transactions "{\"category\":\"$category\",\"amount\":50001,\"date\":\"$day\"}"
post /api/transactions "{\"category\":\"$category\",\"amount\":0,\"date\":\"$day\"}"

post '/api/transactions/bulk?workers=2' "[{\"category\":\"$category\",\"amount\":1500,\"date\":\"$day\"},{\"category\":\"$category\",\"amount\":50001,\"date\":\"$day\"}]"

curl -sS -i "$base/api/reports/summary?from=$day&to=$day"
```

Создание бюджета и первой транзакции возвращает 201. Превышение лимита
возвращает 409, нулевая сумма — 400. В пакете принимается один расход,
второй отклоняется с индексом 1. Сумма расходов новой категории после
расчёта отчёта — 14000 копеек. При повторном запросе за тот же период
предыдущий отчёт может оставаться в кэше до 30 секунд.

## Диагностика

`/ping` проверяет работу HTTP-процесса. `/ready` вызывает gRPC Health Ledger.

```bash
docker compose logs ledger gateway
docker compose stop ledger
curl -i http://localhost:8080/ping
curl -i http://localhost:8080/ready
curl -i http://localhost:8080/api/transactions
docker compose up -d --wait ledger gateway
```

При остановленном Ledger ожидаются соответственно 200, 503 и 500.
При истечении времени запроса Gateway возвращает 504.

Для проверки 504 на учебной базе откройте отдельный терминал:

```bash
docker compose exec db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB"'
```

В psql выполните:

```sql
BEGIN;
LOCK TABLE expenses IN ACCESS EXCLUSIVE MODE;
```

Пока соединение открыто, выполните в другом терминале
`curl -i http://localhost:8080/api/transactions`. После получения 504
выполните `ROLLBACK;` в psql, чтобы освободить таблицу.

## Управление стендом

- `make logs` — журналы gateway, ledger и db.
- `make compose-down` — остановка с сохранением тома PostgreSQL.
- `make migrate-down` — откат одной миграции. Откат миграции таблицы удаляет её данные.
- `make migrate-up MANAGE_DB=0` — миграция отдельно запущенной базы по DATABASE_URL.