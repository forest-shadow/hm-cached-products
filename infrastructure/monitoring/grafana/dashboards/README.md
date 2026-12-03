# Dashboard Product Service

В этой директории хранятся JSON-описания dashboard. Файл [product-service.json](product-service.json) задаёт экран Product Service для текущего PostgreSQL baseline: HTTP, SQL, пул соединений, CPU и память процесса сервиса, общие блокировки и транзакции БД.

В файле используется модель Grafana Classic: один JSON-объект с общими настройками и массивом `panels`. JSON описывает запросы и отображение; значения метрик Grafana получает из Prometheus. Подключение источника и загрузку файлов настраивает provisioning, описанный в [README Grafana](../README.md).

## Принцип организации

Структуру удобно читать от общего к частному:

```text
product-service.json
  id, uid, title, tags              идентификация dashboard
  timezone, time, refresh           время и обновление
  timepicker, editable, graphTooltip
  schemaVersion, version           версии формата и dashboard
  templating, annotations          переменные и события
  panels[]
    id, type, title, description    назначение панели
    gridPos                        положение и размер
    datasource                     источник данных
    targets[]                      запросы к источнику
    fieldConfig                    формат значений
    options                        настройки визуализации
```

Первая панель — текстовая памятка о границах измерений. Затем идут HTTP RPS и доля 4xx/5xx, HTTP-перцентили, SQL-нагрузка и задержки, состояние пула, CPU и RSS. Отдельная группа PostgreSQL locks показывает ожидания, открытые транзакции, deadlock и состояние сбора через PostgreSQL exporter. Запросы относятся к уже реализованным метрикам; панели кэшей добавляются после появления соответствующего инструментирования.

## Общие настройки dashboard

| Поле | Назначение | Текущее значение |
| --- | --- | --- |
| `id` | Числовой ID, назначаемый Grafana при сохранении. | `null` — локальный ID экземпляра не закреплён. |
| `uid` | Устойчивый идентификатор dashboard. | `product-service`. |
| `title` | Название в интерфейсе. | `Product Service`. |
| `tags` | Метки для поиска dashboard. | `cached-products`, `baseline`. |
| `timezone` | Часовой пояс отображения времени. | `utc`. |
| `time` | Начальный временной диапазон. | От `now-15m` до `now`. |
| `refresh` | Интервал повторных запросов dashboard. | `5s`. |
| `timepicker.refresh_intervals` | Варианты интервала обновления в интерфейсе. | `5s`, `10s`, `30s`, `1m`. |
| `editable` | Разрешение редактировать dashboard через UI. | `false`; права пользователя проверяются отдельно. |
| `graphTooltip` | Режим общего курсора и подсказок. | `1` — общий курсор между панелями. |
| `schemaVersion` | Версия формата JSON Grafana. | `41`; это не версия приложения Grafana. |
| `version` | Версия самого dashboard. | `3`. |
| `templating.list` | Определения переменных dashboard. | `database` — выбор БД только для панелей PostgreSQL locks. |
| `annotations.list` | Источники отметок событий на графиках. | Пустой список: источники событий не настроены. |
| `panels` | Массив панелей. | Одна текстовая панель, строка группы и пятнадцать графических панелей. |

