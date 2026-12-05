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
| Successful changes               | 11030 |
| Version conflicts (409)          | 971   |
| Errors (GET or PUT)              | 0     |
| Timeouts (included in errors)    | 0     |
| Dropped iterations               | 0     |
| Clock regressions (observations) | 0     |
| Conflict fraction of PUT         | 0.08  |

## Throughput

| Metric                                   | Attempts/s |
| ---------------------------------------- | ---------- |
| Completed within arrival window          | 199.98     |
| Successful changes within arrival window | 183.80     |
| Successful changes including drain       | 183.82     |

## Latency (ms)

| Operation               | Samples | Avg   | p50  | p95    | p99    | Max    |
| ----------------------- | ------- | ----- | ---- | ------ | ------ | ------ |
| GET product             | 12001   | 1.48  | 1.10 | 1.72   | 10.55  | 118.84 |
| PUT success             | 11030   | 3.26  | 2.90 | 4.43   | 8.31   | 223.48 |
| PUT conflict            | 971     | 14.24 | 2.97 | 35.94  | 188.61 | 218.44 |
| GET → PUT, all outcomes | 12001   | 6.64  | 4.99 | 9.22   | 33.18  | 225.49 |
| GET → PUT, success      | 11030   | 5.44  | 4.96 | 7.25   | 13.60  | 225.49 |
| GET → PUT, conflict     | 971     | 20.32 | 6.31 | 120.38 | 196.08 | 220.96 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-05T20:40:09.768Z |
| End of arrivals           | 2026-12-05T20:41:09.768Z |
| Last iteration completion | 2026-12-05T20:41:09.772Z |
| End of collection         | 2026-12-05T20:41:09.772Z |
| Drain (ms)                | 4.00                     |

PASS validates the generated workload and response contracts, including expected conflicts. It does not confirm server monitoring or a performance advantage.
HTTP latency is sending + waiting + receiving; attempt latency uses k6 iteration_duration, including connection setup, validation and metric recording. N/A means no samples.
Strategy is a run label; configure and verify the API separately. Compare server metrics over the recorded UTC window.
