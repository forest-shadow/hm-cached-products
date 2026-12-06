# k6 measurement: PASS

Profile: mixed | Duration: 2m | Offered RPS: 20.00 | VUs: 20
Request timeout: 5s | Graceful stop: 10s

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
| Started                         | 2401  |
| Completed                       | 2401  |
| Failed requests                 | 0     |
| Timeouts (included in failures) | 0     |
| Started without completion      | 0     |
| Dropped iterations              | 0     |

Started workload: product=1681, stats=720, hot=1921.

## Throughput

| Metric                                      | Requests/s |
| ------------------------------------------- | ---------- |
| Offered                                     | 20.00      |
| Completed within arrival window             | 20.00      |
| Successful within arrival window            | 20.00      |
| Completed over full window, including drain | 20.01      |

## Successful response latency (ms)

| Operation            | Samples | Avg  | p50  | p95  | p99  | Max  |
| -------------------- | ------- | ---- | ---- | ---- | ---- | ---- |
| All routes           | 2401    | 1.27 | 1.24 | 1.63 | 1.85 | 3.05 |
| /products/{id}       | 1681    | 1.24 | 1.20 | 1.58 | 1.75 | 2.16 |
| /products/{id}/stats | 720     | 1.35 | 1.33 | 1.70 | 1.92 | 3.05 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-06T12:54:04.363Z |
| End of arrivals           | 2026-12-06T12:56:04.363Z |
| Last iteration completion | 2026-12-06T12:56:04.365Z |
| End of collection         | 2026-12-06T12:56:04.365Z |
| Drain (ms)                | 2.00                     |

PASS means the configured thresholds and workload checks passed. Latency limits apply only when configured as thresholds.
Latency includes sending, waiting, and receiving; connection setup is measured separately. N/A means unavailable data.
