/**
 * One iteration attempts a real change: GET version → PUT with expected_version.
 * Setup and teardown own temporary fixtures, outside the measurement window.
 * run.sh executes preparation and measurement in separate k6 processes.
 */
import http from 'k6/http';
import type { Params, Response } from 'k6/http';
import type { Options } from 'k6/options';
import { check } from 'k6';
import exec from 'k6/execution';
import { Counter, Gauge, Trend } from 'k6/metrics';
import { iterationBounds } from '../shared/config.ts';
import { isJSON, isTimeout, responseJSON } from '../shared/http.ts';
import { attemptDurationMetric, isProduct, isUpdatedProduct, isVersionConflict, readUpdateConfig, selectProductIndex, updateInput } from './workload.ts';
import { createUpdateSummaryOutput } from './summary.ts';
import type { K6Summary, SummaryOutput } from '../shared/report.ts';

interface Fixtures { ids: number[] }
type Outcome = 'success' | 'conflict' | 'error';

const config = readUpdateConfig(__ENV);
const bounds = iterationBounds(config);
const expectedRead = http.expectedStatuses(200);
const expectedUpdate = http.expectedStatuses(...(config.profile === 'per_vu' ? [200] : [200, 409]));

// Starts and completions expose interrupted iterations and HTTP calls.
const startedAttempts = new Counter('benchmark_started_attempts');
const attempts = new Counter('benchmark_attempts');
const startedReads = new Counter('benchmark_started_reads');
const reads = new Counter('benchmark_reads');
const validReads = new Counter('benchmark_valid_reads');
const startedUpdates = new Counter('benchmark_started_updates');
const updates = new Counter('benchmark_updates');
const successes = new Counter('benchmark_update_successes');
const conflicts = new Counter('benchmark_update_conflicts');
const errors = new Counter('benchmark_update_errors');
const timeouts = new Counter('benchmark_timeouts');
const clockRegressions = new Counter('benchmark_clock_regressions');
const readDuration = new Trend('benchmark_read_duration', true);
const successDuration = new Trend('benchmark_update_success_duration', true);
const conflictDuration = new Trend('benchmark_update_conflict_duration', true);
const scenarioStart = new Gauge('benchmark_scenario_start_ms');
const lastCompletion = new Gauge('benchmark_last_completion_ms');
const completedInWindow = new Counter('benchmark_completed_in_window');
const successfulInWindow = new Counter('benchmark_successful_in_window');
// Each VU owns these variables; log at most one response failure per VU.
let lastWallTime: number | undefined;
let responseFailureLogged = false;

export const options: Options = {
  scenarios: {
    [config.phase]: {
      executor: 'constant-arrival-rate', exec: 'updateOnce', rate: config.rate, timeUnit: '1s',
      duration: config.duration.text, preAllocatedVUs: config.vus, gracefulStop: config.gracefulStop.text,
    },
  },
  tags: { workload: 'update', profile: config.profile, phase: config.phase, update_strategy: config.strategy },
  discardResponseBodies: false,
  setupTimeout: '2m',
  teardownTimeout: '2m',
  summaryTrendStats: ['min', 'avg', 'med', 'p(90)', 'p(95)', 'p(99)', 'max'],
  thresholds: {
    checks: ['rate==1'],
    http_req_failed: ['rate==0'],
    dropped_iterations: ['count==0'],
    benchmark_started_attempts: [`count>=${bounds.lower}`, `count<=${bounds.upper}`],
    benchmark_attempts: [`count>=${bounds.lower}`, `count<=${bounds.upper}`],
    benchmark_update_errors: ['count==0'],
    benchmark_update_successes: ['count>0'],
    benchmark_clock_regressions: ['count==0'],
    // Materialize built-in Trends in the summary, including when there are no conflicts.
    [attemptDurationMetric(config.phase)]: ['max>=0'],
    [attemptDurationMetric(config.phase, 'success')]: ['max>=0'],
    [attemptDurationMetric(config.phase, 'conflict')]: ['max>=0'],
    ...(config.profile === 'per_vu' ? { benchmark_update_conflicts: ['count==0'] } : {}),
  },
};

// Fresh fixtures give both strategies version=1 and identical initial fields.
// Preparation uses its own fixtures, so its writes do not leak into measurement.
export function setup(): Fixtures {
  const data: Fixtures = { ids: [] };
  try {
    for (let i = 0; i < config.productCount; i++) {
      const response = http.post(`${config.baseURL}/products`, JSON.stringify({ name: 'k6 update fixture', price: 1000 }), {
        ...params('POST /products', 'setup'), responseCallback: http.expectedStatuses(201),
      });
      const body = responseJSON(response);
      if (isProduct(body)) data.ids.push(body.id);
      const valid = check(response, {
        'fixture created with initial values': () => response.status === 201 && isJSON(response) &&
          isProduct(body) && body.name === 'k6 update fixture' && body.price === 1000 && body.version === 1,
      });
      if (!valid) throw new Error(`Failed to create update fixture ${i}; status=${response.status}`);
    }
    console.log(`UPDATE_FIXTURES=${JSON.stringify(data)}`);
    return data;
  } catch (error) {
    // k6 does not call teardown when setup throws.
    teardown(data);
    throw error;
  }
}

