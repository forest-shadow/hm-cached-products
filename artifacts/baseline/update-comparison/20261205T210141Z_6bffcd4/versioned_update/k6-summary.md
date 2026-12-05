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
| Successful changes               | 11648 |
| Version conflicts (409)          | 353   |
| Errors (GET or PUT)              | 0     |
| Timeouts (included in errors)    | 0     |
| Dropped iterations               | 0     |
| Clock regressions (observations) | 0     |
| Conflict fraction of PUT         | 0.03  |

## Throughput

| Metric                                   | Attempts/s |
| ---------------------------------------- | ---------- |
| Completed within arrival window          | 199.98     |
| Successful changes within arrival window | 194.10     |
| Successful changes including drain       | 194.12     |

## Latency (ms)

| Operation               | Samples | Avg  | p50  | p95   | p99   | Max   |
| ----------------------- | ------- | ---- | ---- | ----- | ----- | ----- |
| GET product             | 12001   | 1.23 | 1.16 | 1.70  | 2.08  | 18.65 |
| PUT success             | 11648   | 2.92 | 2.78 | 3.84  | 5.27  | 31.23 |
| PUT conflict            | 353     | 3.96 | 2.93 | 11.10 | 20.65 | 27.80 |
| GET → PUT, all outcomes | 12001   | 5.27 | 5.01 | 6.85  | 10.25 | 34.10 |
| GET → PUT, success      | 11648   | 5.20 | 5.00 | 6.66  | 8.72  | 34.10 |
| GET → PUT, conflict     | 353     | 7.48 | 6.03 | 17.40 | 26.74 | 31.62 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-05T21:03:17.440Z |
| End of arrivals           | 2026-12-05T21:04:17.440Z |
| Last iteration completion | 2026-12-05T21:04:17.445Z |
| End of collection         | 2026-12-05T21:04:17.445Z |
| Drain (ms)                | 5.00                     |

PASS validates the generated workload and response contracts, including expected conflicts. It does not confirm server monitoring or a performance advantage.
HTTP latency is sending + waiting + receiving; attempt latency uses k6 iteration_duration, including connection setup, validation and metric recording. N/A means no samples.
Strategy is a run label; configure and verify the API separately. Compare server metrics over the recorded UTC window.
