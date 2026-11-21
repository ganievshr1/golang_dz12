# Finance Services

Приложение для учёта расходов и бюджетов. Gateway предоставляет HTTP API
на порту 8080. Ledger хранит данные в PostgreSQL и кэширует отчёты
в Redis на 30 секунд. Суммы в HTTP API — целые копейки, в PostgreSQL —
рубли в NUMERIC(14,2). Для запуска нужен 64-битный Go 1.23 или новее.

## Структура

| Каталог | Назначение |
| --- | --- |
| ledger/internal/domain | Сущности, валидация и интерфейсы |
| ledger/internal/repository/pg | SQL-запросы с контекстом |
| ledger/internal/service | Бюджетные правила, отчёты и конкурентный расчёт |
| ledger/internal/cache | Кэш Redis |
| ledger/internal/app | Создание подключений и сборка сервиса |
| gateway/internal/api | HTTP, DTO, логирование и таймаут |

Gateway создаёт Ledger через ledger.New(ctx), передаёт сервис в обработчики
и закрывает ресурсы через defer closeFn(). Для работы HTTP отдельный
процесс Ledger не нужен.

## Запуск из PowerShell

Команды выполняются из корня проекта при работающем Docker Desktop.

```powershell
docker compose up -d --wait

$env:DATABASE_URL = 'postgres://postgres:postgres@127.0.0.1:15432/cashapp?sslmode=disable'
$env:REDIS_ADDR = '127.0.0.1:6379'
$env:REDIS_DB = '0'
$env:REDIS_PASSWORD = ''

$goose = Join-Path (go env GOPATH) 'bin\goose.exe'
& $goose -dir ./ledger/migrations postgres $env:DATABASE_URL up

go -C gateway run .
```

Если Goose ещё не установлен:
`go install github.com/pressly/goose/v3/cmd/goose@v3.24.1`.

Для отката одной миграции замените `up` на `down`. Откат удаляет
соответствующие таблицы и их данные. Для обычного запуска он не нужен.

## Эндпоинты

| Метод и путь | Результат |
| --- | --- |
| GET /ping | 200, проверка доступности |
| POST /api/budgets | 201, создание или обновление бюджета |
| GET /api/budgets | 200, список бюджетов |
| POST /api/transactions | 201 с ID; 409 при превышении бюджета |
| GET /api/transactions | 200, список расходов |
| GET /api/reports/summary?from=YYYY-MM-DD&to=YYYY-MM-DD | 200, сводка по категориям |

Ответы: `application/json; charset=utf-8`.
Ошибки: `{"error":"..."}`.

## Отчёт по категориям

Обе границы периода обязательны и включены в расчёт.
Пропущенная дата, невозможная дата или from > to дают 400.

Пример для пустой учебной базы. Откройте второе окно PowerShell:

```powershell
$base = 'http://127.0.0.1:8080'
$OutputEncoding = [Text.UTF8Encoding]::new($false)

@{category='еда';amount=123456;description='магазин';date='2026-11-14'} |
    ConvertTo-Json -Compress |
    curl.exe -i -H 'Content-Type: application/json' --data-binary '@-' "$base/api/transactions"

@{category='транспорт';amount=78900;description='проезд';date='2026-11-14'} |
    ConvertTo-Json -Compress |
    curl.exe -i -H 'Content-Type: application/json' --data-binary '@-' "$base/api/transactions"

curl.exe -i "$base/api/reports/summary?from=2026-11-14&to=2026-11-14"
```

Ожидаемый ответ, если за день есть только эти две записи:

```json
{
  "from": "2026-11-14",
  "to": "2026-11-14",
  "total": 202356,
  "items": [
    {"category": "еда", "amount": 123456},
    {"category": "транспорт", "amount": 78900}
  ]
}
```

При промахе кэша Ledger запрашивает уникальные категории за период.
Для каждой категории отдельная горутина выполняет SUM. Результаты
записываются в разные элементы среза и читаются после WaitGroup.Wait().
При ошибке одного работника остальные получают отмену.

Во время расчёта каждые 400 мс в журнал пишется `report: calculating`.
После завершения или отмены тикер останавливается. При попадании в Redis
отчёт возвращается без SQL и без heartbeat. Пустой период: total=0, items=[].

## Таймауты запросов

По умолчанию Gateway устанавливает таймаут 2 секунды для всех маршрутов.
Чтобы изменить его, задайте REQUEST_TIMEOUT перед запуском Gateway,
например `50ms`, `1s` или `2s`. Неположительное или некорректное
значение заменяется стандартными 2s. Внутренний предел Ledger — 5s.

