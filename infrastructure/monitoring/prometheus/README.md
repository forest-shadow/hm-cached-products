# Prometheus

Prometheus периодически запрашивает `/metrics` у API и [PostgreSQL exporter](../postgres-exporter/README.md), сохраняет значения как временные ряды и предоставляет их для запросов PromQL. Grafana обращается к Prometheus за данными для графиков. Метрики HTTP, SQL, пула соединений и процесса формирует пакет [internal/observability](../../../internal/observability/readme.md).

В этой директории находятся общая конфигурация [prometheus.yml](prometheus.yml) и списки API targets в `targets/`. Job `api` собирается раз в 5 секунд, job `postgres` — раз в 1 секунду для наблюдения конкурентных обновлений. Используются только штатные метрики exporter и статусы его коллекторов; дополнительных recording rules нет. История хранится семь дней.

Корневой Compose подключает [targets/single-api.yml](targets/single-api.yml) с одним API. [Overlay Distributed Lock](../../compose/distributed-lock.yaml) заменяет только этот mount на [targets/distributed-lock.yml](targets/distributed-lock.yml) с тремя API. В обоих случаях файл доступен как `/etc/prometheus/api-targets.yml`, а `prometheus.yml`, интервалы, PostgreSQL job, хранилище и Grafana остаются общими.

## Конфигурация сбора и хранения метрик

```yaml
global:
  scrape_interval: 5s
  scrape_timeout: 3s

storage:
  tsdb:
    retention:
      time: 7d

scrape_configs:
  - job_name: api
    metrics_path: /metrics
    file_sd_configs:
      - files: ["/etc/prometheus/api-targets.yml"]

  - job_name: postgres
    metrics_path: /metrics
    scrape_interval: 1s
    scrape_timeout: 900ms
    static_configs:
      - targets: ["postgres-metrics:9187"]
```

| Настройка | Назначение |
| --- | --- |
| `global` | Общие значения для jobs; отдельный job может их переопределить. |
| `scrape_interval: 5s` | Частота опроса каждого target. Более частый сбор даёт больше точек и увеличивает нагрузку и объём данных. |
| `scrape_timeout: 3s` | Максимальное время одного опроса. Не должно превышать `scrape_interval`. |
| `storage` | Раздел настроек хранения метрик. Находится на верхнем уровне YAML, рядом с `global` и `scrape_configs`. |
| `storage.tsdb` | Настройки локальной базы временных рядов — Time Series Database (TSDB). |
| `storage.tsdb.retention` | Политика удаления старых данных из TSDB. |
| `storage.tsdb.retention.time: 7d` | Срок хранения собранных значений метрик: семь дней. Если ограничения времени и размера не заданы ни в YAML, ни флагами запуска, используется срок `15d`. |
| `scrape_configs` | Список jobs — групп источников метрик с общими настройками опроса. |
| `job_name: api` | Имя job, добавляемое к собранным метрикам как label `job="api"`. |
| `metrics_path: /metrics` | HTTP-путь выдачи метрик. `/metrics` используется и по умолчанию; здесь указан явно. |
| `static_configs` | Явно заданный список targets без автоматического обнаружения сервисов. |
| `file_sd_configs` | Обнаружение API targets из YAML-файла, подключённого Compose. Общая конфигурация не дублируется для другого числа API. |
| `files: ["/etc/prometheus/api-targets.yml"]` | Путь списка API внутри контейнера; обычный стенд и Distributed Lock подключают к нему разные файлы. |

Формат отдельного файла targets:

```yaml
- targets: ["api:8080"]
```

В режиме Distributed Lock список содержит `api:8080`, `api-2:8080` и `api-3:8080`. Все адреса получают прежний label `job="api"`, каждый — свой `instance`. Вместе с `metrics_path` адрес даёт, например, `http://api:8080/metrics`; запросы dashboard и экспортёр метрик продолжают работать с прежними jobs.

