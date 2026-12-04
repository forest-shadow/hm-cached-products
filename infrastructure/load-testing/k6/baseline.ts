/**
 * k6 entry point for one phase: preparation or measurement.
 * - Init context: validate settings, declare metrics, and export k6 options.
 * - requestOnce(): select and send one GET, validate it, and record the outcome.
 * - handleSummary(): turn final aggregates into report output for k6 to write.
 * See README.md for the execution flow and helper responsibilities.
 */
import http from 'k6/http';
import type { Response } from 'k6/http';
import type { Options } from 'k6/options';
import { check } from 'k6';
import exec from 'k6/execution';
import { Counter, Gauge, Rate, Trend } from 'k6/metrics';

import { countBounds, isValidResponseBody, readConfig, selectRequest } from './workload.ts';
import type { Popularity, Route, TrafficCounts, WorkloadRequest } from './workload.ts';
import { createSummaryOutput } from './summary.ts';
import type { K6Summary, SummaryOutput } from './summary.ts';

type RequestTags = {
  route: Route;
  popularity: Popularity;
};

/** Inputs captured when a single HTTP call has returned and checks have run. */
interface RequestResult {
  request: WorkloadRequest;
  response: Response;
  passed: boolean;
  tags: RequestTags;
  /** HTTP completion before JSON checks, in Unix milliseconds. */
  responseCompletedAt: number;
  /** End of scheduled arrivals, in Unix milliseconds. */
  offerEndMs: number;
}

// Validate configuration before generating load and calculate the expected
// request volume to compare against the actual test results.
const config = readConfig(__ENV);
const expectedTrafficBounds = countBounds(config);
// The callback defines success for built-in HTTP metrics. Validate the body
// separately: status 200 alone does not guarantee a correct response.
const expectedStatus = http.expectedStatuses(200);
// k6 uses separate error codes for HTTP request and TCP connection timeouts.
const HTTP_REQUEST_TIMEOUT = 1050;
const TCP_DIAL_TIMEOUT = 1211;

// Declare metrics in the init context, as required by k6. Start and completion
// counters reveal requests interrupted before their results could be recorded.
const startedRequests =   new Counter('benchmark_started_requests');
const completedRequests = new Counter('benchmark_requests');
const failedRequests =    new Counter('benchmark_failed_requests');
const timeoutRequests =   new Counter('benchmark_timeouts');
const successRate =       new Rate('benchmark_success_rate');
// Track started requests to verify the proportions of routes and hot product IDs.
const requestsByRoute: Record<Route, Counter> = {
  product: new Counter('benchmark_product_requests'),
  stats: new Counter('benchmark_stats_requests'),
};
const hotRequests = new Counter('benchmark_hot_requests');
// Keep successful sample counts alongside the percentiles for each route.
const successfulRequestsByRoute: Record<Route, Counter> = {
  product: new Counter('benchmark_product_successful_requests'),
  stats: new Counter('benchmark_stats_successful_requests'),
};
// Trends record durations in milliseconds for valid responses only.
// Keep separate product and stats distributions alongside the combined Trend.
const successDuration: Record<'all' | Route, Trend> = {
  all: new Trend('benchmark_success_duration', true),
  product: new Trend('benchmark_product_success_duration', true),
  stats: new Trend('benchmark_stats_success_duration', true),
};
// Timestamps align the client report with server measurements.
const scenarioStart =     new Gauge('benchmark_scenario_start_ms');
const lastCompletion =    new Gauge('benchmark_last_completion_ms');
// Count completions within the load window separately from the subsequent drain.
const completedInWindow = new Counter('benchmark_completed_in_window');
const successfulInWindow = new Counter('benchmark_successful_in_window');

// k6 reads these options and invokes requestOnce according to the schedule.
export const options: Options = {
  // run.sh runs preparation and measurement separately: one process per phase.
  scenarios: {
    [config.phase]: {
      executor: 'constant-arrival-rate',
      exec: 'requestOnce',
      rate: config.rate,
      timeUnit: '1s',
      duration: config.duration.text,
      // VUs execute iterations; their count does not define the request rate.
      preAllocatedVUs: config.vus,
      // Allow running iterations to finish after new arrivals stop.
      gracefulStop: config.gracefulStop.text,
    },
  },
  tags: { profile: config.profile, phase: config.phase },
  discardResponseBodies: false, // Keep bodies to validate every response under load.
  summaryTrendStats: ['min', 'avg', 'med', 'p(90)', 'p(95)', 'p(99)', 'max'],
  // Define pass/fail criteria: failed checks alone do not fail a k6 run.
  // Also verify the volume and composition of the generated load.
  thresholds: {
    checks: ['rate==1'],
    http_req_failed: ['rate==0'],
    dropped_iterations: ['count==0'],
    benchmark_success_rate: ['rate==1'],
    benchmark_started_requests: countThresholds('requests'),
    benchmark_requests: countThresholds('requests'),
    benchmark_product_requests: countThresholds('product'),
    benchmark_stats_requests: countThresholds('stats'),
    benchmark_hot_requests: countThresholds('hot'),
  },
};

