# Сравнение стратегий обновления с k6

[scenario.ts](scenario.ts) создаёт нагрузку на `PUT /products/{id}` через тот же HTTP-контракт для `select_for_update` и `versioned_update`. Один запуск проверяет одну уже выбранную в API стратегию. Начинаем с одного измерительного прогона каждой стратегии; дополнительные замеры нужны при неоднозначных результатах, как описано в [методике](../../../../docs/load-testing/update-locking-comparison.md).

[run.sh](run.sh) задаёт параметры обновлений и передаёт запуск фаз общему [run-phases.sh](../shared/run-phases.sh). Общие настройки находятся в [config.ts](../shared/config.ts), HTTP-проверки — в [http.ts](../shared/http.ts), функции отчётов — в [report.ts](../shared/report.ts). Правила обновлений находятся в [workload.ts](workload.ts), итоговый отчёт — в [summary.ts](summary.ts). Общая структура и команды разработки описаны в [родительском README](../README.md).

## Запуск сравнения

```bash
go tool task load:update
```

Задача вызывает [update-comparison.sh](../experiments/update-comparison.sh) из каталога [экспериментов](../experiments/README.md): он создаёт benchmark-БД при отсутствии, применяет миграции, собирает API и запускает мониторинг. Для сравнения используются Compose-сервис `api` и БД `products_benchmark`; скрипт задаёт их адреса. Затем выполняет по одному прогону `select_for_update` и `versioned_update`, пересоздавая API для второй стратегии. В каждом прогоне подготовка и измерение разделены существующим `run.sh`. Если подготовка или измерение завершаются ошибкой, сравнение останавливается; результаты сохраняются для разбора.

По умолчанию: `single_product`, 200 попыток/с, 100 VU, 10 секунд подготовки и одна минута измерения для каждой стратегии. Это начальный уровень для сравнения с конкуренцией; при успешных чтениях создаётся около 400 HTTP-запросов/с. Видимость блокировок и отсутствие перегрузки проверяем по результатам прогона. Параметры можно переопределить:

```bash
go tool task load:update PROFILE=shared_products SHARED_PRODUCTS=3 RATE=500 PRE_ALLOCATED_VUS=100 MEASURE_DURATION=30s
```

Для прямого вызова те же настройки передаются через окружение:

```bash
RATE=50 MEASURE_DURATION=30s bash infrastructure/load-testing/k6/experiments/update-comparison.sh
```

Результаты двух стратегий находятся в `artifacts/baseline/update-comparison/<UTC>_<commit>/select_for_update/` и `versioned_update/`. Общий каталог сравнения не перезаписывается. API и мониторинг остаются работать; после завершения API использует `versioned_update`. После проверки готовности Grafana автоматически открывается один раз, перед первым прогоном; ссылка также выводится в консоль. `go tool task load:update OPEN_GRAFANA=false` отключает открытие браузера. Ошибка открытия не прерывает сравнение. Серверные метрики сохраняются в Prometheus; их выгрузка по UTC-окнам описана ниже.

