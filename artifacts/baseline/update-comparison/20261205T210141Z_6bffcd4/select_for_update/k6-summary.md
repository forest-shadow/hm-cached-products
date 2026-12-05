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
| Successful changes               | 10615 |
| Version conflicts (409)          | 1386  |
| Errors (GET or PUT)              | 0     |
| Timeouts (included in errors)    | 0     |
| Dropped iterations               | 0     |
| Clock regressions (observations) | 0     |
| Conflict fraction of PUT         | 0.12  |

## Throughput

| Metric                                   | Attempts/s |
| ---------------------------------------- | ---------- |
| Completed within arrival window          | 199.98     |
| Successful changes within arrival window | 176.90     |
| Successful changes including drain       | 176.90     |

## Latency (ms)

| Operation               | Samples | Avg   | p50  | p95   | p99   | Max   |
| ----------------------- | ------- | ----- | ---- | ----- | ----- | ----- |
| GET product             | 12001   | 1.41  | 1.16 | 1.78  | 11.95 | 32.83 |
| PUT success             | 10615   | 3.69  | 3.22 | 4.83  | 22.64 | 38.42 |
| PUT conflict            | 1386    | 8.51  | 3.14 | 27.35 | 30.38 | 34.81 |
| GET → PUT, all outcomes | 12001   | 6.74  | 5.45 | 17.22 | 31.57 | 40.61 |
| GET → PUT, success      | 10615   | 6.01  | 5.42 | 7.66  | 25.09 | 40.61 |
| GET → PUT, conflict     | 1386    | 12.34 | 6.99 | 30.12 | 32.89 | 38.11 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-05T21:02:02.581Z |
| End of arrivals           | 2026-12-05T21:03:02.581Z |
| Last iteration completion | 2026-12-05T21:03:02.588Z |
| End of collection         | 2026-12-05T21:03:02.588Z |
| Drain (ms)                | 7.00                     |

PASS validates the generated workload and response contracts, including expected conflicts. It does not confirm server monitoring or a performance advantage.
HTTP latency is sending + waiting + receiving; attempt latency uses k6 iteration_duration, including connection setup, validation and metric recording. N/A means no samples.
Strategy is a run label; configure and verify the API separately. Compare server metrics over the recorded UTC window.
