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
| Successful changes               | 11724 |
| Version conflicts (409)          | 277   |
| Errors (GET or PUT)              | 0     |
| Timeouts (included in errors)    | 0     |
| Dropped iterations               | 0     |
| Clock regressions (observations) | 0     |
| Conflict fraction of PUT         | 0.02  |

## Throughput

| Metric                                   | Attempts/s |
| ---------------------------------------- | ---------- |
| Completed within arrival window          | 199.98     |
| Successful changes within arrival window | 195.38     |
| Successful changes including drain       | 195.39     |

## Latency (ms)

| Operation               | Samples | Avg   | p50  | p95   | p99   | Max   |
| ----------------------- | ------- | ----- | ---- | ----- | ----- | ----- |
| GET product             | 12001   | 1.13  | 1.05 | 1.47  | 1.90  | 19.60 |
| PUT success             | 11724   | 2.54  | 2.37 | 3.16  | 4.34  | 82.65 |
| PUT conflict            | 277     | 10.59 | 4.89 | 45.48 | 70.13 | 77.69 |
| GET → PUT, all outcomes | 12001   | 4.84  | 4.41 | 5.92  | 14.38 | 84.90 |
| GET → PUT, success      | 11724   | 4.61  | 4.40 | 5.62  | 8.01  | 84.90 |
| GET → PUT, conflict     | 277     | 14.89 | 8.49 | 51.93 | 72.33 | 80.16 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-05T21:56:18.447Z |
| End of arrivals           | 2026-12-05T21:57:18.447Z |
| Last iteration completion | 2026-12-05T21:57:18.451Z |
| End of collection         | 2026-12-05T21:57:18.451Z |
| Drain (ms)                | 4.00                     |

PASS validates the generated workload and response contracts, including expected conflicts. It does not confirm server monitoring or a performance advantage.
HTTP latency is sending + waiting + receiving; attempt latency uses k6 iteration_duration, including connection setup, validation and metric recording. N/A means no samples.
Strategy is a run label; configure and verify the API separately. Compare server metrics over the recorded UTC window.
