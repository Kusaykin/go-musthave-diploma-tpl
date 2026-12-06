# Гофермарт

Накопительная система лояльности: HTTP API, через который пользователь регистрируется, загружает
номера заказов, получает за них баллы и списывает баллы в счёт новых заказов. Дипломный проект курса
«Go-разработчик»; требования — в [SPECIFICATION.md](SPECIFICATION.md).

Сами баллы «Гофермарт» не считает. Расчёт делает внешняя система accrual: «Гофермарт» в фоне
спрашивает её о каждом загруженном заказе, пока тот не получит конечный статус, и зачисляет
начисление на счёт пользователя.

```
            HTTP API                      SQL
клиент ───────────────► «Гофермарт» ───────────────► PostgreSQL
                             │
                             │ GET /api/orders/{number}
                             ▼
                      система accrual
```

## Требования

- Go 1.26 или новее;
- PostgreSQL 13 или новее (нужна функция `gen_random_uuid()`);
- Docker — только чтобы поднять PostgreSQL командами ниже; подойдёт и любой другой способ;
- `curl` — для проверки.

## Быстрый старт

Все команды выполняются из корня репозитория. Нужны три терминала: для accrual, для «Гофермарта» и
для запросов.

### 1. PostgreSQL

Контейнер ниже принимает подключения без пароля и слушает только `localhost` — он годится
исключительно для локальной проверки. Порт `5433` выбран, чтобы не пересечься с PostgreSQL,
установленным на машине.

```sh
docker run --rm -d --name gophermart-db \
  -e POSTGRES_HOST_AUTH_METHOD=trust \
  -p 127.0.0.1:5433:5432 postgres:17
```

«Гофермарту» и accrual нужны **разные** базы:

```sh
docker exec gophermart-db createdb -U postgres gophermart
docker exec gophermart-db createdb -U postgres accrual
```

Если `createdb` отвечает, что сервер не готов, повторите через пару секунд.

### 2. Система accrual

Готовые бинарники лежат в `cmd/accrual/`; выберите файл под свою систему. Пример для macOS на
Apple Silicon:

```sh
chmod +x cmd/accrual/accrual_darwin_arm64
./cmd/accrual/accrual_darwin_arm64 -a localhost:8081 \
  -d 'postgres://postgres@localhost:5433/accrual?sslmode=disable'
```

Для Linux — `accrual_linux_amd64`, для macOS на Intel — `accrual_darwin_amd64`, для Windows —
`accrual_windows_amd64`.

### 3. «Гофермарт»

```sh
go build -buildvcs=false -o cmd/gophermart/gophermart ./cmd/gophermart

./cmd/gophermart/gophermart -a localhost:8080 -r localhost:8081 \
  -d 'postgres://postgres@localhost:5433/gophermart?sslmode=disable'
```

Таблицы создавать не нужно: миграции применяются при старте. В логе должна появиться строка
`gophermart started`.

## Проверка в динамике

Запросы выполняются в третьем терминале. Токен после регистрации сохраняется в файл `cookies.txt` и
подставляется в следующие запросы. Флаг `-i` показывает код ответа.

**1. Зарегистрировать в accrual механику вознаграждения** — 10 % за товары со словом `Bork`. Без
механики начислений не будет. Ответ `200`.

```sh
curl -i -X POST http://localhost:8081/api/goods \
  -H 'Content-Type: application/json' \
  -d '{"match": "Bork", "reward": 10, "reward_type": "%"}'
```

**2. Зарегистрировать пользователя** — ответ `200`.

```sh
curl -i -c cookies.txt -X POST http://localhost:8080/api/user/register \
  -H 'Content-Type: application/json' \
  -d '{"login": "alice", "password": "qwerty"}'
```

**3. Передать чек в accrual** — ответ `202`. Номер `12345678903` проходит проверку алгоритмом Луна.

```sh
curl -i -X POST http://localhost:8081/api/orders \
  -H 'Content-Type: application/json' \
  -d '{"order": "12345678903", "goods": [{"description": "Чайник Bork", "price": 7000}]}'
```

**4. Загрузить номер заказа в «Гофермарт»** — ответ `202`.

```sh
curl -i -b cookies.txt -X POST http://localhost:8080/api/user/orders \
  -H 'Content-Type: text/plain' -d '12345678903'
```

**5. Посмотреть заказы.** Через одну-две секунды статус станет `PROCESSED`, начисление — `700`.

```sh
curl -i -b cookies.txt http://localhost:8080/api/user/orders
```

**6. Проверить баланс** — `{"current":700,"withdrawn":0}`.

```sh
curl -i -b cookies.txt http://localhost:8080/api/user/balance
```

**7. Списать баллы** в счёт другого заказа — ответ `200`.

```sh
curl -i -b cookies.txt -X POST http://localhost:8080/api/user/balance/withdraw \
  -H 'Content-Type: application/json' \
  -d '{"order": "2377225624", "sum": 500.5}'
```

**8. Посмотреть историю списаний и баланс** — одно списание на `500.5`, баланс
`{"current":199.5,"withdrawn":500.5}`.

```sh
curl -i -b cookies.txt http://localhost:8080/api/user/withdrawals
curl -i -b cookies.txt http://localhost:8080/api/user/balance
```

Что ещё стоит попробовать:

| Запрос | Ожидаемый код |
|--------|---------------|
| шаг 7 ещё раз, с тем же номером | `422` — на этот номер списание уже было |
| списание `{"order": "18", "sum": 1000}` | `402` — недостаточно средств |
| загрузка номера `12345678904` | `422` — номер не проходит проверку алгоритмом Луна |
| шаг 4 ещё раз | `200` — номер уже загружен этим пользователем |
| любой запрос из шагов 4–8 без `-b cookies.txt` | `401` |

