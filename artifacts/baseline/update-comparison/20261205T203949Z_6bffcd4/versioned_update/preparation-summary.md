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
| Successful changes               | 1854  |
| Version conflicts (409)          | 147   |
| Errors (GET or PUT)              | 0     |
| Timeouts (included in errors)    | 0     |
| Dropped iterations               | 0     |
| Clock regressions (observations) | 0     |
| Conflict fraction of PUT         | 0.07  |

## Throughput

| Metric                                   | Attempts/s |
| ---------------------------------------- | ---------- |
| Completed within arrival window          | 200.00     |
| Successful changes within arrival window | 185.30     |
| Successful changes including drain       | 185.33     |

## Latency (ms)

| Operation               | Samples | Avg   | p50   | p95   | p99   | Max   |
| ----------------------- | ------- | ----- | ----- | ----- | ----- | ----- |
| GET product             | 2001    | 1.28  | 1.05  | 1.61  | 11.05 | 19.85 |
| PUT success             | 1854    | 2.88  | 2.46  | 3.63  | 17.35 | 36.56 |
| PUT conflict            | 147     | 12.08 | 7.33  | 27.91 | 31.25 | 32.57 |
| GET → PUT, all outcomes | 2001    | 5.85  | 4.54  | 17.11 | 30.37 | 38.67 |
| GET → PUT, success      | 1854    | 5.05  | 4.49  | 6.43  | 23.45 | 38.67 |
| GET → PUT, conflict     | 147     | 16.02 | 16.59 | 30.35 | 33.13 | 34.61 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-05T20:41:13.682Z |
| End of arrivals           | 2026-12-05T20:41:23.682Z |
| Last iteration completion | 2026-12-05T20:41:23.686Z |
| End of collection         | 2026-12-05T20:41:23.686Z |
| Drain (ms)                | 4.00                     |

PASS validates the generated workload and response contracts, including expected conflicts. It does not confirm server monitoring or a performance advantage.
HTTP latency is sending + waiting + receiving; attempt latency uses k6 iteration_duration, including connection setup, validation and metric recording. N/A means no samples.
Strategy is a run label; configure and verify the API separately. Compare server metrics over the recorded UTC window.
