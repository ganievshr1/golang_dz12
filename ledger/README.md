# Ledger

Ledger — gRPC-сервис учёта бюджетов и расходов. Сервер слушает
0.0.0.0:50051. Порт задаёт LEDGER_PORT.

При старте Ledger открывает подключения к PostgreSQL и Redis. Входящие
RPC вызывают существующий слой бизнес-логики. Суммы в API — целые копейки.
Отчёт за период кэшируется в Redis на 30 секунд.

## Основные каталоги

- `cmd/ledger` — запуск и остановка сервера.
- `internal/grpcserver` — реализация методов LedgerService.
- `ledger/v1` — сгенерированный пакет Protocol Buffers.
- `internal/domain` — доменные модели, проверка данных и ошибки.
- `internal/service` — правило бюджета, конкурентный отчёт и пакетный импорт.
- `internal/repository/pg` — запросы PostgreSQL.
- `internal/cache` — кэш отчётов.
- `migrations` — миграции Goose.

## Локальный запуск из корня проекта

Запустите PostgreSQL и Redis, примените миграции и запустите Ledger.
В примере используются стандартные адреса из .env.example.

```bash
docker compose up -d --wait db redis
make migrate-up
DATABASE_URL='postgres://postgres:postgres@127.0.0.1:15432/cashapp?sslmode=disable' \
REDIS_ADDR='127.0.0.1:6379' \
go -C ledger run ./cmd/ledger
```

## Проверки

```bash
go -C ledger test ./...
go -C ledger vet ./...
```

Для интеграционных тестов нужны работающие PostgreSQL и Redis.
Выделите Redis DB 15 для тестов.

```bash
TEST_DATABASE_URL='postgres://postgres:postgres@127.0.0.1:15432/cashapp?sslmode=disable' \
REDIS_ADDR='127.0.0.1:6379' TEST_REDIS_DB=15 \
go -C ledger test -count=1 -tags=integration -v .
```