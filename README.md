# CashCraft — система аналитики личных трат

Итоговое задание по Go, Светников Максим

CashCraft принимает расходы и бюджеты из Google Таблиц и возвращает отчёт по категориям за выбранный период. Деньги в таблице отображаются в рублях, в HTTP API и PostgreSQL хранятся целые копейки. В проекте три сервиса на Go, PostgreSQL и Redis.

## Локальный запуск

Установите Docker с Compose v2. В чистой копии репозитория выполните из корня в PowerShell:

```powershell
Copy-Item .env.example .env
docker compose up -d --build
curl.exe http://localhost:8080/ping
```

В уже настроенной папке используйте существующий `.env`. Ответ Gateway — `{"status":"ok"}`. В Linux и macOS для копирования файла подходит `cp .env.example .env`. Первый запуск загружает зависимости и применяет миграции Goose. Состояние контейнеров показывает `docker compose ps -a`. Для сервиса `migrate` нормальный итог — `Exited (0)`.

Для остановки выполните `docker compose down`. Данные PostgreSQL сохраняются в томе `pgdata` и доступны при следующем запуске. Порт Gateway по умолчанию привязан к `127.0.0.1:8080`. Значение можно изменить в `HTTP_PORT`.

## Проверка за один запуск

```powershell
python scripts/demo.py
docker compose logs --since 5m ledger
```

Скрипт использует стандартную библиотеку Python 3. Каждый запуск регистрирует два тестовых аккаунта с уникальными адресами. Он создаёт бюджет на продукты в 2 000 ₽, добавляет расход через API и проверяет отказ с HTTP 409 при превышении лимита. Затем импортирует две корректные строки CSV и проверяет номер строки с ошибочной датой. В ноябрьском отчёте получается **1 080 ₽**: продукты — **1 000 ₽ (50% бюджета)**, транспорт — **80 ₽**. Сценарий также проверяет повторный запрос отчёта, изоляцию аккаунтов, перенос данных через CSV и перерасчёт после изменений. Успешный запуск завершается строкой `CashCraft demo passed.`

## Google Таблицы

В каталоге `sheets` находятся [шаблон с примером расходов](sheets/CashCraft.xlsx), [Google Apps Script](sheets/Code.gs) и [инструкция для подключения и демонстрации](sheets/README.md). В личной копии пользователь авторизуется через меню CashCraft, отправляет строки бюджета и расходов, затем обновляет лист «Отчёт». Для автоматической отправки предусмотрен устанавливаемый триггер редактирования.

Для запроса из Google нужен публичный HTTPS-адрес. Вариант для своего сервера:

1. Направьте DNS-запись домена на сервер и откройте входящие TCP-порты 80 и 443.
2. Задайте в `.env` свой `PUBLIC_DOMAIN`, случайный `JWT_SECRET` длиной минимум 32 байта и случайный `POSTGRES_PASSWORD` до первого запуска БД. Для пароля БД удобно использовать 32 случайных байта в hex, поскольку он входит в URI подключения. Значения из примера предназначены для локального знакомства.
3. Запустите `docker compose --profile public up -d --build`. Caddy выпустит сертификат и направит запросы на Gateway. Проверьте `https://ваш-домен/ping` и укажите адрес без пути в меню таблицы.

## Устройство приложения

| Компонент | Назначение |
| --- | --- |
| Gateway | Проверяет JWT, извлекает идентификатор владельца, валидирует HTTP-запрос и вызывает Auth или Ledger по gRPC. Записывает в журнал маршрут, метод, код ответа, ID пользователя и длительность. |
| Auth | Регистрирует пользователя, хранит bcrypt-хеш пароля и выпускает подписанный JWT с ограниченным сроком жизни. Параметр `JWT_TTL` по умолчанию равен `1h`. |
| Ledger | Выполняет операции с бюджетами и расходами, рассчитывает отчёты и обрабатывает CSV. Домен и сценарии находятся в `internal/ledger`, адаптеры PostgreSQL, Redis и gRPC — в подпакетах. |
| PostgreSQL | Хранит пользователей, бюджеты, транзакции и версии данных. SQL-схема находится в `migrations`. |
| Redis | Хранит JSON списков бюджетов и отчётов с TTL. При ошибке чтения из кеша Ledger рассчитывает ответ через PostgreSQL. |

Бюджет действует по категории одного пользователя за всё время. Категория без бюджета допускает расходы. Точное достижение лимита разрешено. Более высокая сумма, как и попытка снизить лимит ниже уже потраченного, возвращает HTTP 409. Изменение откатывается в той же SQL-транзакции. Строка версии пользователя сериализует конкурентные записи. Отчёт включает обе граничные даты, расходы за период и процент этих расходов от действующего лимита. Для категории без лимита в API `limit_cents` и `budget_percent` равны нулю.

