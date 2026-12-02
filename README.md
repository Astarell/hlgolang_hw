# Микросервис для управления пользователями на GO

Высоконагруженный REST-микросервис на Go с асинхронным
аудитом и уведомлениями, ограничением скорости, Prometheus-метриками, интеграцией
с MinIO для аватарок, контейнеризацией.

## Стек

- **Go 1.26**.
- **gorilla/mux**: маршрутизация.
- **golang.org/x/time/rate**: rate limiter.
- **prometheus/client_golang**: метрики и endpoint `/metrics`.
- **minio-go/v7**: работа с S3-совместимым хранилищем.

## Возможности

- Все 5 CRUD-операций: список, получение, создание, обновление, удаление.
- Валидация имени и email, нормализация email, проверка уникальности.
- Потокобезопасное хранилище: `sync.RWMutex`, снимки данных без гонок.
- Rate limiting 1000 req/s, burst 100 (настраивается через `RATE_LIMIT`/`RATE_BURST`).
- Загрузка/получение/удаление аватарок в MinIO.
- Health/readiness probes, graceful shutdown, JSON-логи с идентификаторами запросов.

## Структура проекта

```
.
├── main.go                      
├── config/config.go             
├── handlers/
│   ├── user_handler.go          # CRUD-обработчики
│   ├── integration_handler.go   # avatar upload/get/delete
│   ├── health_handler.go        # /healthz, /readyz
│   └── respond.go               # JSON-ответы, ошибки, декодирование
├── services/
│   ├── user_service.go          # бизнес-логика и потокобезопасное хранилище
│   ├── notification_service.go  # пул горутин для уведомлений
│   └── integration_service.go   # MinIO-клиент
├── models/user.go               # модель и валидация
├── metrics/prometheus.go        
├── utils/
│   ├── logger.go                
│   └── rate_limiter.go          # rate limiting 
├── tools/loadgen/main.go        # альтернативный нагрузочный генератор
├── prometheus/prometheus.yml
├── Dockerfile
├── docker-compose.yml
├── docker-compose.benchmark.yml
├── go.mod / go.sum
├── Makefile
└── README.md
```

## Быстрый старт

```bash
docker compose up -d --build
docker compose ps
```

Сервисы:

| Сервис | URL | Назначение |
|---|---|---|
| API | http://localhost:8080 | REST API |
| Метрики | http://localhost:8080/metrics | Prometheus |
| Liveness | http://localhost:8080/healthz | процесс жив |
| Readiness | http://localhost:8080/readyz | MinIO доступен |
| MinIO API | http://localhost:9000 | S3 |
| MinIO Console | http://localhost:9001 | `minioadmin` / `minioadmin` |
| Prometheus | http://localhost:9090 | сбор метрик |

Проверка:

```bash
curl -s http://localhost:8080/healthz
curl -s http://localhost:8080/readyz
curl -s http://localhost:8080/metrics | head
```

Остановка:

```bash
docker compose down          # сохранить данные MinIO
docker compose down -v       # удалить volume-ы
```

## API

| Метод | Путь |  Описание |
|---|---|---|
| GET | `/api/users` | список пользователей |
| GET | `/api/users/{id}` | пользователь по id |
| POST | `/api/users` | создание |
| PUT | `/api/users/{id}` | полное обновление `name`/`email` |
| DELETE | `/api/users/{id}` | удаление |
| POST/PUT | `/api/users/{id}/avatar` | загрузка аватарки (multipart, поле `file`) |
| GET | `/api/users/{id}/avatar` | presigned URL |
| DELETE | `/api/users/{id}/avatar` |  идемпотентное удаление аватарки |

Примеры:

