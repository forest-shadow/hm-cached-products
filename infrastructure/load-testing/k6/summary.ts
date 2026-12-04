import { expectedCounts } from './workload.ts';
import type { Config, Phase, Route, TrafficBounds, TrafficCounts, WorkloadProfile } from './workload.ts';

/** Available aggregate keys depend on the metric type and summaryTrendStats. */
type MetricValues = Partial<Record<string, number>>;

interface SummaryMetric {
  values?: MetricValues;
  thresholds?: Record<string, { ok: boolean }>;
}

type SummaryMetrics = Record<string, SummaryMetric>;

/** Only metrics are interpreted; other k6 fields are retained as-is. */
export interface K6Summary {
  metrics: SummaryMetrics;
}

/** Unix milliseconds; undefined means the observation was not recorded. */
interface MeasurementWindow {
  startMs: number | undefined;
  offerEndMs: number | undefined;
  lastCompletionMs: number | undefined;
  collectionEndMs: number | undefined;
}

interface ReportChecks {
  thresholds_passed: boolean;
  volume_matches: boolean;
  all_started_completed: boolean;
  profile_matches: boolean;
  window_recorded: boolean;
}

interface ReportConfig {
  profile: WorkloadProfile;
  offered_rps: number;
  pre_allocated_vus: number;
  duration: string;
  request_timeout: string;
  graceful_stop: string;
  expected_requests: number;
}

/** ISO 8601 UTC strings; missing observations are serialized as null. */
interface ReportWindow {
  start_utc: string | null;
  offer_end_utc: string | null;
  last_completion_utc: string | null;
  collection_end_utc: string | null;
  drain_ms: number | null;
}

interface ReportTraffic extends TrafficCounts {
  completed: number;
  without_completion: number;
  failed: number;
  timeouts: number;
  dropped: number;
  completed_in_window: number;
  successful_in_window: number;
  completed_in_window_rps: number;
  successful_in_window_rps: number;
  completed_with_drain_rps: number | null;
}

/** Millisecond aggregates with a separate successful response sample count. */
interface LatencySummary extends MetricValues {
  count: number;
}

export interface BaselineReport {
  schema_version: number;
  phase: Phase;
  /** run.sh checks this flag in addition to the k6 exit code. */
  valid: boolean;
  checks: ReportChecks;
  config: ReportConfig;
  window: ReportWindow;
  traffic: ReportTraffic;
  /** null means the route has no successful samples. */
  latency_success_ms: Record<'all' | Route, LatencySummary | null>;
  k6: K6Summary;
}

/** k6 writes each string to its destination after handleSummary returns. */
export type SummaryOutput = Record<string, string>;

// Process final aggregates without accessing running VUs or files.
// Return a destination-to-text map: a file path for JSON, stdout for console output.
// k6 writes the output after handleSummary returns.
export function createSummaryOutput(
  data: K6Summary,
  config: Config,
  expectedTrafficBounds: TrafficBounds,
): SummaryOutput {
  const report = buildReport(data, config, expectedTrafficBounds);

  return {
    [config.summaryPath]: JSON.stringify(report, null, 2) + '\n',
    stdout: `${config.phase}: valid=${report.valid}, started=${report.traffic.requests}, ` +
      `completed=${report.traffic.completed}, ` +
      `successful_in_window_rps=${report.traffic.successful_in_window_rps.toFixed(2)}\n` +
      `BENCHMARK_WINDOW_FINAL=${JSON.stringify(report.window)}\n`,
  };
}

