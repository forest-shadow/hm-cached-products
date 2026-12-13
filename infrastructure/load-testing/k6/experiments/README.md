# Эксперименты нагрузки

Скрипты здесь организуют конкретный эксперимент: подготавливают инфраструктуру, проверяют готовность, выбирают параметры и запускают нагрузку из `read/` или `update/`. HTTP-запросы, проверки ответов, клиентские метрики и тесты находятся в каталогах этих сценариев; общие функции запуска — в `shared/`.

| Эксперимент | Скрипт | Нагрузка | Команда |
| --- | --- | --- | --- |
| Пилот baseline без кэша | [baseline-pilot.sh](baseline-pilot.sh) | [read](../read/README.md) | `go tool task load:pilot` |
| Сессия baseline: 20 → 200 RPS | [baseline-load.sh](baseline-load.sh) | [read](../read/README.md) | `go tool task load:baseline` |
| Cache-Aside без singleflight: 20 → 200 RPS | [cache-aside-load.sh](cache-aside-load.sh) | [read](../read/README.md) | `go tool task load:cache-aside` |
| Cache-Aside с singleflight: 20 → 200 RPS | [cache-aside-load.sh](cache-aside-load.sh) | [read](../read/README.md) | `go tool task load:cache-aside:singleflight` |
| Сравнение стратегий обновления | [update-comparison.sh](update-comparison.sh) | [update](../update/README.md) | `go tool task load:update` |

Команды выполняются из корня репозитория. Нужны Docker Compose, Bash, Python 3, curl, jq и GNU date. Конфигурации сервисов и мониторинга остаются в Compose и `infrastructure/monitoring/`. Прямой вызов `read/run.sh` или `update/run.sh` предполагает уже подготовленный API.

Готовность HTTP-сервисов проверяется через [shared/wait-http.sh](../shared/wait-http.sh): между неудачными попытками пауза 1 секунда, до 30 повторов в окне 60 секунд, тайм-аут каждого запроса — 3 секунды. Промежуточные ошибки не выводятся. Если сервис так и не стал доступен, скрипт выводит одно сообщение с URL и последней ошибкой curl и останавливает эксперимент.

Пилот baseline, сессия baseline и сравнение обновлений явно задают `APP_REDIS_ADDR=''` перед подготовкой стенда: унаследованный адрес Redis не включает кеш в baseline. Эксперимент Cache-Aside явно включает Redis по адресу `redis:6379`.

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

## Сессия baseline: 20 и 200 RPS

```bash
go tool task load:baseline
go tool task load:baseline REPEATS=4 OPEN_GRAFANA=false
go tool task load:baseline PRE_ALLOCATED_VUS_20=30 PRE_ALLOCATED_VUS_200=60 OPEN_GRAFANA=false
```

[baseline-load.sh](baseline-load.sh) один раз создаёт benchmark-БД при отсутствии, останавливает API, откатывает миграции через Goose `down-to 0` и применяет их заново через `up`. Это восстанавливает исходные 7 товаров и 68 просмотров со свежими временными метками; прежние данные `products_benchmark` заменяются. Dev-БД `products` не используется: API и миграции получают фиксированный DSN с `products_benchmark`.

Затем скрипт собирает API, запускает мониторинг, ждёт готовности API, Prometheus и dashboard Grafana, открывает Grafana и последовательно вызывает существующий `read/run.sh` на 20 и 200 RPS в каждом повторе. Между уровнями API продолжает работать; между повторами API пересоздаётся без повторной сборки, как в Cache-Aside. Данные восстанавливаются один раз перед всей серией и между повторами не меняются. Генератор обращается к этому API по `http://api:8080`.

`REPEATS` — число повторов обоих уровней, по умолчанию `1`; допустимо положительное целое число. Например, `REPEATS=4` даёт четыре новых измерения на 20 RPS и четыре на 200 RPS, чтобы дополнить сохранённый baseline до пяти измерений на уровень. Проверка значения выполняется до создания артефактов и подготовки стенда.

