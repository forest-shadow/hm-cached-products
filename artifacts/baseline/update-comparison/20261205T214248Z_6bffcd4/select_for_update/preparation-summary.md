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
| Successful changes               | 1853  |
| Version conflicts (409)          | 147   |
| Errors (GET or PUT)              | 0     |
| Timeouts (included in errors)    | 0     |
| Dropped iterations               | 0     |
| Clock regressions (observations) | 0     |
| Conflict fraction of PUT         | 0.07  |

## Throughput

| Metric                                   | Attempts/s |
| ---------------------------------------- | ---------- |
| Completed within arrival window          | 199.90     |
| Successful changes within arrival window | 185.20     |
| Successful changes including drain       | 185.30     |

## Latency (ms)

| Operation               | Samples | Avg  | p50  | p95   | p99   | Max   |
| ----------------------- | ------- | ---- | ---- | ----- | ----- | ----- |
| GET product             | 2000    | 1.26 | 1.07 | 1.71  | 3.70  | 27.49 |
| PUT success             | 1853    | 3.10 | 2.79 | 4.46  | 7.33  | 33.63 |
| PUT conflict            | 147     | 5.08 | 2.64 | 15.95 | 42.75 | 54.29 |
| GET → PUT, all outcomes | 2000    | 5.62 | 4.86 | 8.24  | 20.63 | 56.69 |
| GET → PUT, success      | 1853    | 5.31 | 4.82 | 7.54  | 11.39 | 36.12 |
| GET → PUT, conflict     | 147     | 9.54 | 5.89 | 29.56 | 55.05 | 56.69 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-05T21:42:57.737Z |
| End of arrivals           | 2026-12-05T21:43:07.737Z |
| Last iteration completion | 2026-12-05T21:43:07.737Z |
| End of collection         | 2026-12-05T21:43:07.737Z |
| Drain (ms)                | 0.00                     |

PASS validates the generated workload and response contracts, including expected conflicts. It does not confirm server monitoring or a performance advantage.
HTTP latency is sending + waiting + receiving; attempt latency uses k6 iteration_duration, including connection setup, validation and metric recording. N/A means no samples.
Strategy is a run label; configure and verify the API separately. Compare server metrics over the recorded UTC window.
