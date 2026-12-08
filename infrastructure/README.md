# Инфраструктура стенда

Здесь хранятся конфигурации вспомогательных сервисов и сценарии нагрузки для воспроизводимого запуска и измерения приложения. Состав сервисов, зависимости, порты и подключение файлов задаются в корневом [compose.yaml](../compose.yaml). Выбор инструментов и распределение ответственности закреплены в [стратегии тестирования](../docs/testing-strategy.md).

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
      shared/
        config.ts
        http.ts
        product-response.ts
        report.ts
        run-phases.sh
        open-grafana.sh
        export-prometheus.sh
        runtime-test.ts
      read/
        scenario.ts
        workload.ts
        summary.ts
        run.sh
        README.md
      update/
        scenario.ts
        workload.ts
        summary.ts
        run.sh
        README.md
      experiments/
        baseline-pilot.sh
        baseline-load.sh
        update-comparison.sh
        README.md
      tsconfig.json
      tsconfig.test.json
      package.json
      package-lock.json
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
| [`load-testing/k6/`](load-testing/k6/README.md) | Сценарии чтения и обновления, общие модули, команды запуска и проверки пригодности. |
| [`load-testing/k6/experiments/`](load-testing/k6/experiments/README.md) | Подготовка стенда, пилот, сессия baseline на 20 и 200 RPS и сравнение стратегий обновления. |

## Связь с приложением и результатами

API и PostgreSQL exporter публикуют метрики на `/metrics`, Prometheus собирает и хранит их, Grafana запрашивает данные у Prometheus и отображает графики. Код инструментирования находится в [internal/observability](../internal/observability/readme.md).

Compose монтирует конфигурации мониторинга и сценарии k6 из этой директории в контейнеры в режиме чтения. Данные PostgreSQL, Prometheus и Grafana сохраняются в именованных Docker volumes.

Результаты отдельных прогонов — отчёты, выгрузки метрик и логи — размещаются в [artifacts/](../artifacts/README.md). Обёртка k6 создаёт отдельный каталог прогона и раздельно сохраняет результаты подготовки и измерения; путь `/results` в контейнере соответствует `artifacts/` репозитория.

Контракты метрик: [API и PostgreSQL](../docs/observability/baseline-metrics.md), [кеш и Redis-клиент](../docs/observability/cache-metrics.md); методика нагрузочных измерений — в [baseline-and-cache-load-testing.md](<../docs/load-testing/baseline-and-cache-load-testing.md>), порядок подключения мониторинга — в [metrics_and_observability.md](../docs/metrics_and_observability.md).