Остановка: `Ctrl+C` в терминалах сервисов, затем `docker stop gophermart-db` — контейнер удалится
вместе с данными. Файл `cookies.txt` с токеном после проверки удалите.

## Параметры запуска

Обязателен только адрес базы данных — `DATABASE_URI` или флаг `-d`. Переменная окружения имеет
приоритет над флагом. Краткое описание — в [cmd/gophermart](cmd/gophermart/README.md#параметры),
полная таблица и правила проверки — в [internal/config](internal/config/README.md#параметры).

## API

Описание в формате OpenAPI — [api/openapi.yaml](api/openapi.yaml). Примеры запросов — в
[cmd/gophermart](cmd/gophermart/README.md#эндпоинты), подробное поведение каждого эндпоинта — в
[internal/handler](internal/handler/README.md).

## Структура проекта

```
api/                 описание HTTP API в формате OpenAPI
cmd/
  accrual/           готовые бинарники системы расчёта начислений
  gophermart/        точка входа сервиса
docs/                схемы и описание авторизации
internal/
  accrual/           клиент accrual и фоновый обработчик начислений
  auth/              хеширование паролей, выпуск и проверка токенов
  config/            параметры запуска
  handler/           HTTP-хендлеры и роутер
  logger/            логгер
  luhn/              проверка номера заказа алгоритмом Луна
  middleware/        логирование, gzip, авторизация, восстановление после паники
  model/             сущности, тип денег, доменные ошибки
  repository/        работа с PostgreSQL
  service/           бизнес-логика
migrations/          SQL-миграции схемы
```

У каждого каталога свой README: [api](api/README.md), [cmd/gophermart](cmd/gophermart/README.md),
[docs](docs/README.md), [internal](internal/README.md), [migrations](migrations/README.md); README
внутренних пакетов перечислены в [internal](internal/README.md#пакеты).

Слои зависят друг от друга в одну сторону: `handler → service → repository`; фоновый обработчик
`accrual` работает с хранилищем напрямую.

## Примечания по реализации

- **Деньги — целое число копеек.** Тип `model.Money` хранит сумму в `int64`, в базе это
  `numeric(15,2)`; `float64` нигде не используется, поэтому при сложении и сравнении нет ошибок
  округления. Подробнее — [internal/model](internal/model/README.md).
- **Списание атомарно.** Запись о списании и уменьшение баланса выполняются в одной транзакции, а
  строка баланса на это время блокируется через `SELECT … FOR UPDATE`. Два одновременных списания не
  могут увести счёт в минус. Подробнее — [internal/repository](internal/repository/README.md).
- **Начисление выполняется ровно один раз.** Статус заказа и баланс меняются в одной транзакции и
  только если заказ ещё не завершён, поэтому повторный ответ accrual баланс не удваивает.
- **Опрос accrual — в фоне, с общей паузой по `429`.** Несколько воркеров опрашивают accrual
  параллельно; получив `429`, обработчик останавливает все запросы на время из `Retry-After`.
  Схема и подробности — [internal/accrual](internal/accrual/README.md#фоновый-обработчик).
- **Авторизация — JWT.** Пароль хранится как хеш bcrypt, токен подписан HS256 и живёт 24 часа;
  сервис принимает его в заголовке `Authorization` и в cookie. Подробнее — [docs/auth.md](docs/auth.md).
- **Схема базы создаётся миграциями** при старте сервиса. Подробнее — [migrations](migrations/README.md).

## Тесты

```sh
go test -race ./...
```

Юнит-тестам ничего, кроме Go, не нужно. Тесты, которым требуется PostgreSQL, без базы пропускаются:

- интеграционные тесты хранилища — [internal/repository](internal/repository/README.md#тесты);
- сквозной тест сервиса `TestServiceEndToEnd` — [cmd/gophermart](cmd/gophermart/README.md#тесты).

Чтобы запустить и их, задайте строку подключения к тестовой базе в переменной `TEST_DATABASE_URI`.

### Тестовая база

Подойдёт контейнер из [быстрого старта](#1-postgresql); тестам нужна **отдельная** база в нём:

```sh
docker exec gophermart-db createdb -U postgres gophermart_test

export TEST_DATABASE_URI='postgres://postgres@localhost:5433/gophermart_test?sslmode=disable'
go test -race -count=1 ./...
```

> **Внимание.** Интеграционные тесты очищают таблицы `users`, `balances`, `orders`, `withdrawals`,
> а тест миграций удаляет и создаёт их заново. Используйте отдельную базу, не рабочую.

Пользователю тестовой базы нужно право создавать схемы: сквозной тест работает в отдельной схеме
`gophermart_e2e_…` и удаляет её по завершении.

### Покрытие

```sh
go test -count=1 ./... -coverprofile=coverage.out
go tool cover -func=coverage.out
```

Без тестовой базы покрытие пакета `internal/repository` занижено: его интеграционные тесты пропущены.
Итоговую цифру следует считать с заданной `TEST_DATABASE_URI`.

## Обновление шаблона

Репозиторий создан из шаблона курса. Чтобы получать обновления автотестов и других частей шаблона,
выполните команду:

```
git remote add -m master template https://github.com/yandex-praktikum/go-musthave-diploma-tpl.git
```

Для обновления кода автотестов выполните команду:

```
git fetch template && git checkout template/master .github
```

Затем добавьте полученные изменения в свой репозиторий.
