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
| Successful changes               | 11510 |
| Version conflicts (409)          | 491   |
| Errors (GET or PUT)              | 0     |
| Timeouts (included in errors)    | 0     |
| Dropped iterations               | 0     |
| Clock regressions (observations) | 0     |
| Conflict fraction of PUT         | 0.04  |

## Throughput

| Metric                                   | Attempts/s |
| ---------------------------------------- | ---------- |
| Completed within arrival window          | 199.98     |
| Successful changes within arrival window | 191.80     |
| Successful changes including drain       | 191.82     |

## Latency (ms)

| Operation               | Samples | Avg   | p50  | p95    | p99    | Max    |
| ----------------------- | ------- | ----- | ---- | ------ | ------ | ------ |
| GET product             | 12001   | 1.37  | 1.07 | 1.66   | 3.82   | 128.99 |
| PUT success             | 11510   | 2.66  | 2.41 | 3.54   | 5.93   | 159.65 |
| PUT conflict            | 491     | 18.33 | 4.18 | 80.79  | 179.43 | 195.81 |
| GET → PUT, all outcomes | 12001   | 5.72  | 4.47 | 7.14   | 31.40  | 222.11 |
| GET → PUT, success      | 11510   | 4.79  | 4.45 | 6.39   | 9.70   | 162.21 |
| GET → PUT, conflict     | 491     | 27.46 | 7.95 | 128.96 | 213.07 | 222.11 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-05T21:44:23.650Z |
| End of arrivals           | 2026-12-05T21:45:23.650Z |
| Last iteration completion | 2026-12-05T21:45:23.654Z |
| End of collection         | 2026-12-05T21:45:23.654Z |
| Drain (ms)                | 4.00                     |

PASS validates the generated workload and response contracts, including expected conflicts. It does not confirm server monitoring or a performance advantage.
HTTP latency is sending + waiting + receiving; attempt latency uses k6 iteration_duration, including connection setup, validation and metric recording. N/A means no samples.
Strategy is a run label; configure and verify the API separately. Compare server metrics over the recorded UTC window.
