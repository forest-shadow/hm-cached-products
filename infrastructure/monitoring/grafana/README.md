# Grafana

В этой директории хранятся настройки подключения Grafana к Prometheus и описания dashboard Product Service для наблюдения за сервисом товаров: HTTP-нагрузкой, задержками, SQL-вызовами, пулом соединений, кешем, вызовами Redis-клиента и ресурсами процесса.

Prometheus собирает и хранит метрики приложения и [PostgreSQL exporter](../postgres-exporter/README.md). Grafana запрашивает их и отображает результаты, включая ожидания блокировок и открытые транзакции PostgreSQL. Сбор метрик настраивается в соседнем каталоге [prometheus/](../prometheus/README.md), запуск сервисов — в [compose.yaml](../../../compose.yaml).

```mermaid
flowchart LR
    Browser[Браузер] -->|открывает dashboard| Grafana
    Grafana -->|запросы PromQL| Prometheus
    Prometheus -->|сбор GET /metrics| API
```

## Структура

Dashboard и файлы provisioning добавлены. При запуске Grafana источник с UID `prometheus` и dashboard в папке **Products** подключаются автоматически.

```text
grafana/
  README.md
  provisioning/
    datasources/
      prometheus.yml
    dashboards/
      dashboards.yml
  dashboards/
    README.md
    product-service.json
```

| Путь | Назначение |
| --- | --- |
| `provisioning/datasources/prometheus.yml` | Описывает подключение к Prometheus: тип, адрес, имя и UID источника. |
| `provisioning/dashboards/dashboards.yml` | Задаёт provider: откуда загружать файлы dashboard и в какой папке интерфейса их размещать. |
| `dashboards/product-service.json` | Описывает dashboard Product Service: панели, запросы, единицы измерения и расположение элементов. |

`Product Service` — название dashboard в интерфейсе, заданное полем `title` в JSON. Имя файла `product-service.json` отражает объект наблюдения — сервис товаров.

Устройство JSON, назначение основных секций и правила изменения описаны в [dashboards/README.md](dashboards/README.md).

