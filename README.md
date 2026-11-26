# Finance Services

Gateway принимает HTTP-запросы на порту 8080. Встроенный в него Ledger хранит бюджеты и расходы в PostgreSQL и кэширует отчёты в Redis на 30 секунд. В API суммы указываются в целых копейках, в PostgreSQL они хранятся в рублях с двумя знаками после запятой.

## ДЗ 11. Запуск в PowerShell

Выполняйте команды из корня проекта. Нужны Docker Desktop в режиме Linux-контейнеров, Docker Buildx, Compose 2.17 или новее, 64-битный Go 1.23 или новее. Goose устанавливается на втором шаге.

Если у вас запущен Compose из предыдущего ДЗ, сначала остановите его командой `docker compose down --remove-orphans` из той же папки проекта. Именованный том PostgreSQL сохраняется. В проекте должен остаться один файл Compose — `docker-compose.yml`.

### 1. Проверить конфигурацию и запустить базу

```powershell
docker compose config --quiet
docker compose up -d --wait db
docker compose ps
```

Переходите к миграциям, когда у сервиса `db` появится статус `healthy`. Из Windows база доступна по адресу `127.0.0.1:15432`, из контейнеров — по адресу `db:5432`. Имя базы в обоих случаях — `cashapp`.

### 2. Применить миграции Goose

```powershell
$env:DATABASE_URL = 'postgres://postgres:postgres@127.0.0.1:15432/cashapp?sslmode=disable'
$goose = Join-Path (go env GOPATH) 'bin\goose.exe'
if (!(Test-Path $goose)) { go install github.com/pressly/goose/v3/cmd/goose@v3.24.1 }
& $goose -dir ./ledger/migrations postgres $env:DATABASE_URL up
& $goose -dir ./ledger/migrations postgres $env:DATABASE_URL status
```

Обе миграции должны иметь статус Applied. Для отката последней миграции используйте `down` вместо `up`. Откат удаляет соответствующую таблицу вместе с записями.

### 3. Собрать образы и запустить Gateway

```powershell
docker build -t finance-ledger:hw11 ./ledger
docker compose up -d --build --wait gateway
docker compose ps
```

У `db`, `redis` и `gateway` должен появиться статус `healthy`. Ledger собирается отдельно. В Compose Gateway вызывает его как Go-библиотеку. Дополнительный контекст сборки `ledger_src` передаёт исходники для зависимости `replace ... => ../ledger`.

### 4. Проверить HTTP с компьютера и из контейнера

```powershell
$base = 'http://localhost:8080'
curl.exe -i "$base/ping"
docker compose exec -T gateway wget -qO- http://127.0.0.1:8080/ping
```

Оба запроса должны вернуть `pong`. Для проверки записи используйте новую категорию при каждом запуске.

```powershell
$cat = 'hw11-' + [guid]::NewGuid().ToString('N')
$day = '2026-11-26'
$budget = @{category=$cat; limit=50000} | ConvertTo-Json -Compress
$tx = @{category=$cat; amount=12500; description='Lunch'; date=$day}

$budget | curl.exe -i -H 'Content-Type: application/json' --data-binary '@-' "$base/api/budgets"
curl.exe -i "$base/api/budgets"

$tx | ConvertTo-Json -Compress | curl.exe -i -H 'Content-Type: application/json' --data-binary '@-' "$base/api/transactions"
$tx.amount = 50001
$tx | ConvertTo-Json -Compress | curl.exe -i -H 'Content-Type: application/json' --data-binary '@-' "$base/api/transactions"

$batch = @(
    @{category=$cat; amount=1000; date=$day}
    @{category=$cat; amount=2500; date=$day}
)
ConvertTo-Json -InputObject $batch -Compress | curl.exe -i -H 'Content-Type: application/json' --data-binary '@-' "$base/api/transactions/bulk?workers=2"
curl.exe -i "$base/api/transactions"
curl.exe -i "$base/api/reports/summary?from=$day&to=$day"
curl.exe -i "$base/api/reports/summary?from=$day&to=$day"
docker compose logs --tail=40 gateway
```

