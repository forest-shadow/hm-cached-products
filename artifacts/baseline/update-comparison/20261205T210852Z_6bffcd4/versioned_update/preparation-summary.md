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
| Successful changes               | 1828  |
| Version conflicts (409)          | 172   |
| Errors (GET or PUT)              | 0     |
| Timeouts (included in errors)    | 0     |
| Dropped iterations               | 0     |
| Clock regressions (observations) | 0     |
| Conflict fraction of PUT         | 0.09  |

## Throughput

| Metric                                   | Attempts/s |
| ---------------------------------------- | ---------- |
| Completed within arrival window          | 199.90     |
| Successful changes within arrival window | 182.70     |
| Successful changes including drain       | 182.80     |

## Latency (ms)

| Operation               | Samples | Avg   | p50   | p95   | p99   | Max   |
| ----------------------- | ------- | ----- | ----- | ----- | ----- | ----- |
| GET product             | 2000    | 1.46  | 1.19  | 1.79  | 12.14 | 23.32 |
| PUT success             | 1828    | 3.14  | 2.72  | 3.89  | 22.05 | 35.68 |
| PUT conflict            | 172     | 11.45 | 7.22  | 28.08 | 30.24 | 32.25 |
| GET → PUT, all outcomes | 2000    | 6.47  | 5.08  | 18.76 | 31.33 | 37.75 |
| GET → PUT, success      | 1828    | 5.59  | 5.00  | 7.13  | 24.68 | 37.75 |
| GET → PUT, conflict     | 172     | 15.89 | 16.30 | 30.58 | 33.01 | 34.68 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-05T21:10:16.717Z |
| End of arrivals           | 2026-12-05T21:10:26.717Z |
| Last iteration completion | 2026-12-05T21:10:26.717Z |
| End of collection         | 2026-12-05T21:10:26.717Z |
| Drain (ms)                | 0.00                     |

PASS validates the generated workload and response contracts, including expected conflicts. It does not confirm server monitoring or a performance advantage.
HTTP latency is sending + waiting + receiving; attempt latency uses k6 iteration_duration, including connection setup, validation and metric recording. N/A means no samples.
Strategy is a run label; configure and verify the API separately. Compare server metrics over the recorded UTC window.
