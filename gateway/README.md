# Gateway

Gateway слушает порт 8080. При запуске он вызывает `ledger.New(ctx)`, передаёт `ledger.Service` обработчикам и закрывает подключения при остановке. Валидацию, проверку бюджета и работу с PostgreSQL и Redis выполняет Ledger.

| Маршрут | Успешный ответ |
| --- | --- |
| GET /ping | 200, текст `pong` |
| POST /api/budgets | 201, сохранённый бюджет |
| GET /api/budgets | 200, список бюджетов |
| POST /api/transactions | 201, транзакция с ID |
| GET /api/transactions | 200, список транзакций |
| POST /api/transactions/bulk?workers=2 | 200, счётчики и ошибки по элементам |
| GET /api/reports/summary?from=YYYY-MM-DD&to=YYYY-MM-DD | 200, отчёт за период |

Ответы `/api` и ошибки передаются в JSON. При ошибке валидации возвращается 400, при превышении бюджета — 409, при таймауте — 504, при внутренней ошибке — 500. Текст ошибки находится в поле `error`.

Сборка образов, миграции Goose, запуск Compose и примеры запросов приведены в [корневом README](../README.md).

Для запуска Gateway напрямую из PowerShell оставьте PostgreSQL и Redis запущенными. После применения миграций выполните из корня проекта:

```powershell
docker compose stop gateway
$env:DATABASE_URL = 'postgres://postgres:postgres@127.0.0.1:15432/cashapp?sslmode=disable'
$env:REDIS_ADDR = '127.0.0.1:6379'
go -C gateway test -count=1 -cover ./...
go -C gateway vet ./...
go -C gateway run .
```

Отчёты кэшируются на 30 секунд. В журнале Gateway видны сообщения `report cache miss` и `report cache hit`.