```bash
# Создание
curl -i -X POST http://localhost:8080/api/users \
  -H 'Content-Type: application/json' \
  -d '{"name":"Иван Петров","email":"ivan@example.com"}'

# Список и получение
curl -s http://localhost:8080/api/users
curl -s http://localhost:8080/api/users/1

# Обновление
curl -i -X PUT http://localhost:8080/api/users/1 \
  -H 'Content-Type: application/json' \
  -d '{"name":"Иван П.","email":"ivan.petrov@example.com"}'

# Удаление
curl -i -X DELETE http://localhost:8080/api/users/1
```

Тело запроса:

```json
{"name": "Иван Петров", "email": "ivan@example.com"}
```

Ответ создания:

```json
{
  "id": 1,
  "name": "Иван Петров",
  "email": "ivan@example.com",
  "created_at": "2026-01-01T12:00:00Z",
  "updated_at": "2026-01-01T12:00:00Z"
}
```

Ошибки имеют единый формат:

```json
{"error":{"code":"validation_error","message":"email is not valid","details":{"email":"email is not valid"}}}
```

Валидация: имя 1–100 символов, email до 254 символов, локальная часть до 64,
формат проверяется регулярным выражением и `net/mail`, email приводится к нижнему
регистру. Дубликаты email запрещены.

## Интеграция с MinIO

```bash
# загрузить аватарку (JPEG/PNG/GIF/WebP, до 5 MiB)
curl -i -X POST http://localhost:8080/api/users/1/avatar \
  -F 'file=@avatar.png'

# получить временную ссылку (15 минут)
curl -s http://localhost:8080/api/users/1/avatar

# сразу перейти по ссылке
curl -i 'http://localhost:8080/api/users/1/avatar?redirect=true'

# удалить
curl -i -X DELETE http://localhost:8080/api/users/1/avatar
```

Тип файла определяется по содержимому (`http.DetectContentType`), а не по
заголовку клиента. Объекты лежат по ключу `avatars/{userID}` в bucket
`users-avatars`. 

Пользователи хранятся в in-memory хранилище. S3
используется для бинарных аватарок.

## Конфигурация

| Переменная | По умолчанию | Описание |
|---|---|---|
| `HTTP_ADDR` | `:8080` | адрес HTTP-сервера |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `RATE_LIMIT` | `1000` | устойчивый лимит запросов/с |
| `RATE_BURST` | `100` | размер burst |
| `AUDIT_WORKERS` | `4` | воркеры audit log |
| `AUDIT_QUEUE_SIZE` | `8192` | очередь audit log |
| `NOTIFY_WORKERS` | `4` | воркеры уведомлений |
| `NOTIFY_QUEUE_SIZE` | `8192` | очередь уведомлений |
| `SHUTDOWN_TIMEOUT` | `10s` | таймаут graceful shutdown |
| `MINIO_ENDPOINT` | пусто | `minio:9000`; пусто = интеграция выключена |
| `MINIO_PUBLIC_ENDPOINT` | пусто | хост для presigned URL (например, `localhost:9000`) |
| `MINIO_ACCESS_KEY` | - | access key |
| `MINIO_SECRET_KEY` | - | secret key |
| `MINIO_BUCKET` | `users-avatars` | bucket для аватарок |
| `MINIO_REGION` | `us-east-1` | регион для подписи S3-запросов |
| `MINIO_USE_SSL` | `false` | TLS до MinIO |

Все параметры можно переопределить через `.env` или
переменные окружения.

## Rate limiting

Используется глобальный token bucket `rate.NewLimiter(1000, 100)`. Отказы видны
в метрике `rate_limited_requests_total` и в
`http_requests_total{method,endpoint,status="429"}`.

Лимит и burst задаются переменными `RATE_LIMIT` и `RATE_BURST` в
`docker-compose.yml`. Для двух прогонов нагрузочного теста используются:

| Прогон | `RATE_LIMIT` | `RATE_BURST` | Команда |
|---|---|---|---|
| 1. Производительность | `1000000` | `100` | `wrk -t2 -c20 -d30s http://localhost:8080/api/users` |
| 2. Проверка лимитера | `1000` | `100` | `wrk -t2 -c20 -d10s http://localhost:8080/api/users` |

