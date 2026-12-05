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
| Attempts started                 | 2000  |
| Attempts completed               | 2000  |
| Started without completion       | 0     |
| GET completed                    | 2000  |
| PUT completed                    | 2000  |
| Successful changes               | 1448  |
| Version conflicts (409)          | 552   |
| Errors (GET or PUT)              | 0     |
| Timeouts (included in errors)    | 0     |
| Dropped iterations               | 0     |
| Clock regressions (observations) | 0     |
| Conflict fraction of PUT         | 0.28  |

## Throughput

| Metric                                   | Attempts/s |
| ---------------------------------------- | ---------- |
| Completed within arrival window          | 199.90     |
| Successful changes within arrival window | 144.70     |
| Successful changes including drain       | 144.80     |

## Latency (ms)

| Operation               | Samples | Avg   | p50  | p95    | p99    | Max    |
| ----------------------- | ------- | ----- | ---- | ------ | ------ | ------ |
| GET product             | 2000    | 2.92  | 1.39 | 8.38   | 43.59  | 108.29 |
| PUT success             | 1448    | 4.55  | 3.56 | 7.75   | 34.35  | 61.69  |
| PUT conflict            | 552     | 13.55 | 3.20 | 61.14  | 96.41  | 159.53 |
| GET → PUT, all outcomes | 2000    | 11.57 | 6.23 | 35.85  | 117.13 | 237.96 |
| GET → PUT, success      | 1448    | 7.39  | 6.13 | 11.87  | 38.45  | 132.21 |
| GET → PUT, conflict     | 552     | 22.53 | 6.81 | 103.56 | 162.23 | 237.96 |

## Measurement window (UTC)

| Boundary                  | Value                    |
| ------------------------- | ------------------------ |
| Start                     | 2026-12-05T21:01:50.941Z |
| End of arrivals           | 2026-12-05T21:02:00.941Z |
| Last iteration completion | 2026-12-05T21:02:00.941Z |
| End of collection         | 2026-12-05T21:02:00.941Z |
| Drain (ms)                | 0.00                     |

PASS validates the generated workload and response contracts, including expected conflicts. It does not confirm server monitoring or a performance advantage.
HTTP latency is sending + waiting + receiving; attempt latency uses k6 iteration_duration, including connection setup, validation and metric recording. N/A means no samples.
Strategy is a run label; configure and verify the API separately. Compare server metrics over the recorded UTC window.
