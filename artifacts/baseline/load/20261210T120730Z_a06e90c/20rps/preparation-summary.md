# k6 preparation: PASS

Profile: mixed | Duration: 10s | Offered RPS: 20.00 | VUs: 20
Request timeout: 5s | Graceful stop: 10s

## Planned workload

One iteration sends one HTTP GET.

```text
Expected volume = Offered RPS × Duration
                = 20 requests/s × 10s (10 s)
                = 200 requests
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
| Scheduled (expected)            | 200   |
| Started                         | 201   |
| Completed                       | 201   |
| Failed requests                 | 0     |
| Timeouts (included in failures) | 0     |
| Started without completion      | 0     |
| Dropped iterations              | 0     |

Started workload: product=141, stats=60, hot=161.

## Throughput

| Metric                                      | Requests/s |
| ------------------------------------------- | ---------- |
| Offered                                     | 20.00      |
| Completed within arrival window             | 20.00      |
| Successful within arrival window            | 20.00      |
| Completed over full window, including drain | 20.09      |

## Successful response latency (ms)

| Operation            | Samples | Avg  | p50  | p95  | p99  | Max  |
| -------------------- | ------- | ---- | ---- | ---- | ---- | ---- |
| All routes           | 201     | 1.55 | 1.46 | 2.15 | 3.46 | 8.09 |
| /products/{id}       | 141     | 1.45 | 1.41 | 1.94 | 2.38 | 4.03 |
| /products/{id}/stats | 60      | 1.79 | 1.67 | 2.65 | 5.36 | 8.09 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-10T12:07:53.293Z |
| End of arrivals           | 2026-12-10T12:08:03.293Z |
| Last iteration completion | 2026-12-10T12:08:03.296Z |
| End of collection         | 2026-12-10T12:08:03.296Z |
| Drain (ms)                | 3.00                     |

PASS means the configured thresholds and workload checks passed. Latency limits apply only when configured as thresholds.
Latency includes sending, waiting, and receiving; connection setup is measured separately. N/A means unavailable data.
