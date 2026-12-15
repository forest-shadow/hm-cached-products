# redis

Исходящий Redis-адаптер. [`Client`](client.go) выполняет `Get`, `Set`, `Delete`, `TryAcquire` и `Release` с отдельным таймаутом каждой операции. Отсутствующий ключ возвращает
`ErrNotFound`; необязательный `OperationObserver` получает результат команды.

В `cmd/api` наблюдатель подключён к `observability.ObserveRedisOperation`. Метрики публикуются общим endpoint API `/metrics`; результаты и длительности вызовов описаны в [контракте Redis-метрик](../../../docs/observability/cache-metrics.md).

[`products`](products/readme.md) реализует Cache-Aside для товаров и статистики: чтение из Redis, загрузку из PostgreSQL при промахе, TTL и удаление кэшированных данных после успешной записи. Пространство имён, версии ключей и набор ключей для инвалидации определены внутри этого пакета в [`products_keys.go`](products/products_keys.go).

Одновременные промахи одного ключа могут объединяться локальным `singleflight` внутри одного экземпляра адаптера. Разбор реализации и границ защиты — в [заметке](../../../docs/articles/cache-stampede-singleflight.md). Опциональная межузловая Redis-аренда использует `SET NX` с TTL и освобождение по токену атомарным Lua-скриптом; она включается поверх локального singleflight. Каждая команда ограничена таймаутом клиента.

Проверка из корня проекта: `go test ./internal/adapters/redis/...`.
Тест предельных сроков клиента использует локальный TCP-сокет; отдельный Redis
для unit-тестов не требуется.

Интеграционный тест `CachedProducts` запускается командой `go test -tags=integration -count=1 -timeout=5m ./internal/adapters/redis/...`. Он требует Docker и создаёт временный Redis через Testcontainers.
