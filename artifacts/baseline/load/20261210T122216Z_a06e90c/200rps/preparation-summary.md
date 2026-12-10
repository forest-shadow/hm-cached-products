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

| Operation            | Samples | Avg  | p50  | p95  | p99  | Max   |
| -------------------- | ------- | ---- | ---- | ---- | ---- | ----- |
| All routes           | 2001    | 1.29 | 1.24 | 1.68 | 1.96 | 12.38 |
| /products/{id}       | 1401    | 1.25 | 1.20 | 1.64 | 1.85 | 12.38 |
| /products/{id}/stats | 600     | 1.36 | 1.33 | 1.78 | 2.01 | 2.61  |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-10T12:24:41.245Z |
| End of arrivals           | 2026-12-10T12:24:51.245Z |
| Last iteration completion | 2026-12-10T12:24:51.247Z |
| End of collection         | 2026-12-10T12:24:51.247Z |
| Drain (ms)                | 2.00                     |

PASS means the configured thresholds and workload checks passed. Latency limits apply only when configured as thresholds.
Latency includes sending, waiting, and receiving; connection setup is measured separately. N/A means unavailable data.
