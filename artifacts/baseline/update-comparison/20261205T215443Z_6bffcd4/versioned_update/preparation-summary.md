# k6 update preparation: PASS

Strategy: versioned_update | Profile: single_product | Products: 1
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
| Successful changes               | 1954  |
| Version conflicts (409)          | 46    |
| Errors (GET or PUT)              | 0     |
| Timeouts (included in errors)    | 0     |
| Dropped iterations               | 0     |
| Clock regressions (observations) | 0     |
| Conflict fraction of PUT         | 0.02  |

## Throughput

| Metric                                   | Attempts/s |
| ---------------------------------------- | ---------- |
| Completed within arrival window          | 199.90     |
| Successful changes within arrival window | 195.30     |
| Successful changes including drain       | 195.40     |

## Latency (ms)

| Operation               | Samples | Avg   | p50  | p95   | p99   | Max   |
| ----------------------- | ------- | ----- | ---- | ----- | ----- | ----- |
| GET product             | 2000    | 1.13  | 1.03 | 1.52  | 2.31  | 16.56 |
| PUT success             | 1954    | 2.57  | 2.43 | 3.31  | 4.99  | 18.22 |
| PUT conflict            | 46      | 5.32  | 3.77 | 13.77 | 21.53 | 22.50 |
| GET → PUT, all outcomes | 2000    | 4.83  | 4.46 | 6.34  | 12.86 | 44.33 |
| GET → PUT, success      | 1954    | 4.67  | 4.44 | 6.01  | 8.99  | 21.85 |
| GET → PUT, conflict     | 46      | 11.45 | 8.34 | 26.09 | 41.14 | 44.33 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-05T21:56:06.989Z |
| End of arrivals           | 2026-12-05T21:56:16.989Z |
| Last iteration completion | 2026-12-05T21:56:16.989Z |
| End of collection         | 2026-12-05T21:56:16.989Z |
| Drain (ms)                | 0.00                     |

PASS validates the generated workload and response contracts, including expected conflicts. It does not confirm server monitoring or a performance advantage.
HTTP latency is sending + waiting + receiving; attempt latency uses k6 iteration_duration, including connection setup, validation and metric recording. N/A means no samples.
Strategy is a run label; configure and verify the API separately. Compare server metrics over the recorded UTC window.
