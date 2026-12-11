# k6 preparation: PASS

Profile: mixed | Duration: 10s | Offered RPS: 200.00 | VUs: 40
Request timeout: 5s | Graceful stop: 10s

## Planned workload

One iteration sends one HTTP GET.

```text
Expected volume = Offered RPS × Duration
                = 200 requests/s × 10s (10 s)
                = 2000 requests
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
| Scheduled (expected)            | 2000  |
| Started                         | 2001  |
| Completed                       | 2001  |
| Failed requests                 | 0     |
| Timeouts (included in failures) | 0     |
| Started without completion      | 0     |
| Dropped iterations              | 0     |

Started workload: product=1401, stats=600, hot=1601.

## Throughput

| Metric                                      | Requests/s |
| ------------------------------------------- | ---------- |
| Offered                                     | 200.00     |
| Completed within arrival window             | 200.00     |
| Successful within arrival window            | 200.00     |
| Completed over full window, including drain | 200.06     |

## Successful response latency (ms)

| Operation            | Samples | Avg  | p50  | p95  | p99  | Max  |
| -------------------- | ------- | ---- | ---- | ---- | ---- | ---- |
| All routes           | 2001    | 1.14 | 1.09 | 1.54 | 1.84 | 4.64 |
| /products/{id}       | 1401    | 1.14 | 1.09 | 1.53 | 1.78 | 4.64 |
| /products/{id}/stats | 600     | 1.15 | 1.09 | 1.55 | 1.92 | 3.33 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-10T14:19:10.585Z |
| End of arrivals           | 2026-12-10T14:19:20.585Z |
| Last iteration completion | 2026-12-10T14:19:20.587Z |
| End of collection         | 2026-12-10T14:19:20.587Z |
| Drain (ms)                | 2.00                     |

PASS means the configured thresholds and workload checks passed. Latency limits apply only when configured as thresholds.
Latency includes sending, waiting, and receiving; connection setup is measured separately. N/A means unavailable data.