Каждый повтор содержит два независимых измерительных прогона одного профиля:

| Уровень | Бюджет VU | Подготовка | Измерение |
| --- | --- | --- | --- |
| 20 RPS | `PRE_ALLOCATED_VUS_20=20` | `10s` | `2m` |
| 200 RPS | `PRE_ALLOCATED_VUS_200=40` | `10s` | `2m` |

`PROFILE` по умолчанию — `mixed`; он одинаков для обоих уровней. `PREPARATION_DURATION` и `MEASURE_DURATION` тоже применяются к каждому прогону. Интенсивности фиксированы; отдельные бюджеты VU переопределяются переменными из таблицы. Их достаточность и длительности предварительно проверяем пилотом на соответствующем уровне. Для запуска одного уровня с произвольным `RATE` используем `read/run.sh` против подготовленного стенда.

Прямой запуск с настройками сессии:

```bash
REPEATS=4 PROFILE=mixed PRE_ALLOCATED_VUS_20=20 PRE_ALLOCATED_VUS_200=40 MEASURE_DURATION=2m OPEN_GRAFANA=false \
  bash infrastructure/load-testing/k6/experiments/baseline-load.sh
```

Каждый повтор резервирует отдельный каталог сессии `artifacts/baseline/load/<UTC>_<commit>/` с прежней структурой: `20rps/` и `200rps/` непосредственно внутри сессии. UTC в имени соответствует началу этого повтора. У каждого уровня свои отчёты, логи и временные границы. Квантили между уровнями и повторами не объединяем. Повторный запуск в существующий каталог запрещён. При ошибке подготовки, измерения или выгрузки метрик серия останавливается до следующего уровня или повтора; уже полученные результаты сохраняются.

После каждого уровня общий экспортёр сохраняет `prometheus.json` рядом с отчётом k6. API и мониторинг остаются работать. Проверка сида и окна `24h`, фиксация условий и проверка полноты мониторинга выполняются отдельно по [методике](../../../../docs/load-testing/baseline-and-cache-load-testing.md). Итоговое сравнение с кэшем требует повторов по методике. В парном сравнении baseline и режима с кэшем используем один подготовленный набор данных: новый вызов `load:baseline` восстановит сид заново, тогда как прямой `read/run.sh` сохраняет данные.

## Серия Cache-Aside с параметрами сохранённого baseline

```bash
go tool task load:cache-aside OPEN_GRAFANA=false
go tool task load:cache-aside:singleflight OPEN_GRAFANA=false
```

Задача `load:cache-aside` сохраняет прежний эксперимент без singleflight. Задача `load:cache-aside:singleflight` включает локальное объединение загрузок. Каждая задача явно задаёт свой режим, независимо от унаследованного `APP_REDIS_SINGLEFLIGHT_ENABLED`.

Обе задачи используют [cache-aside-load.sh](cache-aside-load.sh), общий `read/run.sh` и **те же параметры нагрузки, что и [сохранённый baseline чтения](../../../../artifacts/baseline/load/20261206T125343Z_ae5f2f6/README.md)**:

| Параметр | Значение |
| --- | --- |
| Модель | `constant-arrival-rate`, один GET на итерацию |
| Профиль | `mixed`: 70% карточка, 30% статистика за `24h` |
| Популярность | В каждом маршруте 80% обращений к ID `3`, остальные — к ID `1, 2, 4, 5, 6, 7` |
| Уровни / VUs | 20 RPS / 20 VUs, затем 200 RPS / 40 VUs |
| Подготовка / измерение | `10s` / `2m` на каждом уровне |
| Тайм-аут запроса / graceful stop | `5s` / `10s` |