При истечении срока или отмене контекста API возвращает:

```http
HTTP/1.1 504 Gateway Timeout
Content-Type: application/json; charset=utf-8

{"error":"request timeout"}
```

При физическом разрыве соединения клиент уже не сможет прочитать ответ,
но SQL и расчёт получат сигнал отмены.

### Как воспроизвести таймаут

1. Остановите Gateway через Ctrl+C. В том же окне запустите:

```powershell
$env:REQUEST_TIMEOUT = '50ms'
go -C gateway run .
```

2. В другом окне из корня проекта подключитесь к локальной учебной БД:

```powershell
docker compose exec postgres psql -U postgres -d cashapp
```

Внутри psql выполните и оставьте сеанс открытым:

```sql
BEGIN;
LOCK TABLE expenses IN ACCESS EXCLUSIVE MODE;
```

3. В третьем окне запросите период, которого ещё нет в кэше:

```powershell
curl.exe -i 'http://127.0.0.1:8080/api/reports/summary?from=2098-02-01&to=2098-02-02'
```

Ожидается 504 и `{"error":"request timeout"}`. В логе Gateway:
`report: heartbeat stopped; ctx.Done: context deadline exceeded`.

При 50 мс запрос завершится раньше первого тика. Чтобы увидеть сообщения
`report: calculating`, повторите проверку с таймаутом `1s`.

4. В окне psql освободите таблицу:

```sql
ROLLBACK;
```

Затем выйдите из psql командой `\q`.

5. Остановите Gateway и верните стандартный таймаут:

```powershell
Remove-Item Env:REQUEST_TIMEOUT -ErrorAction SilentlyContinue
go -C gateway run .
```

## Тестирование

Из корня проекта:

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\check.ps1
```

В окне с заданными DATABASE_URL и REDIS_ADDR:

```powershell
$env:TEST_DATABASE_URL = $env:DATABASE_URL
$env:TEST_REDIS_DB = '15'
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\check.ps1 -Integration
```

Отдельно тесты нового задания:

```powershell
go -C ledger test -count=1 -v -run TestReportWorkerLifetime ./internal/service
go -C gateway test -count=1 -v -run TestTimeout ./internal/api
```
## Пакетный импорт транзакций

`POST /api/transactions/bulk` принимает JSON-массив транзакций. Каждый объект имеет тот же формат, что и в одиночном `POST /api/transactions`:

| Поле | Формат |
| --- | --- |
| `amount` | Положительное целое число, сумма в копейках |
| `category` | Непустая строка, категория расхода |
| `description` | Строка, необязательное описание |
| `date` | Дата в формате `YYYY-MM-DD` |

Параметр `workers` задаёт число воркеров: от 1 до 32, по умолчанию 4. Например, `?workers=2` обрабатывает пакет с двумя воркерами. Порядок сохранения записей не гарантируется.

### Пример 1. Импорт двух транзакций

PowerShell при работающем Gateway:

```powershell
$category = 'bulk-demo-' + [guid]::NewGuid().ToString('N')
$items = @(
    @{ amount = 450; category = $category; description = 'Lunch'; date = '2026-11-21' }
    @{ amount = 0; category = $category; description = 'Invalid'; date = '2026-11-21' }
)
ConvertTo-Json -InputObject $items -Compress | curl.exe -i -H 'Content-Type: application/json' --data-binary '@-' 'http://127.0.0.1:8080/api/transactions/bulk?workers=2'
```

Ожидаемый ответ — `200 OK`. Первая транзакция сохранена, вторая отклонена:

```json
{
  "accepted": 1,
  "rejected": 1,
  "errors": [
    {"index": 1, "error": "сумма транзакции должна быть положительной"}
  ]
}
```

`accepted` — число сохранённых записей, `rejected` — число отказов. `index` — позиция в исходном массиве, начиная с нуля. Если запись превышает бюджет, в её поле `error` возвращается `budget exceeded`. Даже если часть записей отклонена, завершённый импорт возвращает `200`.

### Пример 2. Неверное число воркеров

```powershell
'[]' | curl.exe -i -H 'Content-Type: application/json' --data-binary '@-' 'http://127.0.0.1:8080/api/transactions/bulk?workers=0'
```

Ожидаемый ответ — `400 Bad Request` и `{"error":"workers должен быть от 1 до 32"}`.

При корректном `workers` пустой массив возвращает `200` и `{"accepted":0,"rejected":0,"errors":[]}`. При таймауте API возвращает `504` и `{"error":"request timeout"}`. Уже сохранённые транзакции остаются в БД.
