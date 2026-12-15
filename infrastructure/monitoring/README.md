# Мониторинг

Конфигурации сбора и отображения метрик находятся в каталогах [postgres-exporter/](postgres-exporter/README.md), [prometheus/](prometheus/README.md) и [grafana/](grafana/README.md). Общие тесты их подключения расположены в этом каталоге.

Обычный стенд и нагрузочный эксперимент Distributed Lock используют один `prometheus.yml`. Отличается только [файл API targets](prometheus/README.md): один адрес в корневом Compose или три адреса через [Compose overlay](../compose/distributed-lock.yaml). Grafana, PostgreSQL exporter, интервалы и хранилище остаются общими.

## Проверка

Из корня проекта:

```bash
go tool task test:monitoring
# Либо напрямую:
go test -tags=integration -count=1 -timeout=10m ./infrastructure/monitoring
```

Нужны доступный Docker Compose и образы из `compose.yaml`. Тесты используют build tag `integration`, поэтому обычный `go test ./...` их не запускает.

### Подключение компонентов

[smoke_integration_test.go](smoke_integration_test.go) поднимает один временный стенд для трёх последовательных подтестов `TestMonitoringIntegration`:

- `APITargets` проверяет обнаружение одного API из файла, подключённого корневым Compose, и прежние labels/путь scrape.
- `PostgresExporter` проверяет права роли мониторинга, успешность трёх коллекторов и наличие реальных метрик в Prometheus.
- `Grafana` проверяет загрузку dashboard Product Service и запрашивает `pg_up` через источник данных Grafana, указанный в dashboard. Ожидается один ряд со значением `1`: пустой результат или ошибочный адрес источника приводят к падению теста.

Для отдельной проверки можно добавить `-run 'TestMonitoringIntegration/Grafana'` или `-run 'TestMonitoringIntegration/PostgresExporter'` к команде `go test`. Окружение создаётся и удаляется родительским тестом.

Стенд использует PostgreSQL, настройку роли, exporter, Prometheus и Grafana из реального Compose. API и опубликованные порты исключены, пароль мониторинга заменён тестовым. PostgreSQL, Prometheus и Grafana работают с временными volumes; контейнеры и volumes удаляются после теста. Рабочие данные стенда не используются.

Эта проверка подтверждает подключение компонентов и получение метрик. Отображение панелей, HTTP-метрики API, искусственные блокировки, deadlock и восстановление после отказов в неё не входят.

[api_targets_integration_test.go](api_targets_integration_test.go) дополнительно выполняет `TestDistributedLockTargetDiscovery`: получает реальную объединённую конфигурацию с overlay, проверяет одинаковые образ и полное окружение трёх API, поднимает отдельный временный monitoring-стенд и проверяет обнаружение ровно трёх API через общий `prometheus.yml`. Сами API исключены, поэтому `DOWN` для них ожидаем: тест проверяет выбор файла и обнаружение адресов. Нагрузочный скрипт отдельно требует `UP` всех трёх настоящих API перед генерацией трафика. Новый тест входит в `test:monitoring`; адресный запуск — `go test -tags=integration -count=1 -run '^TestDistributedLockTargetDiscovery$' ./infrastructure/monitoring`.

### Результаты PromQL

[promql_test.go](promql_test.go) запускает `TestDashboardPromQL` через `promtool test rules` на заданных временных рядах. Проверяются:

- суммирование ожидающих сессий, выбор БД и исключение подключений мониторинга;
- ноль при отсутствии ожиданий только для БД с собранной статистикой сессий;
- отсутствие результата при ошибке HTTP-сбора, ошибке коллектора или отсутствии его статуса, а также восстановление после ошибки;
- фильтрация блокировок по статусу именно коллектора `locks` и соответствующего экземпляра;
- группировка транзакций по состоянию и максимальный возраст транзакции;
- прирост счётчика deadlock;
- скорости событий кеша и вызовов Redis-клиента с агрегацией по экземплярам и фильтром API;
- доля попаданий с ошибками в знаменателе, отсутствие серии hit, отсутствие обращений и отключённый кеш;
- сброс счётчика при вычислении скорости и перцентили Redis-клиента по операциям, включая отсутствие вызовов.

В [testdata/postgres-promql.test.json](testdata/postgres-promql.test.json) и [testdata/cache-promql.test.json](testdata/cache-promql.test.json) хранятся входные ряды и ожидаемые labels и значения для PostgreSQL и кеша/Redis-клиента соответственно. Ссылка `panel:12:A` означает запрос `A` панели с `id: 12`. Перед запуском тест подставляет выражение из текущего JSON dashboard и заменяет `$database` на `products`, `$__rate_interval` на `1m`. Копии запросов в тестовых данных не хранятся.

По умолчанию используется `promtool` из образа Prometheus, закреплённого в Compose. Для него запускается отдельный контейнер без сети и рабочих volumes; остальные сервисы не нужны. Запуск только этих проверок:

```bash
go test -tags=integration -count=1 -run '^TestDashboardPromQL$' -v ./infrastructure/monitoring
```

Если локально установлен `promtool` той же версии, проверки можно выполнить без Docker:

```bash
PROMTOOL=/path/to/promtool go test -tags=integration -count=1 -run '^TestDashboardPromQL$' -v ./infrastructure/monitoring
```
