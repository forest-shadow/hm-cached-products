# k6 measurement: PASS

Profile: mixed | Duration: 2m | Offered RPS: 200.00 | VUs: 40
Request timeout: 5s | Graceful stop: 10s

## Planned workload

One iteration sends one HTTP GET.

```text
Expected volume = Offered RPS × Duration
                = 200 requests/s × 2m (120 s)
                = 24000 requests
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
| Scheduled (expected)            | 24000 |
| Started                         | 24000 |
| Completed                       | 24000 |
| Failed requests                 | 0     |
| Timeouts (included in failures) | 0     |
| Started without completion      | 0     |
| Dropped iterations              | 0     |

Started workload: product=16800, stats=7200, hot=19200.

## Throughput

| Metric                                      | Requests/s |
| ------------------------------------------- | ---------- |
| Offered                                     | 200.00     |
| Completed within arrival window             | 200.00     |
| Successful within arrival window            | 200.00     |
| Completed over full window, including drain | 200.00     |

## Successful response latency (ms)

| Operation            | Samples | Avg  | p50  | p95  | p99  | Max   |
| -------------------- | ------- | ---- | ---- | ---- | ---- | ----- |
| All routes           | 24000   | 1.27 | 1.23 | 1.70 | 1.94 | 10.91 |
| /products/{id}       | 16800   | 1.24 | 1.20 | 1.64 | 1.88 | 10.91 |
| /products/{id}/stats | 7200    | 1.36 | 1.32 | 1.78 | 2.00 | 3.98  |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-10T12:15:16.204Z |
| End of arrivals           | 2026-12-10T12:17:16.204Z |
| Last iteration completion | 2026-12-10T12:17:16.202Z |
| End of collection         | 2026-12-10T12:17:16.204Z |
| Drain (ms)                | 0.00                     |

PASS means the configured thresholds and workload checks passed. Latency limits apply only when configured as thresholds.
Latency includes sending, waiting, and receiving; connection setup is measured separately. N/A means unavailable data.