100 VU — запас исполнителей для соблюдения заданного темпа. Их увеличение само по себе не повышает частоту запросов: она задаётся `RATE`. Нужный бюджет зависит от длительности пары GET → PUT; при 200 попытках/с и средней длительности 100 мс одновременно занято примерно 20 VU, плюс требуется запас на разброс задержек. Если появляются `dropped_iterations`, заданная нагрузка не выдержана. См. [распределение VU в k6](https://grafana.com/docs/k6/latest/using-k6/scenarios/concepts/arrival-rate-vu-allocation/).

## Итерация и данные

Одна итерация — попытка обновления:

```text
Выбор товара → GET текущей версии → PUT изменённого имени с expected_version → учёт исхода
```

Имя всегда отличается от прочитанного. Для `200` проверяем ID, записанные поля и увеличение версии ровно на один. `409` считается ожидаемым только с кодом `PRODUCT_VERSION_CONFLICT`; повторов после него нет. Неверный JSON, неправильные поля при `200`, `404`, `5xx` и сетевые ошибки делают прогон непригодным. При неудачном GET запрос PUT не отправляется.

Перед каждой фазой `setup()` создаёт собственные товары через POST с одинаковыми полями и версией `1`; `teardown()` удаляет только эти товары. Сид не используется и не изменяется. Каждая фаза получает новый набор товаров, поэтому записи подготовки не меняют исходное состояние измерения. При ошибке создания сценарий пытается удалить уже созданные товары перед остановкой. При жёстком прерывании процесса очистка не гарантируется; ID создавшихся товаров записаны в логе как `UPDATE_FIXTURES` после завершения setup.

Это выравнивает исходные поля тестовых товаров; размеры таблиц, состояние буферов и настройки стенда по-прежнему должны быть сопоставимы. Между прогонами исключаем посторонние записи и перезапуски во время измерения.

## Настройки

| Переменная | По умолчанию в `run.sh` | Назначение |
| --- | --- | --- |
| `UPDATE_STRATEGY` | Обязательна | `select_for_update` или `versioned_update`; записывается в отчёт. |
| `PROFILE` | `single_product` | Профиль конкуренции за товары. |
| `SHARED_PRODUCTS` | `3` | Размер набора в профиле `shared_products`. |
| `RATE` | `20` | Попытки обновления в секунду, каждая содержит GET и PUT при успешном чтении. |
| `PRE_ALLOCATED_VUS` | `20` | Фиксированное число исполнителей. |
| `PREPARATION_DURATION` | `10s` | Подготовка в обёртке; `0s` отключает её. |
| `MEASURE_DURATION` | `2m` | Измерение в обёртке. |
| `REQUEST_TIMEOUT` | `5s` | Тайм-аут одного HTTP-вызова. |
| `GRACEFUL_STOP` | `15s` | Завершение начатых итераций; должно быть больше двух HTTP-тайм-аутов. |
| `BASE_URL` | `http://api:8080` | Адрес API из контейнера k6. |

При прямом запуске `k6 run infrastructure/load-testing/k6/update/scenario.ts` задаём `PHASE`, `DURATION` и `SUMMARY_PATH`, как для сценария чтения. Переменные `PREPARATION_DURATION` и `MEASURE_DURATION` обрабатывает только обёртка.

`experiments/update-comparison.sh` и `load:update` задают для обоих вариантов свои значения по умолчанию: `RATE=200`, `PRE_ALLOCATED_VUS=100`, `MEASURE_DURATION=1m`. Одиночный `run.sh` сохраняет более низкую нагрузку из таблицы.

Профили:

- `single_product`: все VU обновляют один товар; подходит для первого сравнения с конкуренцией.
- `shared_products`: попытки по очереди распределяются по небольшому общему набору.
- `per_vu`: каждому VU принадлежит свой товар; ожидаем отсутствие конфликтов, `409` проваливает проверку.

Используется `constant-arrival-rate`: `RATE` задаёт темп попыток независимо от задержек API. Число VU ограничено; нехватка исполнителей отражается в `dropped_iterations` и делает прогон непригодным. Открытая модель не гарантирует конфликты при низкой интенсивности: если запросы успевают завершиться последовательно, `409` не будет. При успешных чтениях HTTP RPS примерно вдвое выше `RATE`. См. [описание executor k6](https://grafana.com/docs/k6/latest/using-k6/scenarios/executors/constant-arrival-rate/).

## Ручной запуск каждой стратегии

Команды выполняем из корня репозитория. Нужны те же Docker Compose, Bash, Python 3 и мониторинг, что для [ручной подготовки baseline](../experiments/README.md#ручная-подготовка-baseline).

```bash
export APP_POSTGRES_DSN='postgres://postgres:postgres@postgres:5432/products_benchmark?sslmode=disable&connect_timeout=5'
docker compose run --rm -T benchmark-db
docker compose run --rm --build -T migrate

export PROFILE=single_product RATE=50 PRE_ALLOCATED_VUS=20
export PREPARATION_DURATION=10s MEASURE_DURATION=1m
run_id="$(date -u +%Y%m%dT%H%M%SZ)_$(git rev-parse --short HEAD)"

export APP_POSTGRES_PRODUCT_UPDATE_STRATEGY=select_for_update
docker compose up --build -d api postgres-metrics prometheus grafana
curl --fail --retry 30 --retry-all-errors --retry-delay 1 --retry-max-time 60 --max-time 3 http://localhost:18080/health
docker compose logs --tail=20 api
UPDATE_STRATEGY="$APP_POSTGRES_PRODUCT_UPDATE_STRATEGY" \
  bash infrastructure/load-testing/k6/update/run.sh "artifacts/baseline/update-comparison/${run_id}_select_for_update"

export APP_POSTGRES_PRODUCT_UPDATE_STRATEGY=versioned_update
docker compose up -d --no-deps --force-recreate api
curl --fail --retry 30 --retry-all-errors --retry-delay 1 --retry-max-time 60 --max-time 3 http://localhost:18080/health
docker compose logs --tail=20 api
UPDATE_STRATEGY="$APP_POSTGRES_PRODUCT_UPDATE_STRATEGY" \
  bash infrastructure/load-testing/k6/update/run.sh "artifacts/baseline/update-comparison/${run_id}_versioned_update"
```

Перед каждым запуском сверяем стратегию в стартовом логе API и доступность targets Prometheus. `UPDATE_STRATEGY` — метка результата; она сама не переключает и не определяет стратегию запущенного API. Пример выполняет ровно по одному измерительному прогону каждого варианта; подготовка сохраняется отдельно. Если прогон непригоден, сохраняем его для разбора и повторяем в новом каталоге.

## Результаты и сравнение

Обёртка сохраняет привычные `preparation-summary.json`, `preparation-summary.md`, `preparation.log`, `k6-summary.json`, `k6-summary.md`, `k6.log`. Проверяются exit code k6 и поле `valid`. Существующие каталоги не перезаписываются.

JSON содержит исходные агрегаты k6 и пользовательский отчёт:

| Поле | Смысл |
| --- | --- |
| `config.strategy`, `config.profile` | Метка стратегии и профиль нагрузки. |
| `traffic.started`, `completed`, `without_completion` | Начатые и завершённые попытки, включая неуспешные. |
| `traffic.reads`, `updates`, `http_requests` | Завершённые GET, PUT и их сумма, без создания/удаления товаров. |
| `traffic.successes`, `conflicts`, `errors`, `timeouts` | Успешные изменения, конфликты, ошибки; тайм-ауты входят в ошибки. |
| `traffic.conflict_fraction` | Доля конфликтов среди завершённых PUT. |
| `traffic.successful_in_window_per_second` | Успешные изменения, завершённые до конца подачи нагрузки, на секунду этого окна. |
| `traffic.successful_with_drain_per_second` | Все успешные изменения, делённые на окно с завершением последних запросов. |
| `latency_ms.read`, `put_success`, `put_conflict` | HTTP-задержки отдельно для GET и двух ожидаемых исходов PUT. |
| `latency_ms.attempt`, `attempt_success`, `attempt_conflict` | Длительность пары GET → PUT, общая и отдельно по ожидаемым исходам. |
| `window` | UTC-границы подачи и завершения нагрузки для сопоставления с PostgreSQL. |

У задержек есть число наблюдений, p50, p95, p99 и другие статистики. При отсутствии конфликтов их задержка равна `null`, в Markdown — `N/A`. В отчёте должен быть хотя бы один успешный UPDATE; поток одних конфликтов не считается пригодным сравнением. HTTP-задержка берётся из `response.timings.duration`. Длительность попытки берётся из встроенной `iteration_duration` k6 с фильтром по фазе и исходу: она использует монотонный таймер и включает соединения, проверки обоих ответов и запись метрик итерации. Setup/teardown в эти распределения не входят.

Системное время используется отдельно для UTC-границ. Если оно переводится назад, счётчик `benchmark_clock_regressions` и проверка `clock_stable` делают прогон непригодным: временное окно и пропускную способность нельзя надёжно сопоставить с серверными метриками. Наблюдения выводятся в лог как `BENCHMARK_CLOCK_REGRESSION`. После стабилизации часов хоста/VM прогон повторяют в новом каталоге. Версия задаёт порядок обновлений; монотонность `updated_at` относительно предыдущего ответа не предполагается. Неожиданные ответы GET/PUT дополнительно записываются как `UPDATE_RESPONSE_ERROR` с ожидаемыми полями и началом тела ответа, не более одного сообщения на VU.

Встроенные HTTP-метрики k6 включают POST/DELETE из setup/teardown; они помечены `lifecycle=setup` и `lifecycle=teardown`, нагрузка — `lifecycle=workload`. Пользовательские счётчики и Trends этих служебных запросов не содержат. Их статусы и очистка всё равно проверяются. См. [жизненный цикл k6](https://grafana.com/docs/k6/latest/using-k6/test-lifecycle/).

Для каждого измерения сохраняем серверные метрики за `window.start_utc` → `window.collection_end_utc`: SQL-вызовы по операциям и результатам, ожидающие блокировку сессии, блокировки по режимам и прирост deadlock. `load:update` автоматически вызывает [общий экспортёр](../shared/export-prometheus.sh) после каждой стратегии, до следующего переключения API; при прямом запуске `update/run.sh` экспортёр вызываем отдельно. Создание/удаление товаров находятся вне этого окна. При выгрузке с запасом по краям учитываем, что соседние scrape могут захватить эти операции; выбираем операции GET/UPDATE, не включая `create_product` и `delete_product`. Состав метрик и ограничения `pg_locks` описаны в [контракте мониторинга](../../../../docs/observability/baseline-metrics.md).

В сравнении сопоставляем успешные изменения/с, задержки PUT и попытки отдельно для успеха и конфликта, долю конфликтов, SQL-вызовы на попытку и на успешное изменение, а также ожидания блокировок. Чтение `get_product` считаем отдельно от SQL обновления. При конфликтах оптимистичная стратегия выполняет `check_product_exists`; эта стоимость входит в результат. При отсутствии конфликтов дополнительного SELECT нет.

PASS подтверждает пригодность нагрузки и ответов, но сбор серверных метрик проверяем отдельно. К каждому прогону добавляем README и выгрузку Prometheus по [правилам артефактов](../../../../artifacts/README.md). Один замер каждой стратегии даёт предварительное сравнение; при близких или нестабильных показателях выполняем дополнительные прогоны, без обязательной серии из пяти.