Параметры и возможность переопределения описаны в [справочнике конфигурации Prometheus](https://prometheus.io/docs/prometheus/latest/configuration/configuration/).

`api` — имя сервиса из [compose.yaml](../../../compose.yaml), `8080` — порт внутри контейнера. Адрес `localhost:18080` нужен для обращения к API с хоста. В контейнере Prometheus `localhost` означает сам контейнер Prometheus. Если API запускается на хосте через Air, target нужно настроить на доступный из контейнера адрес хоста.

## Нужен ли сейчас срок хранения `7d`

Для запуска Prometheus эта настройка необязательна. Для нашего локального стенда `7d` можно оставить: недельной истории достаточно для просмотра недавних прогонов, а старые измерения будут постепенно удаляться. Если сравнение экспериментов требует более длинной истории в Grafana, срок нужно увеличить.

Prometheus хранит историю в volume `prometheus_data`; retention ограничивает её возраст, а volume сохраняет данные между перезапусками контейнера. Удаление происходит целыми устаревшими блоками в фоне, поэтому это не точная очистка каждой точки сразу после истечения семи суток. Ограничение по времени также не задаёт максимальный размер данных на диске. Подробнее — в [документации локального хранения](https://prometheus.io/docs/prometheus/latest/storage/).

После удаления старых данных Grafana уже не сможет показать их из этого Prometheus. Результаты значимых прогонов сохраняем отдельно в [artifacts/](../../../artifacts/README.md).

В используемой версии Prometheus `v3.16.0` настройка `storage.tsdb.retention.time` поддерживается в YAML и имеет приоритет над одноимённым устаревшим флагом `--storage.tsdb.retention.time`. Дублировать её в `command` Compose не требуется. См. [описание TSDB для версии v3.16.0](https://github.com/prometheus/prometheus/blob/v3.16.0/docs/configuration/configuration.md#tsdb).

## Настройки запуска в Compose

| Параметр | Назначение в этом проекте |
| --- | --- |
| `--config.file=/etc/prometheus/prometheus.yml` | Путь к конфигурации внутри контейнера. |
| `--storage.tsdb.path=/prometheus` | Каталог локальной базы временных рядов. |
| `./infrastructure/monitoring/prometheus/prometheus.yml:/etc/prometheus/prometheus.yml:ro` | Подключает конфигурацию из репозитория только для чтения. |
| `./infrastructure/monitoring/prometheus/targets/single-api.yml:/etc/prometheus/api-targets.yml:ro` | Выбирает один API; Distributed Lock overlay подключает к тому же пути список из трёх API. |
| `prometheus_data:/prometheus` | Сохраняет историю в именованном Docker volume при пересоздании контейнера. |
| `127.0.0.1:19090:9090` | Делает UI и HTTP API доступными с хоста по `http://localhost:19090`. |
| `depends_on` | Запускает Prometheus после старта API и PostgreSQL exporter; готовность `/metrics` проверяется самим scrape. |

Флаги загрузки конфигурации и хранения данных описаны в [справочнике CLI Prometheus](https://prometheus.io/docs/prometheus/latest/command-line/prometheus/). Grafana в сети Compose должна обращаться к `http://prometheus:9090`.

## Проверка и применение

Команды выполняются из корня репозитория.

Проверка конфигурации отдельным контейнером без запуска зависимостей:

```bash
docker compose run --rm --no-deps --entrypoint /bin/promtool prometheus check config /etc/prometheus/prometheus.yml
```

Эта команда проверяет конфигурацию, но не доступность API. Назначение `check config` описано в [справочнике promtool](https://prometheus.io/docs/prometheus/latest/command-line/promtool/).

Запуск Prometheus вместе с зависимостями и проверка логов:

```bash
docker compose up -d --build prometheus
docker compose logs --tail=100 prometheus
```

Открой [Targets](http://localhost:19090/targets): у `api` и `postgres` должно быть состояние `UP`. Для БД дополнительно проверяем `pg_up{job="postgres"}=1` и `pg_scrape_collector_success{job="postgres"}=1` у каждого коллектора: HTTP-опрос exporter может быть успешным при частичной ошибке SQL. Затем выполни в UI PromQL-запрос `up{job="api"}` — успешный сбор должен давать `1`. Это подтверждает доступность endpoint метрик; корректность бизнес-запросов и доступность БД проверяются отдельно.

Для появления HTTP- и SQL-серий выполни чтение существующего товара и дождись следующего опроса:

```bash
curl -fsS http://localhost:18080/products/3
```

После изменения конфигурации повтори проверку через `promtool` и перезапусти сервис:

```bash
docker compose restart prometheus
```

В текущем Compose автоматическая перезагрузка основной конфигурации и HTTP endpoint `/-/reload` не включены. Файловое обнаружение самостоятельно отслеживает содержимое подключённого списка targets. При переключении mount между обычным стендом и Distributed Lock контейнер пересоздаётся командой Compose; `restart` не применяет изменения mounts. Другие способы применения описаны в [документации конфигурации](https://prometheus.io/docs/prometheus/latest/configuration/configuration/).

Конфигурация проверяется `promtool`; интеграционная проверка реального сбора и тесты результатов PromQL описаны в [README мониторинга](../README.md#проверка).

Контракты метрик: [API и PostgreSQL](../../../docs/observability/baseline-metrics.md), [кеш и Redis-клиент](../../../docs/observability/cache-metrics.md). Методика измерений: [baseline-and-cache-load-testing.md](<../../../docs/load-testing/baseline-and-cache-load-testing.md>). Общий принцип сбора: [Getting started](https://prometheus.io/docs/prometheus/latest/getting_started/).
