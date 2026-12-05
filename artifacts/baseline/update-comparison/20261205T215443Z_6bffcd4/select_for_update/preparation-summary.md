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
| Successful changes               | 1796  |
| Version conflicts (409)          | 204   |
| Errors (GET or PUT)              | 0     |
| Timeouts (included in errors)    | 0     |
| Dropped iterations               | 0     |
| Clock regressions (observations) | 0     |
| Conflict fraction of PUT         | 0.10  |

## Throughput

| Metric                                   | Attempts/s |
| ---------------------------------------- | ---------- |
| Completed within arrival window          | 200.00     |
| Successful changes within arrival window | 179.60     |
| Successful changes including drain       | 179.60     |

## Latency (ms)

| Operation               | Samples | Avg  | p50  | p95   | p99   | Max   |
| ----------------------- | ------- | ---- | ---- | ----- | ----- | ----- |
| GET product             | 2000    | 1.36 | 1.12 | 1.84  | 4.56  | 41.03 |
| PUT success             | 1796    | 3.29 | 2.90 | 4.83  | 9.28  | 51.55 |
| PUT conflict            | 204     | 4.75 | 2.68 | 15.46 | 35.26 | 46.98 |
| GET → PUT, all outcomes | 2000    | 5.99 | 5.06 | 9.48  | 23.35 | 55.59 |
| GET → PUT, success      | 1796    | 5.60 | 4.99 | 8.01  | 15.31 | 55.59 |
| GET → PUT, conflict     | 204     | 9.42 | 5.92 | 29.23 | 44.56 | 50.33 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-05T21:54:52.611Z |
| End of arrivals           | 2026-12-05T21:55:02.611Z |
| Last iteration completion | 2026-12-05T21:55:02.610Z |
| End of collection         | 2026-12-05T21:55:02.611Z |
| Drain (ms)                | 0.00                     |

PASS validates the generated workload and response contracts, including expected conflicts. It does not confirm server monitoring or a performance advantage.
HTTP latency is sending + waiting + receiving; attempt latency uses k6 iteration_duration, including connection setup, validation and metric recording. N/A means no samples.
Strategy is a run label; configure and verify the API separately. Compare server metrics over the recorded UTC window.
