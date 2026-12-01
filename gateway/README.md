# Gateway

Gateway принимает HTTP-запросы, преобразует JSON в Protocol Buffers и
вызывает Ledger по адресу LEDGER_ADDR. Один клиент обслуживает все запросы.
Контекст каждого запроса передаёт в Ledger срок выполнения из REQUEST_TIMEOUT.

| Маршрут | Результат |
|---|---|
| GET /ping | 200 и текст pong |
| GET /ready | 200 при доступном gRPC-сервере Ledger, иначе 503 |
| POST /api/budgets | 201 и бюджет |
| GET /api/budgets | 200 и массив бюджетов |
| POST /api/transactions | 201 и транзакция с ID |
| GET /api/transactions | 200 и массив транзакций |
| POST /api/transactions/bulk | 200, счётчики accepted, rejected и массив errors |
| GET /api/reports/summary?from=YYYY-MM-DD&to=YYYY-MM-DD | 200 и отчёт за период |

При локальном запуске сначала запустите Ledger. Затем выполните из корня проекта:

```bash
LEDGER_ADDR=localhost:50051 go -C gateway run .
```

Сборка, запуск через Compose и проверочные запросы приведены в [корневом README](../README.md).