Два каталога `dashboards` имеют разные роли: YAML в `provisioning/dashboards/` задаёт правила загрузки, а JSON в `dashboards/` содержит визуализацию. Это файловый механизм [provisioning Grafana](https://grafana.com/docs/grafana/latest/administration/provisioning/).

## Текущий dashboard

Dashboard разделён на четыре группы: ресурсы процесса API (CPU и RSS), HTTP (RPS, доля 4xx/5xx и p50/p95/p99 по маршрутам и статусам), «Кеш и Redis-клиент» и PostgreSQL. Внутри PostgreSQL выделены SQL-операции, пул соединений API, блокировки и транзакции, состояние сбора серверных метрик. Фильтр «БД PostgreSQL» применяется только к серверным графикам блокировок и транзакций; остальные панели относятся к текущему API или состоянию exporter. В секции кеша показаны обращения hit/miss/error, доля попаданий для product и stats, заполнения и инвалидации, операции Redis-клиента и их задержки p50/p95/p99. Эти метрики собирает API; серверная статистика Redis потребовала бы отдельного exporter. Секция outbox добавляется по мере реализации соответствующих метрик.

В JSON указан UID источника `prometheus`. При создании `provisioning/datasources/prometheus.yml` нужно задать этому подключению такой же `uid` и `jsonData.timeInterval: 5s`, соответствующий `scrape_interval` Prometheus. Запросы с `rate()` используют встроенную переменную Grafana `$__rate_interval`; она задаёт окно вычисления скорости с учётом частоты сбора. См. [настройку источника Prometheus](https://grafana.com/docs/grafana/latest/datasources/prometheus/configure/) и [редактор запросов](https://grafana.com/docs/grafana/latest/datasources/prometheus/query-editor/).

## Основные термины

| Термин | Определение | Пример в проекте |
| --- | --- | --- |
| **Data source** | Источник данных — настроенное подключение к системе с данными. Может использоваться несколькими dashboard. | Подключение к Prometheus по адресу `http://prometheus:9090`. |
| **Provisioning** | Создание и обновление источников данных и dashboard из файлов конфигурации. Позволяет воспроизвести настройку на новом стенде. | Автоматическое добавление подключения к Prometheus из `provisioning/datasources/prometheus.yml`. |
| **Provider** | Запись в списке `providers` файла provisioning, задающая способ и место загрузки dashboard. | Provider типа `file` с `options.path: /etc/grafana/dashboards`. |
| **UID** | Устойчивый идентификатор источника или dashboard, по которому на него можно ссылаться независимо от отображаемого имени. | UID источника `prometheus`, используемый в настройках панелей. |
| **Dashboard** | Дашборд — экран с набором связанных панелей. | Product Service — обзор состояния сервиса товаров. |
| **Panel** | Панель — отдельный элемент dashboard с запросами и настройками отображения. | График RPS, число горутин или таблица ошибок. |
| **Query** | Запрос — выражение для получения данных из источника. Язык запроса зависит от источника. | Запрос панели к Prometheus на языке PromQL: `go_goroutines{job="api"}`. |
| **PromQL** | Язык запросов Prometheus для выбора и обработки временных рядов. | `up{job="api"}` выбирает показатель успешности сбора метрик API. |
| **Time series** | Временной ряд — последовательность значений с временными метками. В Prometheus определяется именем метрики и набором labels. | Значения числа горутин одного экземпляра сервиса в последовательные моменты времени. |
| **Label** | Метка — пара ключ–значение в метаданных ряда Prometheus, используемая для выбора и группировки рядов. | `job="api"` или `status="200"`. |
| **Time range** | Временной диапазон, за который dashboard запрашивает данные. | Последние 15 минут или точное окно нагрузочного прогона. |
| **Refresh** | Повторное выполнение запросов для обновления dashboard. Частота сбора метрик настраивается отдельно через `scrape_interval` в Prometheus. | Автообновление графиков во время нагрузочного прогона. |

Понятия источника, dashboard и панели разобраны в документации [Data sources](https://grafana.com/docs/grafana/latest/datasources/) и [Dashboards](https://grafana.com/docs/grafana/latest/visualizations/dashboards/). Синтаксис запросов и labels — в [основах PromQL](https://prometheus.io/docs/prometheus/latest/querying/basics/).

## Как связаны конфигурации

При запуске Grafana читает provisioning источников данных и создаёт подключение к Prometheus. Provider dashboard задаёт каталог JSON-файлов. Панели загруженного dashboard используют это подключение для выполнения запросов. Для изменений файлов Grafana поддерживает обновление dashboard; правки через UI автоматически обратно в файлы репозитория не записываются. Подробнее — в [документации provisioning](https://grafana.com/docs/grafana/latest/administration/provisioning/).

Для нашего стенда адрес источника должен быть `http://prometheus:9090`: запрос выполняет сервер Grafana внутри сети Compose. Адрес `http://localhost:19090` предназначен для браузера на хосте; внутри контейнера Grafana `localhost` указывает на саму Grafana. Это различие также объясняется в [настройках источника Prometheus](https://grafana.com/docs/grafana/latest/datasources/prometheus/configure/).

## Подключение в Compose

| Настройка | Назначение в текущем стенде |
| --- | --- |
| `./infrastructure/monitoring/grafana/provisioning:/etc/grafana/provisioning:ro` | Подключает настройки provisioning только для чтения. |
| `./infrastructure/monitoring/grafana/dashboards:/etc/grafana/dashboards:ro` | Подключает файлы dashboard; этот путь нужно указать в `options.path` provider. |
| `grafana_data:/var/lib/grafana` | Сохраняет внутреннюю базу и состояние Grafana при пересоздании контейнера. История метрик остаётся в Prometheus. |
| `127.0.0.1:13000:3000` | Открывает интерфейс Grafana на хосте по адресу `http://localhost:13000`. |
| `GF_AUTH_ANONYMOUS_ENABLED: "true"` | Включает анонимный доступ. |
| `GF_AUTH_ANONYMOUS_ORG_ROLE: Editor` | Разрешает анонимным посетителям локального стенда использовать Explore и выполнять произвольные запросы к источникам данных. |
| `GF_SECURITY_DISABLE_INITIAL_ADMIN_CREATION: "true"` | Отключает создание начального администратора. |
| `GF_AUTH_DISABLE_LOGIN_FORM: "true"` | Скрывает форму входа. |

Текущий режим позволяет просматривать dashboard и исследовать метрики в Explore без входа. Источники и основной dashboard добавляем через файлы; их редактирование через UI отключено в provisioning. Для ручного администрирования потребуется настроить вход и соответствующие права. Требования к доступу в Explore описаны в [документации Grafana](https://grafana.com/docs/grafana/latest/visualizations/explore/get-started-with-explore/).

После изменения роли в Compose уже работающий контейнер продолжает использовать прежнее окружение. Когда понадобится применить новую роль, пересоздай только Grafana:

```bash
docker compose up -d --no-deps --force-recreate grafana
```

Обычный `docker compose restart grafana` не обновляет переменные окружения из Compose. API, PostgreSQL и Prometheus команда выше не перезапускает; история метрик остаётся в `prometheus_data`. После обновления страницы Explore доступен в боковом меню или напрямую по адресу `http://localhost:13000/explore`.

## Как посмотреть запрос сейчас без перезапуска

Если работающая Grafana ещё использует роль Viewer, выполни запрос в [Prometheus](http://localhost:19090/query). Для этого менять роль или перезапускать сервисы не требуется. Изменение роли анонимного пользователя не поддерживается API [обновления настроек Grafana во время работы](https://grafana.com/docs/grafana/latest/setup-grafana/configure-grafana/settings-updates-at-runtime/).

Например, чтобы проверить запрос товара дольше 10 мс из прогона `20261210T120730Z_a06e90c/200rps`:

1. Вставь выражение ниже и выполни запрос.
2. Открой график и выставь диапазон **10 декабря 2026 года, 12:11:30–12:12:00 UTC**. В часовом поясе UTC+3 это **15:11:30–15:12:00**. Выставь шаг 5 секунд, если интерфейс позволяет его задать.
3. Найди переход с 0 на 1 после опроса в **12:11:45.368 UTC**. Ряд показывает накопительное число запросов дольше 10 мс с запуска API; единица по вертикальной оси означает один запрос.

```promql
http_request_duration_seconds_count{
  job="api", route="GET /products/{id}", status="200"
}
-
ignoring(le)
http_request_duration_seconds_bucket{
  job="api", route="GET /products/{id}", status="200", le="0.01"
}
```

В [сохранённой выгрузке](../../../artifacts/baseline/load/20261210T120730Z_a06e90c/200rps/prometheus.json) за интервал 12:11:40.368–12:11:45.368 UTC общее число запросов выросло на 700, а бакет `le="0.01"` — на 699. Бакет `le="0.025"` вырос на 700: один запрос занял больше 10 и не больше 25 мс. Точное время этого запроса histogram не сохраняет. Такой единичный запрос не обязан заметно менять p99.

Для SQL тот же расчёт выполняется как `postgres_query_duration_seconds_count{job="api",operation="get_product"} - ignoring(le) postgres_query_duration_seconds_bucket{job="api",operation="get_product",le="0.01"}`.

Исторический график доступен, пока данные находятся в Prometheus; для текущего стенда retention составляет семь дней. Сохранённая JSON-выгрузка остаётся отдельным источником после истечения этого срока.

## Что проверить после добавления файлов

1. Prometheus собирает API: `up{job="api"}` возвращает `1`, target имеет состояние `UP`.
2. В Grafana по адресу `http://localhost:13000` появился dashboard Product Service, а его панели используют нужный источник.
3. После запросов к товарам и очередного сбора метрик появляются HTTP- и SQL-серии. Временной диапазон dashboard охватывает эти запросы.
4. Единицы панелей соответствуют метрикам: секунды для задержек, байты для памяти, запросы/с для RPS. Из бизнес-нагрузки исключены `/health` и `/metrics`.

При отсутствии данных сначала проверь диапазон времени, адрес источника и labels в запросе. Успешное подключение Grafana к Prometheus само по себе не подтверждает наличие нужного ряда.

Контракты метрик: [API и PostgreSQL](../../../docs/observability/baseline-metrics.md), [кеш и Redis-клиент](../../../docs/observability/cache-metrics.md); методика измерений — в [baseline-and-cache-load-testing.md](<../../../docs/load-testing/baseline-and-cache-load-testing.md>), общее назначение инфраструктуры — в [infrastructure/README.md](../../README.md).
