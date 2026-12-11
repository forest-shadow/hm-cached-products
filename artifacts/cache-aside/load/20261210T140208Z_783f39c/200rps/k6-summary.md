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

| Operation            | Samples | Avg  | p50  | p95  | p99  | Max   |
| -------------------- | ------- | ---- | ---- | ---- | ---- | ----- |
| All routes           | 24001   | 1.13 | 1.09 | 1.52 | 1.78 | 11.36 |
| /products/{id}       | 16801   | 1.12 | 1.08 | 1.51 | 1.77 | 6.40  |
| /products/{id}/stats | 7200    | 1.14 | 1.09 | 1.53 | 1.85 | 11.36 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-10T14:04:56.297Z |
| End of arrivals           | 2026-12-10T14:06:56.297Z |
| Last iteration completion | 2026-12-10T14:06:56.299Z |
| End of collection         | 2026-12-10T14:06:56.299Z |
| Drain (ms)                | 2.00                     |

PASS means the configured thresholds and workload checks passed. Latency limits apply only when configured as thresholds.
Latency includes sending, waiting, and receiving; connection setup is measured separately. N/A means unavailable data.