export function teardown(data: Fixtures): void {
  for (const id of data.ids) {
    const response = http.del(`${config.baseURL}/products/${id}`, null, {
      ...params('DELETE /products/{id}', 'teardown'), responseCallback: http.expectedStatuses(204),
    });
    check(response, { 'fixture deleted': (r) => r.status === 204 });
  }
}

export function updateOnce(data: Fixtures): void {
  // An outcome tag from the previous iteration must not leak into its HTTP calls.
  delete exec.vu.metrics.tags.outcome;
  const iteration = exec.scenario.iterationInTest;
  const startMs = exec.scenario.startTime;
  const offerEndMs = startMs + config.duration.ms;
  if (iteration === 0) {
    scenarioStart.add(startMs);
    console.log(`BENCHMARK_WINDOW=${JSON.stringify({
      phase: config.phase, start_utc: new Date(startMs).toISOString(), offer_end_utc: new Date(offerEndMs).toISOString(),
    })}`);
  }
  wallTime();
  startedAttempts.add(1);
  const id = data.ids[selectProductIndex(config, iteration, exec.vu.idInTest)];
  const url = `${config.baseURL}/products/${id}`;

  startedReads.add(1);
  const read = http.get(url, { ...params('GET /products/{id}'), responseCallback: expectedRead });
  reads.add(1);
  timeouts.add(isTimeout(read) ? 1 : 0);
  const current = responseJSON(read);
  const readPassed = check(read, {
    'GET returns requested product': () => read.status === 200 && isJSON(read) && isProduct(current, id),
  });
  validReads.add(readPassed ? 1 : 0);
  if (!readPassed || !isProduct(current, id)) {
    logResponseFailure('GET', read, { id });
    finishAttempt('error', wallTime(), offerEndMs);
    return;
  }
  readDuration.add(read.timings.duration);

  const input = updateInput(current);
  startedUpdates.add(1);
  const response = http.put(url, JSON.stringify(input), {
    ...params('PUT /products/{id}'), responseCallback: expectedUpdate,
  });
  const completedAt = wallTime();
  updates.add(1);
  timeouts.add(isTimeout(response) ? 1 : 0);
  const body = responseJSON(response);
  const success = response.status === 200 && isJSON(response) && isUpdatedProduct(body, current, input);
  const conflict = config.profile !== 'per_vu' && response.status === 409 && isJSON(response) && isVersionConflict(body);
  check(response, { 'PUT returns changed product or expected version conflict': () => success || conflict });
  if (!success && !conflict) logResponseFailure('PUT', response, { id, ...input });
  if (success) successDuration.add(response.timings.duration);
  if (conflict) conflictDuration.add(response.timings.duration);
  // No retries after 409: one attempt always contains at most one PUT.
  finishAttempt(success ? 'success' : conflict ? 'conflict' : 'error', completedAt, offerEndMs);
}

export function handleSummary(data: K6Summary): SummaryOutput {
  return createUpdateSummaryOutput(data, config);
}

function params(name: string, lifecycle = 'workload'): Params {
  return {
    timeout: config.timeout.text, redirects: 0,
    headers: { 'Content-Type': 'application/json' }, tags: { name, lifecycle },
  };
}

function finishAttempt(outcome: Outcome, completedAt: number, offerEndMs: number): void {
  // k6 attaches the final tags to its monotonic iteration_duration sample.
  exec.vu.metrics.tags.outcome = outcome;
  attempts.add(1);
  successes.add(outcome === 'success' ? 1 : 0);
  conflicts.add(outcome === 'conflict' ? 1 : 0);
  errors.add(outcome === 'error' ? 1 : 0);
  completedInWindow.add(completedAt < offerEndMs ? 1 : 0);
  successfulInWindow.add(completedAt < offerEndMs && outcome === 'success' ? 1 : 0);
  lastCompletion.add(wallTime());
}

// UTC is still needed for correlation with server samples. A backwards clock
// makes that window unreliable even though HTTP and iteration timings stay valid.
function wallTime(): number {
  const now = Date.now();
  const regressed = lastWallTime !== undefined && now < lastWallTime;
  clockRegressions.add(regressed ? 1 : 0);
  if (regressed) console.error(`BENCHMARK_CLOCK_REGRESSION=${JSON.stringify({ vu: exec.vu.idInTest, previous_ms: lastWallTime, current_ms: now })}`);
  lastWallTime = now;
  return now;
}

function logResponseFailure(method: string, response: Response, expected: object): void {
  if (responseFailureLogged) return;
  responseFailureLogged = true;
  console.error(`UPDATE_RESPONSE_ERROR=${JSON.stringify({
    method, status: response.status, error_code: response.error_code, expected,
    body: typeof response.body === 'string' ? response.body.slice(0, 1000) : null,
  })}`);
}
