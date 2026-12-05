# k6 update preparation: PASS

Strategy: select_for_update | Profile: single_product | Products: 1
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
| Successful changes               | 1797  |
| Version conflicts (409)          | 204   |
| Errors (GET or PUT)              | 0     |
| Timeouts (included in errors)    | 0     |
| Dropped iterations               | 0     |
| Clock regressions (observations) | 0     |
| Conflict fraction of PUT         | 0.10  |

## Throughput

| Metric                                   | Attempts/s |
| ---------------------------------------- | ---------- |
| Completed within arrival window          | 199.90     |
| Successful changes within arrival window | 179.50     |
| Successful changes including drain       | 179.59     |

## Latency (ms)

| Operation               | Samples | Avg   | p50  | p95   | p99    | Max    |
| ----------------------- | ------- | ----- | ---- | ----- | ------ | ------ |
| GET product             | 2001    | 1.61  | 1.11 | 1.87  | 16.58  | 83.38  |
| PUT success             | 1797    | 3.28  | 2.91 | 4.84  | 8.10   | 47.00  |
| PUT conflict            | 204     | 8.37  | 2.69 | 31.51 | 72.15  | 86.10  |
| GET → PUT, all outcomes | 2001    | 6.64  | 5.05 | 9.00  | 47.12  | 154.82 |
| GET → PUT, success      | 1797    | 5.54  | 5.00 | 7.92  | 11.74  | 85.20  |
| GET → PUT, conflict     | 204     | 16.25 | 6.01 | 85.56 | 105.21 | 154.82 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-05T20:39:58.260Z |
| End of arrivals           | 2026-12-05T20:40:08.260Z |
| Last iteration completion | 2026-12-05T20:40:08.266Z |
| End of collection         | 2026-12-05T20:40:08.266Z |
| Drain (ms)                | 6.00                     |

PASS validates the generated workload and response contracts, including expected conflicts. It does not confirm server monitoring or a performance advantage.
HTTP latency is sending + waiting + receiving; attempt latency uses k6 iteration_duration, including connection setup, validation and metric recording. N/A means no samples.
Strategy is a run label; configure and verify the API separately. Compare server metrics over the recorded UTC window.