| Запрос | Ожидаемый результат |
| --- | --- |
| POST бюджета и первой транзакции | 201. У транзакции есть ID |
| POST транзакции на 50001 | 409, `budget exceeded` |
| POST пакета | 200, `{"accepted":2,"rejected":0,"errors":[]}` |
| GET бюджетов и транзакций | 200. У новой категории лимит 50000 и три расхода |
| GET отчёта | 200. Сумма по новой категории 16000 копеек после расчёта. Уже закэшированный отчёт за тот же период может сохраняться до истечения TTL |

Проверить строки в PostgreSQL и повторить чтение после перезапуска Gateway:

```powershell
docker compose exec -T db psql -U postgres -d cashapp -c "SELECT amount, category FROM expenses WHERE category = '$cat' ORDER BY id;"
docker compose restart gateway
docker compose up -d --wait gateway
curl.exe -i "$base/api/transactions"
```

### 5. Проверить отдельный docker build / docker run

База с миграциями и Redis должны работать. Освободите порт 8080, затем подключите проверочный контейнер к сети проекта.

```powershell
docker compose stop gateway
docker build --build-context ledger_src=./ledger -t finance-gateway:hw11 ./gateway
docker run -d --rm --name hw11-gateway --network finance-services_default -p 8080:8080 -e "DATABASE_URL=postgres://postgres:postgres@db:5432/cashapp?sslmode=disable" -e "REDIS_ADDR=redis:6379" finance-gateway:hw11
curl.exe --fail --retry 10 --retry-all-errors --retry-delay 1 -i http://localhost:8080/ping
docker stop hw11-gateway
docker compose up -d --wait gateway
```

### 6. Запустить тесты и остановить стенд

```powershell
$env:TEST_DATABASE_URL = $env:DATABASE_URL
$env:REDIS_ADDR = '127.0.0.1:6379'
$env:TEST_REDIS_DB = '15'
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\check.ps1 -Integration
docker compose down
```

Скрипт запускает модульные тесты, `go vet`, сборку обоих модулей и интеграционные тесты Ledger. Для следующего запуска используется тот же том `postgres_data`.

## Контракты API

`GET /ping` возвращает текст. Ответы `/api` и ошибки передаются в JSON. Ошибка имеет поле `error`.

Отчёт принимает две даты в формате `YYYY-MM-DD`, обе включаются в период. Неверный интервал даёт 400. Ответ содержит `from`, `to`, `total` и `items` с полями `category` и `amount`. Для пустого периода `total=0` и `items=[]`. При промахе кэша Ledger параллельно суммирует расходы по категориям и пишет в лог `report: calculating` каждые 400 мс до завершения расчёта.

Пакетный импорт принимает JSON-массив. Для каждой транзакции нужны `category`, положительный `amount` и `date`. Поле `description` необязательно. Параметр `workers` принимает значения от 1 до 32, по умолчанию 4. Значение вне диапазона даёт 400. При частичном успехе ответ имеет статус 200, например `{"accepted":1,"rejected":1,"errors":[{"index":1,"error":"budget exceeded"}]}`. Индекс начинается с нуля. Пустой массив даёт 200 с нулевыми счётчиками. Порядок вставки может отличаться от порядка входного массива.

## Проверка таймаута

В Compose таймаут Gateway задаёт переменная `REQUEST_TIMEOUT` (по умолчанию 2s). Внутренний предел Ledger — 5s. Чтобы воспроизвести 504, при работающем стенде выполните:

```powershell
$env:REQUEST_TIMEOUT = '50ms'
docker compose up -d --wait gateway
docker compose exec db psql -U postgres -d cashapp
```

В psql выполните `BEGIN;` и `LOCK TABLE expenses IN ACCESS EXCLUSIVE MODE;`. Оставьте соединение открытым и из второго окна запросите период, которого ещё нет в кэше:

```powershell
curl.exe -i 'http://localhost:8080/api/reports/summary?from=2098-02-01&to=2098-02-02'
```

Ожидается 504 и `{"error":"request timeout"}`. Вернитесь в psql, выполните `ROLLBACK;` и выйдите через `\q`. Чтобы восстановить стандартный таймаут, в первом окне PowerShell выполните:

```powershell
Remove-Item Env:REQUEST_TIMEOUT -ErrorAction SilentlyContinue
docker compose up -d --wait gateway
```