Эти значения скрипт задаёт явно: унаследованные `PROFILE`, `RATE`, `PRE_ALLOCATED_VUS`, длительности и тайм-ауты их не меняют. У обеих задач Task по умолчанию один повтор; для итоговой серии задаём `REPEATS=5`. Прямой вызов скрипта по умолчанию выполняет пять повторов без singleflight. Произвольные параметры нагрузки проверяем отдельно через `read/run.sh`.

```bash
go tool task load:cache-aside REPEATS=1 OPEN_GRAFANA=false
go tool task load:cache-aside:singleflight REPEATS=1 OPEN_GRAFANA=false
# Тот же запуск без Task:
REPEATS=1 OPEN_GRAFANA=false bash infrastructure/load-testing/k6/experiments/cache-aside-load.sh
APP_REDIS_SINGLEFLIGHT_ENABLED=true REPEATS=1 OPEN_GRAFANA=false \
  bash infrastructure/load-testing/k6/experiments/cache-aside-load.sh
```

Скрипт один раз восстанавливает сид **только `products_benchmark`** через те же миграции, что и baseline: прежние benchmark-данные заменяются семью товарами и 68 просмотрами со свежими временными метками. Он сохраняет снимок данных с точными временными метками, запускает Redis и один раз собирает API. Между повторами и уровнями данные PostgreSQL не меняются. Относительные временные смещения сида совпадают с baseline; абсолютные даты нового сида отличаются, поэтому состав просмотров в окне `24h` проверяем при сравнении.

Настройки кэша фиксированы: `redis:6379`, TTL товара `30s` с разбросом ±10% (27–33 секунды), TTL статистики `30s`, тайм-аут Redis `100ms`. Срок общей загрузки при включённом singleflight — `5s`. TTL товара сокращён для нагрузочного эксперимента, чтобы за две минуты измерения наблюдать несколько циклов истечения и повторного заполнения. Оба режима работают без L1 и worker.

Перед каждым повтором API запускается с новым namespace: `products_benchmark_<session-id>_<repeat>` без singleflight и `products_benchmark_singleflight_<session-id>_<repeat>` с ним. Поэтому первый уровень начинает подготовку с пустого кэша, а ключи других запусков не читаются и не удаляются. Между 20 и 200 RPS API и namespace сохраняются: второй уровень использует состояние после первого и проходит собственную подготовку. Это тот же порядок уровней и сохранение процесса API, что и у baseline. Между повторами API пересоздаётся; Redis и PostgreSQL продолжают работать. Старые benchmark-ключи удаляются по штатному TTL.

Артефакты каждого повтора сохраняются в отдельной сессии с прежним форматом имени `<UTC>_<commit>`. Без singleflight используется прежний путь:

```text
artifacts/cache-aside/load/<session-id>/
  README.md
  dataset.sql
  images.json
  20rps/
  200rps/
```

С singleflight результаты имеют такую же структуру в `artifacts/cache-aside-singleflight/load/<session-id>/`. В README каждой сессии записываются выбранный режим singleflight, срок общей загрузки и namespace Redis.

Общие параметры и ссылка на исходный baseline описаны в этом документе. `REPEATS=5` создаёт пять таких сессий без дополнительной вложенности. Для каждого повтора сохраняются namespace и образы сервисов; каждый уровень содержит собственные отчёты, логи обеих фаз и выгрузку Prometheus с метриками API, PostgreSQL, кэша и Redis-клиента. Один снимок подготовленных данных копируется в каждую сессию. При ошибке серия останавливается и сохраняет полученные артефакты. Существующий каталог не перезаписывается. API, Redis и мониторинг остаются работать после завершения.

Эксперимент запускает только Cache-Aside. Для сравнения используем сохранённые baseline чтения при сопоставимости условий по [методике](../../../../docs/load-testing/baseline-and-cache-load-testing.md); свежие парные прогоны скрипт не выполняет. В исходной сессии есть по одному измерению на уровень, поэтому для итогового сравнения пяти повторов каждого режима отдельно нужны ещё четыре повтора: `go tool task load:baseline REPEATS=4`. Пять пар сравнения способов обновления не заменяют baseline чтения. Выводы о выигрыше и проверку полноты метрик оформляем после анализа в `docs/load-testing/reports/`.

