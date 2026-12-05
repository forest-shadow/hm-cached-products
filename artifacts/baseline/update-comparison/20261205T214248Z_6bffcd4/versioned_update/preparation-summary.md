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
| Successful changes               | 1813  |
| Version conflicts (409)          | 187   |
| Errors (GET or PUT)              | 0     |
| Timeouts (included in errors)    | 0     |
| Dropped iterations               | 0     |
| Clock regressions (observations) | 0     |
| Conflict fraction of PUT         | 0.09  |

## Throughput

| Metric                                   | Attempts/s |
| ---------------------------------------- | ---------- |
| Completed within arrival window          | 199.90     |
| Successful changes within arrival window | 181.20     |
| Successful changes including drain       | 181.30     |

## Latency (ms)

| Operation               | Samples | Avg   | p50   | p95    | p99    | Max    |
| ----------------------- | ------- | ----- | ----- | ------ | ------ | ------ |
| GET product             | 2000    | 2.25  | 1.11  | 2.24   | 42.86  | 93.35  |
| PUT success             | 1813    | 2.97  | 2.54  | 4.01   | 12.08  | 69.56  |
| PUT conflict            | 187     | 21.71 | 10.11 | 75.24  | 105.80 | 135.71 |
| GET → PUT, all outcomes | 2000    | 8.22  | 4.73  | 19.29  | 96.33  | 156.83 |
| GET → PUT, success      | 1813    | 5.30  | 4.64  | 7.37   | 16.99  | 95.13  |
| GET → PUT, conflict     | 187     | 36.58 | 15.01 | 121.53 | 145.01 | 156.83 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-05T21:44:12.177Z |
| End of arrivals           | 2026-12-05T21:44:22.177Z |
| Last iteration completion | 2026-12-05T21:44:22.177Z |
| End of collection         | 2026-12-05T21:44:22.177Z |
| Drain (ms)                | 0.00                     |

PASS validates the generated workload and response contracts, including expected conflicts. It does not confirm server monitoring or a performance advantage.
HTTP latency is sending + waiting + receiving; attempt latency uses k6 iteration_duration, including connection setup, validation and metric recording. N/A means no samples.
Strategy is a run label; configure and verify the API separately. Compare server metrics over the recorded UTC window.
