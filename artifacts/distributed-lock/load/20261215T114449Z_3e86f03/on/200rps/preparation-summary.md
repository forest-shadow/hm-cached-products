# k6 preparation: PASS

Profile: mixed | Duration: 10s | Offered RPS: 200.00 | VUs: 40
Request timeout: 5s | Graceful stop: 10s

API targets (round-robin by global iteration): http://api:8080, http://api-2:8080, http://api-3:8080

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
| Started                         | 2000  |
| Completed                       | 2000  |
| Failed requests                 | 0     |
| Timeouts (included in failures) | 0     |
| Started without completion      | 0     |
| Dropped iterations              | 0     |

Started workload: product=1400, stats=600, hot=1600.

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
| All routes           | 2000    | 1.15 | 1.09 | 1.51 | 2.34 | 12.30 |
| /products/{id}       | 1400    | 1.15 | 1.09 | 1.51 | 1.99 | 12.30 |
| /products/{id}/stats | 600     | 1.15 | 1.10 | 1.53 | 3.19 | 4.00  |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-15T11:52:39.921Z |
| End of arrivals           | 2026-12-15T11:52:49.921Z |
| Last iteration completion | 2026-12-15T11:52:49.918Z |
| End of collection         | 2026-12-15T11:52:49.921Z |
| Drain (ms)                | 0.00                     |

PASS means the configured thresholds and workload checks passed. Latency limits apply only when configured as thresholds.
Latency includes sending, waiting, and receiving; connection setup is measured separately. N/A means unavailable data.