## Сравнение стратегий обновления

[update-comparison.sh](update-comparison.sh) создаёт benchmark-БД при отсутствии, применяет миграции, собирает API и запускает мониторинг. Затем вызывает `update/run.sh` для `select_for_update` и `versioned_update`, пересоздавая API между стратегиями и проверяя готовность после каждого запуска.

По умолчанию: `single_product`, 200 попыток/с, 100 VU, 10 секунд подготовки и одна минута измерения на стратегию. Параметры передаются через окружение или задачу Task:

```bash
go tool task load:update PROFILE=shared_products SHARED_PRODUCTS=3 RATE=500 PRE_ALLOCATED_VUS=100 MEASURE_DURATION=30s

RATE=50 MEASURE_DURATION=30s OPEN_GRAFANA=false \
  bash infrastructure/load-testing/k6/experiments/update-comparison.sh
```

Скрипт сохраняет результаты в `artifacts/baseline/update-comparison/<UTC>_<commit>/select_for_update/` и `versioned_update/`. При ошибке подготовки или измерения сравнение останавливается; результаты сохраняются. Общий каталог не перезаписывается. API и мониторинг остаются работать; после успешного завершения выбрана стратегия `versioned_update`. Grafana открывается перед первым прогоном, `OPEN_GRAFANA=false` отключает браузер. Контракт нагрузки, показатели отчёта и ручной запуск описаны в [update/README.md](../update/README.md).

## Выгрузка Prometheus

Пилот, сессия baseline, серия Cache-Aside и сравнение обновлений после каждого успешного измерения вызывают [shared/export-prometheus.sh](../shared/export-prometheus.sh). В update метрики сохраняются до переключения стратегии API. Для ручного вызова достаточно существующего summary; повторная нагрузка не нужна:

```bash
bash infrastructure/load-testing/k6/shared/export-prometheus.sh \
  artifacts/baseline/load/<session-id>/20rps/k6-summary.json
```

Экспортёр читает `window.start_utc` и `window.collection_end_utc`, округляет границы наружу до целых секунд и добавляет по 10 секунд с каждой стороны. Если последние samples ещё не собраны, он ждёт конца этого интервала. Затем запрашивает range vector через `/api/v1/query`, сохраняя исходные timestamps scrape.

По умолчанию используются `PROMETHEUS_URL=http://localhost:19090` и `PROMETHEUS_JOBS=api|postgres`. Для будущих экспериментов можно добавить job, например `PROMETHEUS_JOBS='api|postgres|redis'`. Сохраняются все метрики выбранных jobs, включая будущие метрики кэша внутри API.

Результат — `prometheus.json` рядом с summary: `exported_at_utc`, исходное окно k6, параметры запроса в `request` и сырой ответ в `response`. Второй аргумент позволяет выбрать другой файл. Существующая выгрузка не перезаписывается; новая публикуется только после проверки успешного ответа и непустого результата. Это проверка получения данных; полноту scrape и пригодность серверных измерений анализируем отдельно.

При ошибке выгрузки эксперимент завершается с ошибкой и сохраняет уже полученные отчёты k6. При ошибке самого k6 автоматическая выгрузка не запускается; имеющийся summary с записанным окном можно передать экспортёру вручную. История должна ещё присутствовать в Prometheus; текущий retention — 7 дней.

## Ручная подготовка baseline

Для baseline используем выделенную БД `products_benchmark`. `APP_POSTGRES_DSN` передаётся и API, и сервису миграций, чтобы они работали с одной БД:

```bash
export APP_POSTGRES_DSN='postgres://postgres:postgres@postgres:5432/products_benchmark?sslmode=disable&connect_timeout=5'
export APP_REDIS_ADDR=''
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

