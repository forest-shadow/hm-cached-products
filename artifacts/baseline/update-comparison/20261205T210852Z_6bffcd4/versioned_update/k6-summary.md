# k6 update measurement: PASS

Strategy: versioned_update | Profile: single_product | Products: 1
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
| Successful changes               | 11099 |
| Version conflicts (409)          | 902   |
| Errors (GET or PUT)              | 0     |
| Timeouts (included in errors)    | 0     |
| Dropped iterations               | 0     |
| Clock regressions (observations) | 0     |
| Conflict fraction of PUT         | 0.08  |

## Throughput

| Metric                                   | Attempts/s |
| ---------------------------------------- | ---------- |
| Completed within arrival window          | 200.00     |
| Successful changes within arrival window | 184.97     |
| Successful changes including drain       | 184.96     |

## Latency (ms)

| Operation               | Samples | Avg   | p50   | p95    | p99    | Max    |
| ----------------------- | ------- | ----- | ----- | ------ | ------ | ------ |
| GET product             | 12001   | 1.57  | 1.18  | 1.80   | 12.57  | 113.33 |
| PUT success             | 11099   | 3.11  | 2.73  | 3.85   | 10.31  | 218.89 |
| PUT conflict            | 902     | 19.12 | 8.42  | 44.43  | 184.66 | 214.84 |
| GET → PUT, all outcomes | 12001   | 6.98  | 5.04  | 16.29  | 36.80  | 221.27 |
| GET → PUT, success      | 11099   | 5.47  | 4.98  | 6.74   | 19.82  | 221.27 |
| GET → PUT, conflict     | 902     | 25.59 | 16.61 | 113.93 | 191.93 | 217.14 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-05T21:10:28.339Z |
| End of arrivals           | 2026-12-05T21:11:28.339Z |
| Last iteration completion | 2026-12-05T21:11:28.346Z |
| End of collection         | 2026-12-05T21:11:28.346Z |
| Drain (ms)                | 7.00                     |

PASS validates the generated workload and response contracts, including expected conflicts. It does not confirm server monitoring or a performance advantage.
HTTP latency is sending + waiting + receiving; attempt latency uses k6 iteration_duration, including connection setup, validation and metric recording. N/A means no samples.
Strategy is a run label; configure and verify the API separately. Compare server metrics over the recorded UTC window.
