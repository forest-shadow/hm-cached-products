# k6 measurement: PASS

Profile: mixed | Duration: 2m | Offered RPS: 20.00 | VUs: 20
Request timeout: 5s | Graceful stop: 10s

API targets (round-robin by global iteration): http://api:8080, http://api-2:8080, http://api-3:8080

## Planned workload

One iteration sends one HTTP GET.

```text
Expected volume = Offered RPS × Duration
                = 20 requests/s × 2m (120 s)
                = 2400 requests
```

This is the scheduled volume; actual starts and completions are listed under Traffic.

## Run checks

| Check                             | Result |
| --------------------------------- | ------ |
| k6 thresholds                     | PASS   |
| Scheduled request volume          | PASS   |
| All started requests completed    | PASS   |
| Route and popularity distribution | PASS   |
| Measurement timestamps            | PASS   |

## Traffic

| Metric                          | Count |
| ------------------------------- | ----- |
| Scheduled (expected)            | 2400  |
| Started                         | 2400  |
| Completed                       | 2400  |
| Failed requests                 | 0     |
| Timeouts (included in failures) | 0     |
| Started without completion      | 0     |
| Dropped iterations              | 0     |

Started workload: product=1680, stats=720, hot=1920.

## Throughput

| Metric                                      | Requests/s |
| ------------------------------------------- | ---------- |
| Offered                                     | 20.00      |
| Completed within arrival window             | 20.00      |
| Successful within arrival window            | 20.00      |
| Completed over full window, including drain | 20.00      |

## Successful response latency (ms)

| Operation            | Samples | Avg  | p50  | p95  | p99  | Max  |
| -------------------- | ------- | ---- | ---- | ---- | ---- | ---- |
| All routes           | 2400    | 1.21 | 1.13 | 1.55 | 3.83 | 4.82 |
| /products/{id}       | 1680    | 1.19 | 1.13 | 1.52 | 3.54 | 4.82 |
| /products/{id}/stats | 720     | 1.24 | 1.13 | 1.61 | 4.04 | 4.54 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-15T11:50:27.997Z |
| End of arrivals           | 2026-12-15T11:52:27.997Z |
| Last iteration completion | 2026-12-15T11:52:27.950Z |
| End of collection         | 2026-12-15T11:52:27.997Z |
| Drain (ms)                | 0.00                     |

PASS means the configured thresholds and workload checks passed. Latency limits apply only when configured as thresholds.
Latency includes sending, waiting, and receiving; connection setup is measured separately. N/A means unavailable data.