`templating` задаёт переменную `database` из label `datname` метрики `pg_stat_database_deadlocks`; `annotations` пока пуст. HTTP/SQL/пул панели относятся к API и не фильтруются этой переменной. Встроенная переменная `$__rate_interval` работает без записи в `templating.list`. Общая модель описана в [документации JSON dashboard](https://grafana.com/docs/grafana/latest/visualizations/dashboards/build-dashboards/view-dashboard-json-model/).

## Устройство панели

| Поле | Назначение | Пример в файле |
| --- | --- | --- |
| `id` | Уникальный числовой идентификатор панели внутри dashboard. | `2` у графика HTTP RPS. |
| `type` | Тип визуализации. | `text` для памятки, `timeseries` для графиков. |
| `title`, `description` | Название и пояснение границ измерения. | Описание SQL-панели уточняет, что транзакционные команды не учитываются. |
| `gridPos` | Координаты `x`, `y` и размеры `w`, `h` в сетке. | `x: 12`, `w: 12` — правая половина сетки шириной 24 колонки. |
| `datasource` | Тип и UID подключения для панели. | `type: prometheus`, `uid: prometheus`. |
| `targets` | Список запросов панели. | HTTP-перцентили используют три запроса: p50, p95, p99. |
| `fieldConfig` | Общие настройки отображения значений и отдельные переопределения. | Единица `s` для задержек. |
| `options` | Параметры выбранной визуализации. | Легенда снизу и подсказка по нескольким рядам. |

`id` dashboard, `id` панели и `uid` источника относятся к разным объектам. Значение `datasource.uid` должно совпадать с UID подключения из provisioning; оно не задаёт HTTP-адрес Prometheus.

У текстовой панели нет запросов: `options.mode: markdown` задаёт формат, `options.content` содержит памятку. У графиков `options.legend` настраивает список рядов, `options.tooltip.mode: multi` — показ нескольких рядов в подсказке одной панели. Описание доступных настроек: [параметры панели](https://grafana.com/docs/grafana/latest/visualizations/panels-visualizations/configure-panel-options/) и [Time series](https://grafana.com/docs/grafana/latest/visualizations/panels-visualizations/visualizations/time-series/).

## Устройство запроса в `targets`

| Поле | Назначение | Пример в файле |
| --- | --- | --- |
| `refId` | Идентификатор запроса, уникальный внутри панели. | `A`, `B`, `C` для трёх HTTP-перцентилей. |
| `datasource` | Подключение для конкретного запроса. | Тот же источник `prometheus`, что у панели. |
| `expr` | Выражение PromQL, выполняемое в Prometheus. | `rate(process_cpu_seconds_total{job="api"}[$__rate_interval])`. |
| `legendFormat` | Шаблон названия ряда с подстановкой labels. | `{{route}} / {{status}} p95`. |
| `range`, `instant` | Выбор запроса за интервал или на один момент времени. | `range: true`, `instant: false` — ряд точек для графика. |

Встроенную переменную `$__rate_interval` Grafana заменяет окном для `rate()` с учётом разрешения графика и частоты сбора метрик. Для источника нужно указать `jsonData.timeInterval: 5s`, согласованное с Prometheus. `refresh: 5s` управляет обновлением экрана, а `scrape_interval: 5s` в Prometheus — сбором новых значений. Это разные настройки. Подробнее — в [редакторе запросов Prometheus](https://grafana.com/docs/grafana/latest/datasources/prometheus/query-editor/).

Фильтр `{job="api"}` в запросах выбирает метрики API: Prometheus добавляет им метку `job="api"` согласно настройке `job_name: api` в [prometheus.yml](../../prometheus/prometheus.yml). Название dashboard «Product Service» используется только для отображения в Grafana и не влияет на выбор метрик.

HTTP-фильтр `route=~".* /products.*"` выбирает бизнес-маршруты: label `route` содержит шаблон с методом, например `GET /products/{id}`.

## Формат значений в `fieldConfig`

В `fieldConfig.defaults` заданы единицы измерения и границы шкалы для всех рядов панели. В текущем dashboard используются следующие настройки:

| Настройка | Назначение | Где используется |
| --- | --- | --- |
| `unit: reqps` | Запросы в секунду. | HTTP RPS. |
| `unit: ops` | Операции в секунду. | SQL-вызовы. |
| `unit: s` | Длительность в секундах. | HTTP- и SQL-перцентили. |
| `unit: percentunit` | Доля от 0 до 1, отображаемая как процент. | Доля 4xx/5xx: `0.05` отображается как 5%. |
| `unit: bytes` | Объём памяти в байтах. | RSS процесса. |
| `unit: short` | Компактное числовое представление. | Соединения, ожидания пула и CPU в ядрах. |
| `min`, `max` | Границы шкалы отображения. | Нижняя граница `0`; для доли верхняя граница `1`. |

Эти параметры меняют отображение, а вычисления задаёт `expr`: выбор единицы не превращает счётчик в скорость и не меняет исходные значения. См. [стандартные настройки полей](https://grafana.com/docs/grafana/latest/visualizations/panels-visualizations/configure-standard-options/).

## Как вносить изменения

1. Сначала проверь наличие метрики и её labels по [контракту](<../../../../docs/observability/00. baseline-metrics.md>), затем проверь PromQL в Prometheus. Вместо `$__rate_interval` при ручной проверке можно поставить `1m`.
2. При добавлении панели назначь свободный `id`, а запросам — разные `refId` внутри этой панели. Проверь расположение по `gridPos`.
3. Согласуй `unit`, легенду и описание с результатом запроса. Для HTTP-перцентилей сохраняй разделение по маршруту и статусу; для SQL histogram сохраняй `le` при агрегации бакетов.
4. Запусти `go tool task test:monitoring` из корня репозитория. Интеграционный тест проверяет загрузку JSON через provisioning Grafana и получение реальной метрики PostgreSQL через источник данных dashboard. Отдельный тест проверяет результаты важных PostgreSQL-запросов на заданных рядах через `promtool`; при изменении этих запросов обнови соответствующие сценарии. Состав проверок описан в [README мониторинга](../../README.md#проверка). Отображение панелей проверяй в Grafana.

При работе через provisioning изменения из UI автоматически в JSON репозитория не записываются. Порядок подключения и проверки стенда описан в [README Grafana](../README.md).

Панели PostgreSQL используют `job="postgres"` и выбранный `datname`. Графики показывают ожидающие сессии, блокировки по режимам, сессии с транзакцией, возраст транзакций и прирост deadlock. Статусы HTTP exporter, подключения к БД и штатных коллекторов показаны отдельно. Каждый график фильтруется по успешности своего коллектора и HTTP-сбора; ошибки не заменяются нулями. Контракт и проверка — в [README PostgreSQL exporter](../../postgres-exporter/README.md).
