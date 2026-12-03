# Инфраструктура стенда

Здесь хранятся конфигурации вспомогательных сервисов для воспроизводимого запуска и наблюдения за приложением. Сценарии нагрузочного тестирования добавляются на следующем этапе. Состав сервисов, зависимости, порты и подключение файлов задаются в корневом [compose.yaml](../compose.yaml).

## Планируемая структура

Каталоги и файлы добавляются по мере настройки стенда. Дерево ниже описывает целевую структуру.

```text
infrastructure/
  README.md
  monitoring/
    README.md
    smoke_integration_test.go
    promql_test.go
    testdata/
      postgres-promql.test.json
    postgres-exporter/
      setup.sql
    prometheus/
      prometheus.yml
    grafana/
      provisioning/
        datasources/
          prometheus.yml
        dashboards/
          dashboards.yml
      dashboards/
        product-service.json
  load-testing/
    k6/
      baseline.js
      workload.js
      run.sh
      README.md
```

| Путь | Назначение |
| --- | --- |
| `monitoring/` | Общие проверки exporter, источника данных Grafana и результатов PromQL; запуск описан в [README мониторинга](monitoring/README.md). |
| `monitoring/postgres-exporter/` | Штатный сбор блокировок и транзакций, настройка роли мониторинга. |
| `monitoring/prometheus/` | Настройки сбора метрик: адреса targets, путь `/metrics`, интервалы и тайм-ауты опроса. |
| `monitoring/grafana/provisioning/datasources/` | Автоматическое подключение источников данных Grafana, прежде всего Prometheus. |
| `monitoring/grafana/provisioning/dashboards/` | Настройки загрузки dashboard из файлов. |
| `monitoring/grafana/dashboards/` | JSON-описания dashboard Product Service для HTTP, SQL, пула соединений и ресурсов процесса сервиса. |
| `load-testing/k6/` | Планируемые сценарии нагрузки, команды запуска, проверки ответов и критерии пригодности прогона; следующая итерация. |

## Связь с приложением и результатами

API и PostgreSQL exporter публикуют метрики на `/metrics`, Prometheus собирает и хранит их, Grafana запрашивает данные у Prometheus и отображает графики. Код инструментирования находится в [internal/observability](../internal/observability/readme.md).

Compose монтирует конфигурации мониторинга из этой директории в контейнеры в режиме чтения. Данные PostgreSQL, Prometheus и Grafana сохраняются в именованных Docker volumes.

Результаты отдельных прогонов — отчёты, выгрузки метрик и логи — размещаются в [artifacts/](../artifacts/README.md). При реализации генератора предусматриваем отдельные каталоги прогонов и раздельное сохранение результатов подготовки и измерения.

Контракт метрик описан в [baseline-metrics.md](<../docs/observability/00. baseline-metrics.md>), методика нагрузочных измерений — в [02. baseline-and-cache-load-testing.md](<../docs/observability/02. baseline-and-cache-load-testing.md>), порядок подключения мониторинга — в [metrics_and_observability.md](../docs/metrics_and_observability.md).