Прогон 1 использует `docker-compose.benchmark.yml`, который поднимает только
устойчивый лимит, оставляя burst равным 100. Прогон 2 - обычный
`docker-compose.yml`.

## Метрики

`GET /metrics`:

- `http_requests_total{method,endpoint,status}` - RPS и коды ответов;
- `http_request_duration_seconds{method,endpoint}` - гистограмма latency;
- `http_errors_total{method,endpoint,status}` - ошибки 4xx/5xx;
- `http_requests_in_flight` - запросы в обработке;
- `rate_limited_requests_total`, `rate_limiter_rps`, `rate_limiter_burst`;
- `audit_events_total`, `audit_events_dropped_total`;
- `notifications_sent_total`, `notifications_dropped_total`;
- `users_total`, `panics_recovered_total`, `app_build_info`.

## Нагрузочное тестирование

Тест состоит из двух прогонов. В обоих прогонах `RATE_BURST=100`.

### Прогон 1: производительность

`RATE_LIMIT=1000000`, `RATE_BURST=100`:

```bash
docker compose -f docker-compose.yml -f docker-compose.benchmark.yml up -d --build
wrk -t2 -c20 -d30s http://localhost:8080/api/users
```

ИЛИ

```bash
docker run --rm --network host williamyeh/wrk \
  -t2 -c20 -d30s http://localhost:8080/api/users
```

Критерии: `Requests/sec` > 1000, `Latency Avg` < 10 мс, в выводе нет строк
`Non-2xx` и `Socket errors`.

### Прогон 2: проверка лимитера

`RATE_LIMIT=1000`, `RATE_BURST=100`:

```bash
docker compose up -d --build
wrk -t2 -c20 -d10s http://localhost:8080/api/users
curl -s http://localhost:8080/metrics | grep 'status="429"'
```

Критерии: в выводе wrk появляется строка `Non-2xx`, а в `/metrics` есть
`http_requests_total{endpoint="/api/users",method="GET",status="429"}`.

ИЛИ

```bash
go run ./tools/loadgen -c 20 -d 30s -url http://localhost:8080/api/users
```

### Результаты на тестовой машине

Прогон 1 (`RATE_LIMIT=1000000`, `RATE_BURST=100`):

```text
Running 30s test @ http://localhost:8080/api/users
  2 threads and 20 connections
  Thread Stats   Avg      Stdev     Max   +/- Stdev
    Latency   154.06us  229.03us   9.93ms   92.80%
    Req/Sec    72.97k     2.10k   79.23k    72.83%
  4356262 requests in 30.00s, 652.25MB read
Requests/sec: 145199.90
Transfer/sec:     21.74MB
```

Условия выполнены: `Requests/sec` > 1000, `Latency Avg` < 10 мс, строк
`Non-2xx` и `Socket errors` нет.

Прогон 2 (`RATE_LIMIT=1000`, `RATE_BURST=100`):

```text
Running 10s test @ http://localhost:8080/api/users
  2 threads and 20 connections
  Thread Stats   Avg      Stdev     Max   +/- Stdev
    Latency   153.88us  155.47us   4.33ms   88.57%
    Req/Sec    70.82k     3.57k   78.16k    82.18%
  1423622 requests in 10.10s, 338.51MB read
  Non-2xx or 3xx responses: 1413424
Requests/sec: 140960.95
Transfer/sec:     33.52MB
```

В `/metrics` появляется счётчик отказов:

```text
http_requests_total{endpoint="/api/users",method="GET",status="429"} 1.413439e+06
rate_limiter_rps 1000
rate_limiter_burst 100
```

## Тесты и качество

```bash
go test ./...
go vet ./...
gofmt -l .

docker run --rm -v "$PWD":/src -w /src golang:1.26 go test -race ./...
```

Покрыто: CRUD, валидация, конфликты email, конкурентные чтения/записи,
конкурентное создание (уникальность ID) и тд.