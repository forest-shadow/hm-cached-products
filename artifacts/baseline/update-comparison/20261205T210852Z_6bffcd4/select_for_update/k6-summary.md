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
| Attempts started                 | 12000 |
| Attempts completed               | 12000 |
| Started without completion       | 0     |
| GET completed                    | 12000 |
| PUT completed                    | 12000 |
| Successful changes               | 10943 |
| Version conflicts (409)          | 1057  |
| Errors (GET or PUT)              | 0     |
| Timeouts (included in errors)    | 0     |
| Dropped iterations               | 0     |
| Clock regressions (observations) | 0     |
| Conflict fraction of PUT         | 0.09  |

## Throughput

| Metric                                   | Attempts/s |
| ---------------------------------------- | ---------- |
| Completed within arrival window          | 200.00     |
| Successful changes within arrival window | 182.38     |
| Successful changes including drain       | 182.38     |

## Latency (ms)

| Operation               | Samples | Avg   | p50  | p95   | p99   | Max    |
| ----------------------- | ------- | ----- | ---- | ----- | ----- | ------ |
| GET product             | 12000   | 1.36  | 1.19 | 1.75  | 6.80  | 25.94  |
| PUT success             | 10943   | 3.46  | 3.12 | 4.43  | 8.91  | 117.27 |
| PUT conflict            | 1057    | 9.13  | 2.80 | 29.89 | 74.78 | 112.94 |
| GET → PUT, all outcomes | 12000   | 6.42  | 5.40 | 9.27  | 30.34 | 119.27 |
| GET → PUT, success      | 10943   | 5.79  | 5.38 | 7.27  | 14.68 | 119.27 |
| GET → PUT, conflict     | 1057    | 12.91 | 6.05 | 34.83 | 78.86 | 115.12 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-05T21:09:13.647Z |
| End of arrivals           | 2026-12-05T21:10:13.647Z |
| Last iteration completion | 2026-12-05T21:10:13.646Z |
| End of collection         | 2026-12-05T21:10:13.647Z |
| Drain (ms)                | 0.00                     |

PASS validates the generated workload and response contracts, including expected conflicts. It does not confirm server monitoring or a performance advantage.
HTTP latency is sending + waiting + receiving; attempt latency uses k6 iteration_duration, including connection setup, validation and metric recording. N/A means no samples.
Strategy is a run label; configure and verify the API separately. Compare server metrics over the recorded UTC window.
