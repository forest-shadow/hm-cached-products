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
| Attempts started                 | 2001  |
| Attempts completed               | 2001  |
| Started without completion       | 0     |
| GET completed                    | 2001  |
| PUT completed                    | 2001  |
| Successful changes               | 1817  |
| Version conflicts (409)          | 184   |
| Errors (GET or PUT)              | 0     |
| Timeouts (included in errors)    | 0     |
| Dropped iterations               | 0     |
| Clock regressions (observations) | 0     |
| Conflict fraction of PUT         | 0.09  |

## Throughput

| Metric                                   | Attempts/s |
| ---------------------------------------- | ---------- |
| Completed within arrival window          | 199.90     |
| Successful changes within arrival window | 181.50     |
| Successful changes including drain       | 181.61     |

## Latency (ms)

| Operation               | Samples | Avg   | p50   | p95   | p99   | Max   |
| ----------------------- | ------- | ----- | ----- | ----- | ----- | ----- |
| GET product             | 2001    | 1.44  | 1.14  | 1.80  | 12.70 | 19.24 |
| PUT success             | 1817    | 3.27  | 2.83  | 4.15  | 16.28 | 42.34 |
| PUT conflict            | 184     | 10.93 | 6.04  | 30.55 | 33.65 | 37.66 |
| GET → PUT, all outcomes | 2001    | 6.58  | 5.12  | 17.99 | 31.89 | 44.32 |
| GET → PUT, success      | 1817    | 5.65  | 5.05  | 7.32  | 21.74 | 44.32 |
| GET → PUT, conflict     | 184     | 15.75 | 14.47 | 32.92 | 35.74 | 40.07 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-05T21:03:05.793Z |
| End of arrivals           | 2026-12-05T21:03:15.793Z |
| Last iteration completion | 2026-12-05T21:03:15.798Z |
| End of collection         | 2026-12-05T21:03:15.798Z |
| Drain (ms)                | 5.00                     |

PASS validates the generated workload and response contracts, including expected conflicts. It does not confirm server monitoring or a performance advantage.
HTTP latency is sending + waiting + receiving; attempt latency uses k6 iteration_duration, including connection setup, validation and metric recording. N/A means no samples.
Strategy is a run label; configure and verify the API separately. Compare server metrics over the recorded UTC window.
