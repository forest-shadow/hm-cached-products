# k6 update measurement: PASS

Strategy: select_for_update | Profile: single_product | Products: 1
Duration: 1m | Offered attempts/s: 200 | VUs: 100
Request timeout: 5s | Graceful stop: 15s

## Planned workload

One iteration reads a product and attempts one actual change with its version. No retries after 409.

Expected attempts = 200 attempts/s × 1m = 12000.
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
| Attempts started                 | 12001 |
| Attempts completed               | 12001 |
| Started without completion       | 0     |
| GET completed                    | 12001 |
| PUT completed                    | 12001 |
| Successful changes               | 11808 |
| Version conflicts (409)          | 193   |
| Errors (GET or PUT)              | 0     |
| Timeouts (included in errors)    | 0     |
| Dropped iterations               | 0     |
| Clock regressions (observations) | 0     |
| Conflict fraction of PUT         | 0.02  |

## Throughput

| Metric                                   | Attempts/s |
| ---------------------------------------- | ---------- |
| Completed within arrival window          | 199.98     |
| Successful changes within arrival window | 196.77     |
| Successful changes including drain       | 196.78     |

## Latency (ms)

| Operation               | Samples | Avg  | p50  | p95   | p99   | Max   |
| ----------------------- | ------- | ---- | ---- | ----- | ----- | ----- |
| GET product             | 12001   | 1.08 | 1.02 | 1.45  | 1.81  | 8.45  |
| PUT success             | 11808   | 2.85 | 2.73 | 3.62  | 4.64  | 13.29 |
| PUT conflict            | 193     | 2.93 | 2.35 | 5.75  | 12.73 | 15.42 |
| GET → PUT, all outcomes | 12001   | 4.90 | 4.71 | 6.12  | 8.59  | 33.76 |
| GET → PUT, success      | 11808   | 4.88 | 4.71 | 6.04  | 7.99  | 26.39 |
| GET → PUT, conflict     | 193     | 6.45 | 5.47 | 12.41 | 19.75 | 33.76 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-05T21:55:04.229Z |
| End of arrivals           | 2026-12-05T21:56:04.229Z |
| Last iteration completion | 2026-12-05T21:56:04.234Z |
| End of collection         | 2026-12-05T21:56:04.234Z |
| Drain (ms)                | 5.00                     |

PASS validates the generated workload and response contracts, including expected conflicts. It does not confirm server monitoring or a performance advantage.
HTTP latency is sending + waiting + receiving; attempt latency uses k6 iteration_duration, including connection setup, validation and metric recording. N/A means no samples.
Strategy is a run label; configure and verify the API separately. Compare server metrics over the recorded UTC window.