// Each iteration sends one GET. The global iteration number selects the request
// independently of which VU k6 assigns to execute it.
export function requestOnce(): void {
  const iteration = exec.scenario.iterationInTest;
  const startMs = exec.scenario.startTime;
  const offerEndMs = startMs + config.duration.ms;
  recordWindowStartIfFirstIteration(iteration, startMs, offerEndMs);

  const request = selectRequest(iteration, config.profile);
  const tags = { route: request.route, popularity: request.popularity };
  recordRequestStarted(request, tags);

  const response = sendRequest(request, tags);
  // Timestamp HTTP completion before JSON checks so their processing time
  // cannot move an already received response from the load window into the drain.
  const responseCompletedAt = Date.now();
  const passed = checkResponse(response, request, tags);

  recordRequestFinished({ request, response, passed, tags, responseCompletedAt, offerEndMs });
}

// After execution, k6 supplies aggregates from all VUs. k6 writes the returned
// file and console output; the functions in summary.ts only prepare the text.
export function handleSummary(data: K6Summary): SummaryOutput {
  return createSummaryOutput(data, config, expectedTrafficBounds);
}

// Convert calculated request count bounds into k6 threshold expressions.
function countThresholds(key: keyof TrafficCounts): string[] {
  return [
    `count>=${expectedTrafficBounds.lower[key]}`,
    `count<=${expectedTrafficBounds.upper[key]}`,
  ];
}

// Use the scenario start time so console.log latency cannot shift the window.
// Global iteration 0 records the timestamp once in a local run.
function recordWindowStartIfFirstIteration(iteration: number, startMs: number, offerEndMs: number): void {
  if (iteration !== 0) return;

  scenarioStart.add(startMs);
  console.log(`BENCHMARK_WINDOW=${JSON.stringify({
    phase: config.phase,
    start_utc: new Date(startMs).toISOString(),
    offer_end_utc: new Date(offerEndMs).toISOString(),
  })}`);
}

function recordRequestStarted(request: WorkloadRequest, tags: RequestTags): void {
  // An interrupted HTTP call may never reach recordRequestFinished.
  // Record its start first so the report retains this discrepancy.
  startedRequests.add(1, tags);
  requestsByRoute[request.route].add(1);
  hotRequests.add(request.popularity === 'hot' ? 1 : 0);
}

// Disable redirects to preserve the one-iteration, one-HTTP-request rule.
// The name tag groups HTTP metrics by route template without individual IDs.
function sendRequest(request: WorkloadRequest, tags: RequestTags): Response {
  return http.get(`${config.baseURL}${request.path}`, {
    timeout: config.timeout.text,
    redirects: 0,
    responseCallback: expectedStatus,
    tags: { ...tags, name: request.name },
  });
}

// check records three individual results and returns their combined boolean.
// Custom metrics use this value to identify valid responses.
function checkResponse(response: Response, request: WorkloadRequest, tags: RequestTags): boolean {
  let body: unknown;
  try {
    body = response.json();
  } catch (_) {
    // An undefined body fails validation while the iteration continues recording the failure.
  }

  const contentType = response.headers['Content-Type'] || response.headers['content-type'] || '';
  return check(response, {
    'status is 200': (r) => r.status === 200,
    'content type is JSON': () => /^application\/json(?:\s*;|$)/i.test(contentType),
    'body matches requested resource': () => isValidResponseBody(body, request),
  }, tags);
}

// Completions include valid responses, error statuses, and network failures.
// Timeouts also increment a separate diagnostic counter.
function recordRequestFinished({
  request, response, passed, tags, responseCompletedAt, offerEndMs,
}: RequestResult): void {
  const timedOut = response.error_code === HTTP_REQUEST_TIMEOUT || response.error_code === TCP_DIAL_TIMEOUT;
  completedRequests.add(1, tags);
  successRate.add(passed, tags);
  failedRequests.add(passed ? 0 : 1, tags);
  timeoutRequests.add(timedOut ? 1 : 0, tags);

  if (passed) {
    successfulRequestsByRoute[request.route].add(1);
    // HTTP request tags are not automatically inherited by custom metrics.
    successDuration.all.add(response.timings.duration, tags);
    successDuration[request.route].add(response.timings.duration, tags);
  }

  // All completions are counted above; isolate those within the load window
  // so its RPS excludes requests completed during gracefulStop.
  const finishedInWindow = responseCompletedAt < offerEndMs;
  completedInWindow.add(finishedInWindow ? 1 : 0);
  successfulInWindow.add(finishedInWindow && passed ? 1 : 0);

  // The full collection window also includes validation and metric recording.
  lastCompletion.add(Date.now());
}
