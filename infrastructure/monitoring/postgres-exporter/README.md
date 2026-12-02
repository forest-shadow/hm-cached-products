# PostgreSQL exporter

> [`postgres_exporter`](https://github.com/prometheus-community/postgres_exporter/tree/v0.21.1) — готовый сборщик серверной статистики PostgreSQL для Prometheus. В стенде он работает как отдельный сервис `postgres-metrics`, читает системные представления и публикует `/metrics` на внутреннем порту `9187`. Версия **v0.21.1** закреплена в Compose вместе с digest образа.

## Назначение

Exporter обеспечивает постоянное наблюдение за состоянием PostgreSQL: сессиями, ожиданиями блокировок, транзакциями и deadlock. Сервис работает вместе со стендом независимо от запуска генератора нагрузки. Эти показатели помогают замечать очереди за блокировками и диагностировать задержки при обычной работе приложения.

Метрики API описывают HTTP- и SQL-вызовы и клиентский пул соединений. `sql.DBStats()` читает данные из памяти процесса API без SQL-запросов. Exporter получает серверную статистику PostgreSQL отдельным подключением и публикует её независимо от жизненного цикла API. Prometheus хранит историю измерений; Grafana запрашивает её через PromQL.

## Штатные коллекторы и границы измерений

В Compose оставлены три коллектора; остальные включённые по умолчанию отключены флагами, чтобы не выполнять лишние запросы при частом опросе:

| Коллектор | Основные метрики | Назначение |
| --- | --- | --- |
| `stat_activity` | `pg_stat_activity_count`, `pg_stat_activity_max_tx_duration` | Сессии по БД, состоянию и событию ожидания; максимальный возраст транзакций в группе |
| `locks` | `pg_locks_count` | Текущие записи блокировок по `datname` и `mode` |
| `stat_database` | `pg_stat_database_deadlocks` | Накопительное число deadlock; коллектор также публикует другую штатную статистику БД |

Для числа ожидающих сессий суммируем `pg_stat_activity_count{wait_event_type="Lock"}`. При отсутствии такой группы ноль дополняется только из успешно собранной статистики той же БД. Коллекторы собирают сведения обо всех БД экземпляра через подключение к служебной БД `postgres`, без автоматического обхода БД. Переменная `database` в Grafana фильтрует только панели PostgreSQL; HTTP/SQL/пул панели относятся к работающему API. В панелях сессий исключён `application_name=products_monitor`.

`pg_locks_count` — снимок, а не число захватов строк за период наблюдения. Коллектор агрегирует записи с известным `pg_locks.database`, поэтому блокировки ID транзакций с `database IS NULL` не входят в этот график; ожидания таких блокировок видны через `stat_activity`. Блокировки строк обычно не представлены отдельными записями. Возраст транзакции не равен времени ожидания блокировки.

Job `postgres` опрашивается раз в **1 секунду**, с `scrape_timeout = 900ms` и тайм-аутом коллектора `800ms`. API продолжает опрашиваться раз в 5 секунд. Это текущая настройка стенда; при выборе частоты учитываем стоимость опроса и требуемую подробность наблюдений. Короткие ожидания между опросами могут пропускаться; эти показатели не измеряют точное суммарное время ожидания и его p95/p99.

## Подключение и права

`postgres-monitoring-init` после готовности PostgreSQL выполняет [setup.sql](setup.sql): создаёт отдельную роль `products_monitor`, выдаёт `pg_read_all_stats` и подключение к `postgres`, задаёт read-only по умолчанию и `statement_timeout = 1500ms`. Скрипт поддерживает повторный запуск и существующий Docker volume. Это настройка роли мониторинга, а не пользовательские запросы сбора метрик.

`POSTGRES_MONITOR_PASSWORD` задаёт пароль роли и exporter; локальное значение по умолчанию — `monitoring_local`. Пароль передаётся отдельно в `DATA_SOURCE_PASS`, поэтому URL-кодирование пароля не требуется. Адрес, имя БД и `application_name` заданы флагом `--datasource.uri` в Compose. Права на бизнес-таблицы exporter не получает.

После изменения пароля пересоздайте setup и exporter:

```bash
docker compose up -d --force-recreate postgres-monitoring-init postgres-metrics
```

## Ошибки сбора

Используем готовые статусы:

- `up{job="postgres"}` — доступность HTTP endpoint;
- `pg_up{job="postgres"}` — подключение к БД;
- `pg_scrape_collector_success{collector="…"}` — результат каждого штатного коллектора.

Коллектор может завершиться ошибкой при успешном HTTP-опросе. Панели фильтруются по успешности соответствующего коллектора и `up`; пропуски не соединяются и не заменяются нулями. Причину ошибки смотрим в `docker compose logs postgres-metrics`. Отдельное recording rule для подсчёта SQL-запросов не требуется.

Права `pg_read_all_stats` должны быть выданы setup-скриптом: успешный SQL-запрос к `pg_stat_activity` сам по себе не доказывает видимость сведений о чужих сессиях. После изменения роли или подключения проверяем доступность нужной серверной статистики.

## Запуск и проверка

```bash
docker compose config --quiet
docker compose up -d --build grafana
docker compose logs --tail=100 postgres-monitoring-init postgres-metrics
```

В [Prometheus Targets](http://localhost:19090/targets) появятся jobs `api` и `postgres`. В [Grafana](http://localhost:13000) автоматически загружается **Products / Product Service**. Выберите целевую БД для панелей PostgreSQL.

Проверка конфигурации Prometheus:

```bash
docker compose run --rm --no-deps --entrypoint /bin/promtool prometheus check config /etc/prometheus/prometheus.yml
```

Полный smoke-тест реальной конфигурации:

```bash
python3 infrastructure/monitoring/postgres-exporter/smoke_test.py
```

Тест создаёт отдельный Compose project без опубликованных портов, с временными volumes. Проверяет три коллектора, права роли, ожидание строки, режимы блокировок, idle-транзакцию, освобождение строки, настоящий deadlock, сбор Prometheus, provisioning Grafana и все запросы dashboard. Отдельно проверяет отказ одного коллектора и недоступность БД. Контейнеры и volumes теста удаляются при завершении; рабочие volumes стенда не используются.

Источники: [коллекторы v0.21.1](https://github.com/prometheus-community/postgres_exporter/blob/v0.21.1/docs/configuration.md), [stat_activity](https://github.com/prometheus-community/postgres_exporter/blob/v0.21.1/collector/pg_stat_activity.go), [locks](https://github.com/prometheus-community/postgres_exporter/blob/v0.21.1/collector/pg_locks.go), [pg_locks PostgreSQL](https://www.postgresql.org/docs/19/view-pg-locks.html). Определения показателей — в [baseline-metrics.md](<../../../docs/observability/00. baseline-metrics.md>).