function buildReport(
  data: K6Summary,
  config: Config,
  expectedTrafficBounds: TrafficBounds,
): BaselineReport {
  const metrics = data.metrics;
  // Validate the profile using started requests: unfinished requests were
  // also part of the offered load. Count completions and failures separately.
  const actualProfile = {
    requests: metricCount(metrics, 'benchmark_started_requests'),
    product: metricCount(metrics, 'benchmark_product_requests'),
    stats: metricCount(metrics, 'benchmark_stats_requests'),
    hot: metricCount(metrics, 'benchmark_hot_requests'),
  };
  const completedRequests = metricCount(metrics, 'benchmark_requests');
  const failedRequests = metricCount(metrics, 'benchmark_failed_requests');
  // Compare against the exact sequence prefix for the actual request count,
  // so partial-block rounding does not look like a request distribution error.
  const expectedProfile = expectedCounts(actualProfile.requests, config.profile);
  const window = readWindow(metrics, config.duration.ms);

  // Supplement thresholds with checks across metrics: matching start and completion
  // counts, the profile mix, and recorded timestamps. run.sh checks the valid flag;
  // the flag itself does not change the k6 process exit code.
  const checks = {
    thresholds_passed: thresholdsPassed(metrics),
    volume_matches: actualProfile.requests >= expectedTrafficBounds.lower.requests &&
      actualProfile.requests <= expectedTrafficBounds.upper.requests,
    all_started_completed: actualProfile.requests === completedRequests,
    profile_matches: Object.entries(expectedProfile)
      .every(([key, count]) => actualProfile[key as keyof TrafficCounts] === count),
    window_recorded: window.startMs !== undefined && window.lastCompletionMs !== undefined,
  };

  // RPS within the load window and RPS for all completions need different denominators:
  // the latter also includes the time spent draining outstanding requests.
  const durationSeconds = config.duration.ms / 1000;
  const collectionSeconds = window.collectionEndMs === undefined || window.startMs === undefined
    ? null
    : (window.collectionEndMs - window.startMs) / 1000;
  const completedInWindow = metricCount(metrics, 'benchmark_completed_in_window');
  const successfulInWindow = metricCount(metrics, 'benchmark_successful_in_window');

  return {
    schema_version: 1,
    phase: config.phase,
    valid: Object.values(checks).every(Boolean),
    checks,
    config: {
      profile: config.profile,
      offered_rps: config.rate,
      pre_allocated_vus: config.vus,
      duration: config.duration.text,
      request_timeout: config.timeout.text,
      graceful_stop: config.gracefulStop.text,
      expected_requests: config.expectedRequests,
      // Record BASE_URL in the run's README alongside other test environment details.
    },
    // UTC boundaries allow server metrics to be exported for the same interval.
    window: {
      start_utc: toUTC(window.startMs),
      offer_end_utc: toUTC(window.offerEndMs),
      last_completion_utc: toUTC(window.lastCompletionMs),
      collection_end_utc: toUTC(window.collectionEndMs),
      drain_ms: window.lastCompletionMs === undefined || window.offerEndMs === undefined
        ? null
        : Math.max(0, window.lastCompletionMs - window.offerEndMs),
    },
    traffic: {
      ...actualProfile,
      completed: completedRequests,
      without_completion: actualProfile.requests - completedRequests,
      failed: failedRequests,
      timeouts: metricCount(metrics, 'benchmark_timeouts'),
      dropped: metricCount(metrics, 'dropped_iterations'),
      completed_in_window: completedInWindow,
      successful_in_window: successfulInWindow,
      completed_in_window_rps: completedInWindow / durationSeconds,
      successful_in_window_rps: successfulInWindow / durationSeconds,
      // Divide all completions by the full collection window, including drain time.
      completed_with_drain_rps: collectionSeconds === null ? null : completedRequests / collectionSeconds,
    },
    // Successful sample counts are needed to interpret percentiles.
    // Represent missing samples as null rather than zero latency.
    latency_success_ms: {
      all: latencySummary(metrics, 'benchmark_success_duration', completedRequests - failedRequests),
      product: latencySummary(metrics, 'benchmark_product_success_duration',
        metricCount(metrics, 'benchmark_product_successful_requests')),
      stats: latencySummary(metrics, 'benchmark_stats_success_duration',
        metricCount(metrics, 'benchmark_stats_successful_requests')),
    },
    // Retain original metrics and checks for analysis, including failed runs.
    k6: data,
  };
}

// k6 summary structure: each metric name maps to an object with aggregates in values.
function metricValues(metrics: SummaryMetrics, name: string): MetricValues | undefined {
  return metrics[name]?.values;
}

// Unused counters may be absent, which means zero for counts.
// Timestamps use metricValues directly to preserve missing values.
function metricCount(metrics: SummaryMetrics, name: string): number {
  return metricValues(metrics, name)?.count ?? 0;
}

// Use Gauge min/max to capture the shared start and latest completion,
// regardless of the order in which observations from different VUs reach the metrics system.
function readWindow(metrics: SummaryMetrics, durationMs: number): MeasurementWindow {
  const startMs = metricValues(metrics, 'benchmark_scenario_start_ms')?.min;
  const lastCompletionMs = metricValues(metrics, 'benchmark_last_completion_ms')?.max;
  const offerEndMs = startMs === undefined ? undefined : startMs + durationMs;
  const collectionEndMs = lastCompletionMs === undefined || offerEndMs === undefined
    ? undefined
    : Math.max(offerEndMs, lastCompletionMs);

  return { startMs, offerEndMs, lastCompletionMs, collectionEndMs };
}

// Keep missing timestamps as explicit null values; the window check will fail.
function toUTC(milliseconds: number | undefined): string | null {
  return milliseconds === undefined ? null : new Date(milliseconds).toISOString();
}

// Check every declared threshold result, including submetrics.
// Metrics without thresholds add no constraints to this condition.
function thresholdsPassed(metrics: SummaryMetrics): boolean {
  return Object.values(metrics).every((metric) =>
    Object.values(metric.thresholds ?? {}).every((threshold) => threshold.ok));
}

// A separate successful response counter provides the Trend sample size.
function latencySummary(metrics: SummaryMetrics, name: string, samples: number): LatencySummary | null {
  return samples === 0 ? null : { count: samples, ...metricValues(metrics, name) };
}
