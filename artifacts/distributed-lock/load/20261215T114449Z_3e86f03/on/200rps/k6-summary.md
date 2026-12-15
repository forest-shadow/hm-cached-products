# k6 measurement: PASS

Profile: mixed | Duration: 2m | Offered RPS: 200.00 | VUs: 40
Request timeout: 5s | Graceful stop: 10s

API targets (round-robin by global iteration): http://api:8080, http://api-2:8080, http://api-3:8080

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
| All routes           | 24001   | 1.14 | 1.10 | 1.52 | 1.78 | 5.92 |
| /products/{id}       | 16801   | 1.14 | 1.10 | 1.52 | 1.77 | 5.92 |
| /products/{id}/stats | 7200    | 1.15 | 1.11 | 1.53 | 1.82 | 4.77 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-15T11:52:51.336Z |
| End of arrivals           | 2026-12-15T11:54:51.336Z |
| Last iteration completion | 2026-12-15T11:54:51.339Z |
| End of collection         | 2026-12-15T11:54:51.339Z |
| Drain (ms)                | 3.00                     |

PASS means the configured thresholds and workload checks passed. Latency limits apply only when configured as thresholds.
Latency includes sending, waiting, and receiving; connection setup is measured separately. N/A means unavailable data.
