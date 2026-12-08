# observability

Пакет собирает и публикует метрики HTTP, обращений к PostgreSQL, пула соединений, Redis-клиента, кеширования товаров и статистики, Go runtime и процесса API. Поддерживаются PostgreSQL baseline и Cache-Aside этапа 2.

## Устройство пакета

| Файл | Ответственность |
| --- | --- |
| [metrics.go](metrics.go) | `Metrics`, собственный registry, создание метрик, стандартные collectors и HTTP-обработчик выдачи |
| [metrics_http.go](metrics_http.go) | HTTP middleware, запись статуса ответа, количества и длительности запросов |
| [metrics_postgres.go](metrics_postgres.go) | Наблюдение SQL-вызовов и регистрация метрик пула через `sql.DBStats` |
| [metrics_redis.go](metrics_redis.go) | Наблюдение результатов и длительности Redis-операций, чтения кеша, его заполнения и инвалидации |

`New()` создаёт отдельный `prometheus.Registry` для каждого экземпляра `Metrics`. Глобальный default registry не используется. Один экземпляр создаётся при запуске API и передаётся в точки сборки HTTP, PostgreSQL и Redis.

## Подключение к приложению

Связи настраиваются в [cmd/api/main.go](../../cmd/api/main.go):

```mermaid
flowchart TD
    Main[cmd/api: один экземпляр Metrics] --> HTTP[HttpMiddleware вокруг HTTP router]
    Main --> SQL[ObservePostgresQuery как callback репозитория]
    Main --> Pool[RegisterDBPoolMetrics с db.Stats]
    Main --> Redis[ObserveRedisOperation как callback Redis-клиента]
    Main --> Cache[ObserveCacheEvent как callback CachedProducts]
    Main --> Endpoint[Handler на GET /metrics]
    HTTP --> Registry[Registry]
    SQL --> Registry
    Pool --> Registry
    Redis --> Registry
    Cache --> Registry
    Runtime[Go и process collectors] --> Registry
    Registry --> Endpoint
    Prometheus -->|scrape| Endpoint
```

- `HttpMiddleware(next)` оборачивает весь router HTTP-сервера.
- `Handler()` передаётся в `httpapi.New`, который регистрирует `GET /metrics`.
- `ObservePostgresQuery` передаётся в конструктор PostgreSQL-репозитория как `QueryObserver`. Репозиторий вызывает callback после каждого инструментированного SQL-вызова; он не зависит от библиотеки Prometheus.
- `RegisterDBPoolMetrics(db.Stats)` вызывается один раз после открытия пула. При сборе метрик функции читают состояние пула без выполнения SQL-запросов.
- `newCachedProducts` передаёт `ObserveRedisOperation` Redis-клиенту, а `ObserveCacheEvent` — обёртке `CachedProducts`.

`Handler()` публикует метрики своего registry через `promhttp.HandlerFor`. Историю временных рядов хранит внешний Prometheus; значения счётчиков приложения живут в памяти и начинаются заново после перезапуска процесса.

## Что собирается сейчас

| Метрика / группа | Labels и источник |
| --- | --- |
| `http_requests_total` | `route`, `method`, `status`; завершённые HTTP-запросы |
| `http_request_duration_seconds` | `route`, `method`, `status`; серверная длительность HTTP-запросов |
| `postgres_queries_total` | `operation`, `result`; завершённые инструментированные SQL-вызовы |
| `postgres_query_duration_seconds` | `operation`; длительность SQL-вызовов со стороны приложения |
| `postgres_pool_connections` | `state`: `open`, `in_use`, `idle`; `db.Stats()` |
| `postgres_pool_max_open_connections` | Лимит пула из `db.Stats()` |
| `postgres_pool_wait_count` | Накопительное число ожиданий соединения из `db.Stats()` |
| `postgres_pool_wait_duration_seconds_total` | Суммарное время ожиданий из `db.Stats()` |
| `cache_requests_total` | `cache`: `product`, `stats`; `result`: `hit`, `miss`, `error`; результат проверки кеша |
| `cache_fills_total` | `cache`, `result`: `ok`, `error`; попытки заполнения кеша, включая ошибки сериализации |
| `cache_invalidation_total` | `cache`, `result`: `ok`, `error`; попытки инвалидации каждого вида данных |
| `redis_client_operations_total` | `operation`: `get`, `set`, `delete`; `result`: `ok`, `miss`, `error`; вызовы Redis-клиента |
| `redis_client_operation_duration_seconds` | `operation`; длительность вызовов Redis-клиента, включая ошибки и ожидание соединения |
| `go_*` | Стандартный `GoCollector`: память Go, GC, горутины и другие показатели runtime |
| `process_*` | Стандартный `ProcessCollector`: CPU, RSS и другие показатели процесса |

