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
| All routes           | 201     | 1.31 | 1.24 | 1.73 | 2.20 | 3.81 |
| /products/{id}       | 141     | 1.26 | 1.22 | 1.65 | 1.97 | 2.72 |
| /products/{id}/stats | 60      | 1.42 | 1.33 | 1.89 | 2.86 | 3.81 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-10T12:12:40.691Z |
| End of arrivals           | 2026-12-10T12:12:50.691Z |
| Last iteration completion | 2026-12-10T12:12:50.694Z |
| End of collection         | 2026-12-10T12:12:50.694Z |
| Drain (ms)                | 3.00                     |

PASS means the configured thresholds and workload checks passed. Latency limits apply only when configured as thresholds.
Latency includes sending, waiting, and receiving; connection setup is measured separately. N/A means unavailable data.
