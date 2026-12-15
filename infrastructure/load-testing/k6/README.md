# Нагрузочные сценарии k6

| Сценарий | Назначение | Запуск |
| --- | --- | --- |
| [read](read/README.md) | Чтение карточек товаров и статистики; одна нагрузка для baseline и режимов кэширования API. | `bash infrastructure/load-testing/k6/read/run.sh artifacts/<stage>/load/<run-id>` |
| [update](update/README.md) | Обновление через GET → PUT с проверкой версии; стратегия заранее выбирается в API. | `UPDATE_STRATEGY=<strategy> bash infrastructure/load-testing/k6/update/run.sh artifacts/baseline/update-comparison/<run-id>` |

У каждого сценария свои `scenario.ts`, `workload.ts`, `summary.ts`, тесты и `run.sh`. Они описывают действия HTTP-клиента и запускаются против уже подготовленного API. Общие функции находятся непосредственно в `shared/`, инструменты TypeScript и npm — в корне этого каталога.

Организация конкретных экспериментов вынесена в [experiments/](experiments/README.md): `baseline-pilot.sh` готовит стенд и запускает пилот чтения, `baseline-load.sh` запускает сессию baseline на 20 и 200 RPS с отдельными результатами каждого уровня, `cache-aside-load.sh` выполняет повторы Cache-Aside без singleflight с теми же параметрами нагрузки, что и сохранённый baseline, `distributed-lock-load.sh` сравнивает аренду off/on на трёх API с общим сценарием чтения, `update-comparison.sh` переключает стратегии API и запускает обновления. Команды Taskfile: `go tool task load:pilot`, `go tool task load:baseline`, `go tool task load:cache-aside`, `go tool task load:distributed-lock` и `go tool task load:update`. Объединение перекрывающихся промахов проверяет [интеграционный Go-тест](../../../tests/integration/singleflight/README.md), входящий в `go tool task test:integration`. Режим приложения, инфраструктура и путь артефактов относятся к эксперименту; добавление кэша само по себе не требует копии сценария чтения.

Контролируемые проверки singleflight и межузловой аренды, границы их результатов, нагрузочное сравнение Distributed Lock и план сравнения локального singleflight описаны в [методике защиты от лавины запросов](../../../docs/load-testing/stampede-protection.md).

## Общие модули

| Файл | Назначение |
| --- | --- |
| [shared/config.ts](shared/config.ts) | Фазы, длительности, HTTP-тайм-ауты, число VU и границы ожидаемого объёма нагрузки. |
| [shared/http.ts](shared/http.ts) | Разбор JSON, проверка типа содержимого и распознавание HTTP-тайм-аутов. |
| [shared/product-response.ts](shared/product-response.ts) | Общий контракт ответа товара для чтения и обновления. |
| [shared/report.ts](shared/report.ts) | Типы summary k6, чтение счётчиков и временных границ, таблицы и вывод JSON/Markdown. |
| [shared/run-phases.sh](shared/run-phases.sh) | Запуск подготовки и измерения, сохранение логов, проверка exit code и пригодности отчёта. |
| [shared/wait-http.sh](shared/wait-http.sh) | Проверка HTTP-готовности сервисов с повторами; выводит только окончательную ошибку, если сервис не стал доступен. |
| [shared/open-grafana.sh](shared/open-grafana.sh) | Открытие dashboard на хосте для пилота и сравнения; `OPEN_GRAFANA=false` отключает браузер. |
| [shared/export-prometheus.sh](shared/export-prometheus.sh) | Выгрузка исходных samples Prometheus по окну k6; используется экспериментами и запускается отдельно для существующих отчётов. |
| [shared/runtime-test.ts](shared/runtime-test.ts) | Запуск k6 и чтение временных отчётов для тестов обоих сценариев на HTTP mock. |

Общие модули не импортируют код сценариев. Каждый `run.sh` выбирает свой TypeScript-сценарий, задаёт его параметры по умолчанию и вызывает `run_phases`. Общая функция получает путь сценария и дополнительные переменные окружения; переключателя `WORKLOAD` нет.

Подготовительная нагрузка и измерение выполняются отдельными процессами k6. Сохраняются JSON/Markdown-отчёты и логи обеих фаз; при непригодной подготовке измерение не запускается. Эта фаза подаёт HTTP-запросы для прогрева уже работающего API. Подготовкой инфраструктуры управляют скрипты экспериментов; API и мониторинг работают отдельно от генератора. После успешного измерения каждый эксперимент вызывает общий экспортёр Prometheus. Настройки нагрузки описаны в README сценариев, подготовка стенда и [выгрузка метрик](experiments/README.md#выгрузка-prometheus) — в README экспериментов.

Выбор инструментов закреплён в [стратегии тестирования](../../../docs/testing-strategy.md), серверные показатели — в контрактах [API и PostgreSQL](../../../docs/observability/baseline-metrics.md) и [кеша и Redis-клиента](../../../docs/observability/cache-metrics.md). Разбор модели k6 — в статье [«Как работает k6»](../../../docs/articles/k6-load-test-execution.md).

## Проверка реализации

Установить инструменты и проверить типы всех модулей и тестов:

```bash
npm --prefix infrastructure/load-testing/k6 ci
npm --prefix infrastructure/load-testing/k6 run typecheck
```

`typescript`, `@types/k6` и `@types/node` — зависимости разработки: они нужны для проверки кода и подсказок IDE. `strict` включает строгую проверку, `noEmit` запрещает генерацию файлов. `import type` обозначает импорты, которые используются только при проверке типов и исчезают при исполнении.

Команда `typecheck` проверяет два окружения последовательно: `tsconfig.json` описывает рабочие модули k6, а `tsconfig.test.json` — тесты Node.js и импортируемые ими чистые модули. Глобальные объекты Node.js не становятся доступными в типах нагрузочного сценария.

Проверить чистые функции конфигурации, правил обоих сценариев, контрактов ответа и отчётов, а также оркестрацию Distributed Lock с подставными командами без доступа к Docker/БД. Проверка оркестрации находится отдельно в [tests/experiments/distributed-lock-load.test.ts](tests/experiments/distributed-lock-load.test.ts):

```bash
npm --prefix infrastructure/load-testing/k6 test
```

Все тесты написаны на TypeScript и используют встроенный test runner Node.js с флагом `--experimental-strip-types`. Node удаляет аннотации типов; проверку типов выполняет предыдущая команда `typecheck`. Внешний test runner или сборщик не нужен.

Для проверки настоящего k6 нужен установленный бинарник и возможность открыть временный порт на `127.0.0.1`:

```bash
K6_BINARY="$(command -v k6)" npm --prefix infrastructure/load-testing/k6 run test:smoke
```

Без `K6_BINARY` runtime-тест явно пропускается. Mock проверяет профили обоих сценариев, распределение чтения по трём адресам, обе фазы, конфликты версий без повторов, неправильный JSON-контракт при HTTP 200, HTTP 500, тайм-ауты, завершение последних запросов и нехватку VU. Он не использует БД или API проекта, удаляет временные отчёты и не измеряет производительность приложения.

Механизм записи JSON реализован через стандартный [`handleSummary()`](https://grafana.com/docs/k6/latest/results-output/end-of-test/custom-summary/); `--summary-export` не нужен. Комментарии в коде объясняют фазы, правила нагрузки, тайм-ауты и пользовательские метрики; численные результаты эксперимента хранятся отдельно от сценария.