HTTP- и SQL-длительности представлены histogram в секундах с границами от 1 мс до 10 с и дополнительным bucket `+Inf`. p50/p95/p99 вычисляются в Prometheus из buckets, а не обновляются приложением как отдельные значения.

HTTP `route` берётся из `r.Pattern`, например `GET /products/{id}`; для запросов без совпавшего маршрута используется `unmatched`. Методы `GET`, `POST`, `PUT`, `DELETE`, `HEAD` сохраняются, остальные получают `method="OTHER"`. Конкретные ID и URL-параметры в labels не попадают.

Обе HTTP-метрики содержат `status` с кодом ответа. Это позволяет вычислять серверные p50/p95/p99 отдельно для успешных ответов, конфликтов `409` и внутренних ошибок. Клиентские задержки по-прежнему измеряются генератором нагрузки отдельно от серверных.

В [PostgreSQL-репозитории](../adapters/postgres/products/repository.go) инструментированы операции `create_product`, `get_product`, `lock_product`, `update_product`, `check_product_exists`, `delete_product`, `get_product_stats`. Результаты: `ok`, `not_found` при `sql.ErrNoRows`, `error` при остальных ошибках. В `select_for_update` изменение даёт два наблюдения: чтение с блокировкой и запись. В `versioned_update` успешное обновление даёт одно наблюдение; отсутствие результата уточняется отдельным `check_product_exists`. Для `update_product` результат `not_found` означает отсутствие совпадения по ID и версии, включая будущий HTTP `409`; он не равнозначен HTTP `404`.

`cache` обозначает вид кешируемых данных: товар или статистику; на этапе 2 оба хранятся в Redis. `hit` означает, что данные декодированы и прошли проверки `CachedProducts`, `miss` — что ключ отсутствует, `error` — ошибку Redis или некорректные данные. `hit` включает отрицательные маркеры товара, возвращающие 404 без PostgreSQL. Успешный Redis `get` может сопровождаться `cache_requests_total{result="error"}`, если JSON повреждён. Ошибка кеша допускает успешный ответ из PostgreSQL и не равнозначна ошибке HTTP.

Одна инвалидация удаляет товар и все окна статистики одной командой: `redis_client_operations_total{operation="delete"}` увеличивается на один, а `cache_invalidation_total` — на один для `product` и на один для `stats`. Счётчики не отражают число фактически удалённых ключей. Ошибка исходной записи не создаёт события инвалидации.

Redis histogram использует границы от 0,1 мс до 10 с и `+Inf`. Он измеряет вызов Redis-клиента целиком, включая таймауты, но не чтение источника и JSON-кодирование. Фактические чтения источника доступны в `postgres_queries_total` по операциям `get_product` и `get_product_stats`. ID товаров, namespace, окна и полные ключи в labels новых метрик не передаются. Серии появляются после первого соответствующего события; при отключённом кеше Redis- и cache-серии отсутствуют.

## Текущие границы и ограничения

- HTTP middleware учитывает также `/health` и `/metrics`; их исключаем фильтрами при анализе бизнес-нагрузки. Обновление метрик происходит после возврата обработчика; запрос с необработанной паникой не будет учтён.
- SQL-время включает работу вызова клиента, сеть, блокировки и чтение результата; для вызовов через пул также может включать получение соединения.
- `BEGIN`, `COMMIT`, `ROLLBACK`, стартовый `PingContext` и их ошибки не инструментированы. Ожидание соединения при начале транзакции отражается в метриках пула, но не в SQL histogram. Конфликт версии после успешного чтения строки не превращает это чтение в SQL-ошибку.
- `postgres_pool_wait_count` сейчас экспортируется как Gauge с накопительным значением; остальные типы и единицы указаны в контракте метрик.

Контракты метрик: [API и PostgreSQL](../../docs/observability/baseline-metrics.md), [кеш и Redis-клиент](../../docs/observability/cache-metrics.md). Методика нагрузочных измерений — в [baseline-and-cache-load-testing.md](<../../docs/load-testing/baseline-and-cache-load-testing.md>).
