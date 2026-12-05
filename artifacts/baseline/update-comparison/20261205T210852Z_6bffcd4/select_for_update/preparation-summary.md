# k6 update preparation: PASS

Strategy: select_for_update | Profile: single_product | Products: 1
Duration: 10s | Offered attempts/s: 200 | VUs: 100
Request timeout: 5s | Graceful stop: 15s

## Planned workload

One iteration reads a product and attempts one actual change with its version. No retries after 409.

Expected attempts = 200 attempts/s × 10s = 2000.
With valid reads, HTTP requests/s is twice the attempted updates/s. Setup and teardown are excluded from custom traffic and latency metrics.

## Run checks

| Check                       | Result |
| --------------------------- | ------ |
| thresholds_passed           | PASS   |
| volume_matches              | PASS   |
| all_started_completed       | PASS   |
| outcomes_match              | PASS   |
| no_errors                   | PASS   |
| clock_stable                | PASS   |
| successful_changes_recorded | PASS   |
| profile_matches             | PASS   |
| window_recorded             | PASS   |

## Traffic

| Metric                           | Count |
| -------------------------------- | ----- |
| Attempts started                 | 2000  |
| Attempts completed               | 2000  |
| Started without completion       | 0     |
| GET completed                    | 2000  |
| PUT completed                    | 2000  |
| Successful changes               | 1626  |
| Version conflicts (409)          | 374   |
| Errors (GET or PUT)              | 0     |
| Timeouts (included in errors)    | 0     |
| Dropped iterations               | 0     |
| Clock regressions (observations) | 0     |
| Conflict fraction of PUT         | 0.19  |

## Throughput

| Metric                                   | Attempts/s |
| ---------------------------------------- | ---------- |
| Completed within arrival window          | 200.00     |
| Successful changes within arrival window | 162.60     |
| Successful changes including drain       | 162.60     |

## Latency (ms)

| Operation               | Samples | Avg   | p50  | p95    | p99    | Max    |
| ----------------------- | ------- | ----- | ---- | ------ | ------ | ------ |
| GET product             | 2000    | 2.32  | 1.31 | 2.72   | 27.61  | 120.65 |
| PUT success             | 1626    | 3.82  | 3.33 | 5.57   | 13.48  | 59.73  |
| PUT conflict            | 374     | 22.04 | 2.96 | 107.32 | 161.89 | 224.00 |
| GET → PUT, all outcomes | 2000    | 10.99 | 5.80 | 34.07  | 131.72 | 302.84 |
| GET → PUT, success      | 1626    | 6.40  | 5.74 | 8.74   | 21.39  | 77.96  |
| GET → PUT, conflict     | 374     | 30.92 | 6.34 | 135.98 | 224.36 | 302.84 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-05T21:09:02.120Z |
| End of arrivals           | 2026-12-05T21:09:12.120Z |
| Last iteration completion | 2026-12-05T21:09:12.120Z |
| End of collection         | 2026-12-05T21:09:12.120Z |
| Drain (ms)                | 0.00                     |

PASS validates the generated workload and response contracts, including expected conflicts. It does not confirm server monitoring or a performance advantage.
HTTP latency is sending + waiting + receiving; attempt latency uses k6 iteration_duration, including connection setup, validation and metric recording. N/A means no samples.
Strategy is a run label; configure and verify the API separately. Compare server metrics over the recorded UTC window.
