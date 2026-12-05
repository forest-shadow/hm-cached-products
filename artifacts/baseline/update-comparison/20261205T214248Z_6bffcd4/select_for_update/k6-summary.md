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
| Successful changes               | 11190 |
| Version conflicts (409)          | 811   |
| Errors (GET or PUT)              | 0     |
| Timeouts (included in errors)    | 0     |
| Dropped iterations               | 0     |
| Clock regressions (observations) | 0     |
| Conflict fraction of PUT         | 0.07  |

## Throughput

| Metric                                   | Attempts/s |
| ---------------------------------------- | ---------- |
| Completed within arrival window          | 199.98     |
| Successful changes within arrival window | 186.47     |
| Successful changes including drain       | 186.49     |

## Latency (ms)

| Operation               | Samples | Avg   | p50  | p95   | p99    | Max    |
| ----------------------- | ------- | ----- | ---- | ----- | ------ | ------ |
| GET product             | 12001   | 1.38  | 1.07 | 1.71  | 5.36   | 104.80 |
| PUT success             | 11190   | 3.08  | 2.75 | 4.36  | 7.92   | 117.77 |
| PUT conflict            | 811     | 11.67 | 2.89 | 52.45 | 143.00 | 169.52 |
| GET → PUT, all outcomes | 12001   | 6.11  | 4.82 | 8.34  | 30.46  | 257.86 |
| GET → PUT, success      | 11190   | 5.26  | 4.78 | 7.26  | 11.69  | 120.95 |
| GET → PUT, conflict     | 811     | 17.75 | 6.30 | 78.93 | 159.56 | 257.86 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-05T21:43:09.108Z |
| End of arrivals           | 2026-12-05T21:44:09.108Z |
| Last iteration completion | 2026-12-05T21:44:09.112Z |
| End of collection         | 2026-12-05T21:44:09.112Z |
| Drain (ms)                | 4.00                     |

PASS validates the generated workload and response contracts, including expected conflicts. It does not confirm server monitoring or a performance advantage.
HTTP latency is sending + waiting + receiving; attempt latency uses k6 iteration_duration, including connection setup, validation and metric recording. N/A means no samples.
Strategy is a run label; configure and verify the API separately. Compare server metrics over the recorded UTC window.
