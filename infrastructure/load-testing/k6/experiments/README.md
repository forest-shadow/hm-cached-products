# Эксперименты нагрузки

Скрипты здесь организуют конкретный эксперимент: подготавливают инфраструктуру, проверяют готовность, выбирают параметры и запускают нагрузку из `read/` или `update/`. HTTP-запросы, проверки ответов, клиентские метрики и тесты находятся в каталогах этих сценариев; общие функции запуска — в `shared/`.

| Эксперимент | Скрипт | Нагрузка | Команда |
| --- | --- | --- | --- |
| Пилот baseline без кэша | [baseline-pilot.sh](baseline-pilot.sh) | [read](../read/README.md) | `go tool task load:pilot` |
| Сравнение стратегий обновления | [update-comparison.sh](update-comparison.sh) | [update](../update/README.md) | `go tool task load:update` |

Команды выполняются из корня репозитория. Нужны Docker Compose, Bash, Python 3 и curl. Конфигурации сервисов и мониторинга остаются в Compose и `infrastructure/monitoring/`. Прямой вызов `read/run.sh` или `update/run.sh` предполагает уже подготовленный API.

Новый режим кэширования может использовать существующую нагрузку чтения. Отдельный сценарий k6 добавляется, когда меняются действия клиента или проверки, например для stampede или инвалидации. Новый эксперимент сначала оформляется отдельным скриптом; каталог нужен, когда появляются связанные конфиги, подготовка данных или анализ результатов.

## Пилот baseline

Для пилотного запуска есть одна задача Taskfile:

```bash
go tool task load:pilot
```

Taskfile передаёт параметры скрипту [baseline-pilot.sh](baseline-pilot.sh). Скрипт создаёт benchmark-БД при отсутствии, применяет миграции, собирает и запускает API и мониторинг, дожидается готовности API и dashboard, открывает Grafana и вызывает [read/run.sh](../read/run.sh). Параметры пилота по умолчанию: `mixed`, 20 запросов/с, 20 VU, 10 секунд подготовки и 1 минута измерения. API и мониторинг остаются работать после завершения.

Параметры можно переопределить при явном запуске задачи:

```bash
go tool task load:pilot RATE=50 MEASURE_DURATION=30s OPEN_GRAFANA=false
```

Параметры передаются скрипту через секцию `env:` задачи. По стандартным правилам Task уже экспортированная переменная окружения имеет приоритет над значением из этой секции.

Тот же скрипт можно вызвать напрямую:

```bash
RATE=50 MEASURE_DURATION=30s OPEN_GRAFANA=false \
  bash infrastructure/load-testing/k6/experiments/baseline-pilot.sh
```

`OPEN_GRAFANA=false` отключает открытие браузера; ссылка на dashboard выводится в любом случае. В WSL задача открывает браузер Windows. Ошибка открытия браузера не прерывает пилот. Результаты сохраняются в новом каталоге `artifacts/baseline/pilot/<UTC>_<commit>_pilot/` по правилам `read/run.sh`. Каталог `baseline/pilot` хранит технические проверки сценария и мониторинга; `baseline/load` — измерительные прогоны для итогового baseline. Существующие benchmark-данные не очищаются; этот пилот не заменяет проверку условий полноценного baseline.

Задача выполняется только по явной команде `load:pilot`. Для её работы дополнительно нужен `curl`. Ниже приведены команды для раздельного ручного запуска стенда и нагрузки.

## Сравнение стратегий обновления

[update-comparison.sh](update-comparison.sh) создаёт benchmark-БД при отсутствии, применяет миграции, собирает API и запускает мониторинг. Затем вызывает `update/run.sh` для `select_for_update` и `versioned_update`, пересоздавая API между стратегиями и проверяя готовность после каждого запуска.

По умолчанию: `single_product`, 200 попыток/с, 100 VU, 10 секунд подготовки и одна минута измерения на стратегию. Параметры передаются через окружение или задачу Task:

```bash
go tool task load:update PROFILE=shared_products SHARED_PRODUCTS=3 RATE=500 PRE_ALLOCATED_VUS=100 MEASURE_DURATION=30s

RATE=50 MEASURE_DURATION=30s OPEN_GRAFANA=false \
  bash infrastructure/load-testing/k6/experiments/update-comparison.sh
```

Скрипт сохраняет результаты в `artifacts/baseline/update-comparison/<UTC>_<commit>/select_for_update/` и `versioned_update/`. При ошибке подготовки или измерения сравнение останавливается; результаты сохраняются. Общий каталог не перезаписывается. API и мониторинг остаются работать; после успешного завершения выбрана стратегия `versioned_update`. Grafana открывается перед первым прогоном, `OPEN_GRAFANA=false` отключает браузер. Контракт нагрузки, показатели отчёта и ручной запуск описаны в [update/README.md](../update/README.md).

## Ручная подготовка baseline

Для baseline используем выделенную БД `products_benchmark`. `APP_POSTGRES_DSN` передаётся и API, и сервису миграций, чтобы они работали с одной БД:

```bash
export APP_POSTGRES_DSN='postgres://postgres:postgres@postgres:5432/products_benchmark?sslmode=disable&connect_timeout=5'
docker compose run --rm benchmark-db
docker compose run --rm --build migrate
docker compose up --build -d api postgres-metrics prometheus grafana

docker compose exec -T postgres psql -U postgres -d products_benchmark \
  -c 'SELECT current_database(), (SELECT count(*) FROM products) AS products, (SELECT count(*) FROM product_views) AS views;'
docker compose exec -T postgres psql -U postgres -d products_benchmark \
  -c "SELECT datname, count(*) FROM pg_stat_activity WHERE usename = 'postgres' AND backend_type = 'client backend' GROUP BY datname;"
curl --fail http://localhost:18080/health
curl --fail http://localhost:18080/products/3
curl --fail 'http://localhost:18080/products/3/stats?window=24h'
curl --fail http://localhost:19090/api/v1/targets
```

Проверяем сид: 7 товаров с ID `1`–`7`, 68 просмотров. Миграция повторно не восстанавливает изменённый сид: для сравнения нужна заранее подготовленная одинаковая БД без записей между прогонами. Учитываем время создания сида: статистика использует скользящее окно `24h`. API должен быть готов, а targets Prometheus — доступны. В Grafana выбираем `products_benchmark` для панелей PostgreSQL.

[read/run.sh](../read/run.sh) использует `--no-deps`: запуск генератора не запускает и не перенастраивает API. Для измерения без подготовки и холодного кэша предварительные GET из примера пропускаем, а состояние кэша готовим отдельно.

