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
| Successful changes               | 11333 |
| Version conflicts (409)          | 668   |
| Errors (GET or PUT)              | 0     |
| Timeouts (included in errors)    | 0     |
| Dropped iterations               | 0     |
| Clock regressions (observations) | 0     |
| Conflict fraction of PUT         | 0.06  |

## Throughput

| Metric                                   | Attempts/s |
| ---------------------------------------- | ---------- |
| Completed within arrival window          | 200.00     |
| Successful changes within arrival window | 188.87     |
| Successful changes including drain       | 188.87     |

## Latency (ms)

| Operation               | Samples | Avg   | p50   | p95   | p99   | Max   |
| ----------------------- | ------- | ----- | ----- | ----- | ----- | ----- |
| GET product             | 12001   | 1.22  | 1.05  | 1.61  | 6.32  | 20.07 |
| PUT success             | 11333   | 2.79  | 2.45  | 3.55  | 7.48  | 46.55 |
| PUT conflict            | 668     | 11.85 | 7.75  | 28.46 | 32.14 | 42.17 |
| GET → PUT, all outcomes | 12001   | 5.49  | 4.50  | 10.06 | 28.71 | 48.98 |
| GET → PUT, success      | 11333   | 4.89  | 4.45  | 6.16  | 16.36 | 48.98 |
| GET → PUT, conflict     | 668     | 15.65 | 15.67 | 30.54 | 34.55 | 44.30 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-05T20:41:25.154Z |
| End of arrivals           | 2026-12-05T20:42:25.154Z |
| Last iteration completion | 2026-12-05T20:42:25.158Z |
| End of collection         | 2026-12-05T20:42:25.158Z |
| Drain (ms)                | 4.00                     |

PASS validates the generated workload and response contracts, including expected conflicts. It does not confirm server monitoring or a performance advantage.
HTTP latency is sending + waiting + receiving; attempt latency uses k6 iteration_duration, including connection setup, validation and metric recording. N/A means no samples.
Strategy is a run label; configure and verify the API separately. Compare server metrics over the recorded UTC window.
