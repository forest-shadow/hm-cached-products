# Дополнения Compose

Корневой [compose.yaml](../../compose.yaml) задаёт обычный стенд с одним API. Здесь находятся дополнения топологии для отдельных экспериментов; базовый файл всегда передаётся первым.

[distributed-lock.yaml](distributed-lock.yaml) добавляет `api-2` и `api-3` через `extends` с явной ссылкой `file: compose.yaml` на корневой `api`, задаёт общий образ трёх API и отдельные loopback-порты 18080/18081/18082. Prometheus получает [список трёх API](../monitoring/prometheus/targets/distributed-lock.yml) вместо стандартного списка одного API. Основная конфигурация мониторинга, PostgreSQL, Redis, Grafana и volumes переиспользуются.

Проверка объединённой конфигурации из корня проекта:

```bash
docker compose -f compose.yaml -f infrastructure/compose/distributed-lock.yaml config --quiet
```

Нужен Compose с поддержкой `!override` для замены опубликованных портов (2.24.4 или новее). Запуск нагрузки, выбор режимов, готовность сервисов и возврат Prometheus к списку одного API выполняет [эксперимент Distributed Lock](../load-testing/k6/experiments/README.md#сравнение-distributed-lock-на-трёх-api):

```bash
go tool task load:distributed-lock
```

По умолчанию браузер с Grafana открывается, как в остальных load-задачах. `OPEN_GRAFANA=false` отключает только автоматическое открытие браузера; мониторинг продолжает работать.
