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
| Started                         | 24001 |
| Completed                       | 24001 |
| Failed requests                 | 0     |
| Timeouts (included in failures) | 0     |
| Started without completion      | 0     |
| Dropped iterations              | 0     |

Started workload: product=16801, stats=7200, hot=19201.

## Throughput

| Metric                                      | Requests/s |
| ------------------------------------------- | ---------- |
| Offered                                     | 200.00     |
| Completed within arrival window             | 200.00     |
| Successful within arrival window            | 200.00     |
| Completed over full window, including drain | 200.00     |

## Successful response latency (ms)

| Operation            | Samples | Avg  | p50  | p95  | p99  | Max  |
| -------------------- | ------- | ---- | ---- | ---- | ---- | ---- |
| All routes           | 24001   | 1.28 | 1.24 | 1.70 | 1.94 | 5.73 |
| /products/{id}       | 16801   | 1.24 | 1.20 | 1.65 | 1.87 | 5.62 |
| /products/{id}/stats | 7200    | 1.35 | 1.31 | 1.78 | 2.00 | 5.73 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-10T12:24:52.585Z |
| End of arrivals           | 2026-12-10T12:26:52.585Z |
| Last iteration completion | 2026-12-10T12:26:52.588Z |
| End of collection         | 2026-12-10T12:26:52.588Z |
| Drain (ms)                | 3.00                     |

PASS means the configured thresholds and workload checks passed. Latency limits apply only when configured as thresholds.
Latency includes sending, waiting, and receiving; connection setup is measured separately. N/A means unavailable data.