## HTTP API

Полная [спецификация OpenAPI](docs/openapi.yaml) описывает поля, коды ответов и схемы ошибок. Публичные маршруты — `GET /ping`, `POST /auth/register` и `POST /auth/login`. Все операции под `/api` требуют заголовок `Authorization: Bearer <JWT>`.

| Маршрут | Методы |
| --- | --- |
| `/api/transactions` и `/api/transactions/{id}` | POST, GET списка; GET, PUT, DELETE записи |
| `/api/budgets` и `/api/budgets/{category}` | POST с upsert, GET списка; GET, PUT, DELETE бюджета |
| `/api/reports/summary?from=YYYY-MM-DD&to=YYYY-MM-DD` | GET |
| `/api/transactions/import.csv` и `/api/transactions/export.csv` | POST импорта, GET экспорта |

Пример защищённого запроса из PowerShell:

```powershell
$base = 'http://localhost:8080'
$account = @{email = "demo-$([guid]::NewGuid())@example.org"; password = [guid]::NewGuid().ToString()} | ConvertTo-Json
$token = (Invoke-RestMethod "$base/auth/register" -Method Post -ContentType application/json -Body $account).access_token
$headers = @{Authorization = "Bearer $token"}
Invoke-RestMethod "$base/api/budgets" -Headers $headers -Method Post -ContentType application/json -Body '{"category":"food","limit_cents":200000}'
Invoke-RestMethod "$base/api/transactions" -Headers $headers -Method Post -ContentType application/json -Body '{"category":"food","amount_cents":75000,"description":"market","date":"2026-11-02"}'
Invoke-RestMethod "$base/api/reports/summary?from=2026-11-01&to=2026-11-30" -Headers $headers | ConvertTo-Json -Depth 4
```

Формат CSV — UTF-8, заголовок `date,category,amount_cents,description`. Допускаются кавычки, запятые и переносы строк в описании. Импорт ограничен 2 МиБ и 2 000 строками данных. Неверный заголовок или синтаксис CSV останавливает импорт до записи данных. Ошибки полей и превышение бюджета отмечаются в `errors` с номером строки, корректные строки сохраняются. Повторный импорт создаёт новые транзакции. [Пример CSV](examples/transactions.csv).

## Проверка Redis

При двух запросах одного отчёта подряд в журнале Ledger видны `cache miss` и `cache hit` с полем `kind=report:summary`. Списки бюджетов используют `kind=budgets:all`. Демо выше вызывает обе пары запросов.

```powershell
docker compose exec redis redis-cli --scan --pattern 'report:summary:*'
docker compose exec redis redis-cli --scan --pattern 'budgets:all:*'
```

Сразу после запроса скопируйте ключ из вывода. Команда `docker compose exec redis redis-cli TTL "<ключ>"` покажет оставшееся время в секундах. При заданном пароле Redis используйте переменную `REDISCLI_AUTH` для клиента.

Ключ отчёта имеет вид `report:summary:<пользователь>:<версия>:<from>:<to>`, бюджета — `budgets:all:<пользователь>:<версия>`. Идентификатор пользователя кодируется base64url. Ledger читает текущую версию из PostgreSQL перед обращением к кешу. Успешная запись меняет версию в той же транзакции: следующие чтения сразу используют новый ключ, а старый истекает по TTL. Значения `REDIS_REPORT_TTL` и `REDIS_BUDGET_TTL` по умолчанию равны `30s` и `20s`. Вне Compose используются `REDIS_ADDR` (по умолчанию `localhost:6379`), `REDIS_DB` (0) и необязательный `REDIS_PASSWORD`.

## Тесты

```powershell
docker compose --profile test run --build --rm test
```

В контейнере выполняется `go test -race -count=1 -coverprofile=cover.out ./...` с PostgreSQL и Redis. Тесты проверяют конкурентную запись при ограниченном бюджете, изоляцию владельцев, период отчёта, истечение TTL, CSV, проверку JWT и HTTP-обработчики. Профиль покрытия записывается в [cover.out](cover.out).

Для обычного запуска с локальным Go 1.26+ выполните `go test -coverprofile=cover.out ./...`. Интеграционные тесты подключаются к подготовленным хранилищам при заданных `TEST_DATABASE_URL` и `TEST_REDIS_ADDR`. Отчёт по функциям выводит `go tool cover -func=cover.out`. Контракт gRPC и сгенерированные Go-типы находятся в [api/pb](api/pb).
