# redis

Исходящий Redis-адаптер. [`Client`](client.go) выполняет `Get`, `Set` и `Delete`
с отдельным таймаутом каждой операции. Отсутствующий ключ возвращает
`ErrNotFound`; необязательный `OperationObserver` получает результат команды.

В `cmd/api` наблюдатель подключён к `observability.ObserveRedisOperation`: каждый вызов клиента учитывается в `redis_client_operations_total{operation,result}` и histogram `redis_client_operation_duration_seconds{operation}`. Измеряется длительность операции со стороны клиента, включая ошибки и ожидание соединения. Метрики публикуются общим endpoint API `/metrics`.

[`products`](products/readme.md) реализует Cache-Aside второго этапа для товаров
и статистики: чтение из Redis, загрузку из PostgreSQL при промахе, TTL и удаление
кэшированных данных после успешной записи. Пространство имён, версии ключей и набор ключей
для инвалидации определены внутри этого пакета в [`products_keys.go`](products/products_keys.go).

Одновременные промахи одного ключа могут объединяться локальным `singleflight` внутри одного экземпляра адаптера. Разбор реализации и границ защиты — в [заметке](../../../docs/articles/cache-stampede-singleflight.md). Межузловая Redis-аренда относится к следующему этапу и пока не реализована.

Проверка из корня проекта: `go test ./internal/adapters/redis/...`.
Тест предельных сроков клиента использует локальный TCP-сокет; отдельный Redis
для unit-тестов не требуется.

Интеграционный тест `CachedProducts` запускается командой `go test -tags=integration -count=1 -timeout=5m ./internal/adapters/redis/...`. Он требует Docker и создаёт временный Redis через Testcontainers.
