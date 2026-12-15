import { expectedCounts, parseDuration } from './workload.ts';
import type { Config, Phase, Route, TrafficBounds, TrafficCounts, WorkloadProfile } from './workload.ts';

import { formatNumber, formatTable, latencySummary, metricCount, readWindow, summaryOutput, thresholdsPassed, toUTC } from '../shared/report.ts';
import type { K6Summary, LatencySummary, SummaryOutput } from '../shared/report.ts';
export type { K6Summary, SummaryOutput } from '../shared/report.ts';

interface ReportChecks {
  thresholds_passed: boolean;
  volume_matches: boolean;
  all_started_completed: boolean;
  profile_matches: boolean;
  window_recorded: boolean;
}

interface ReportConfig {
  base_urls?: string[]; // Absent in older saved summaries with schema_version=1.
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

export interface ReadReport {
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

// Process final aggregates without accessing running VUs or files.
// Return JSON for automation and a readable report for Markdown and the console.
// k6 writes the output after handleSummary returns.
export function createSummaryOutput(
  data: K6Summary,
  config: Config,
  expectedTrafficBounds: TrafficBounds,
): SummaryOutput {
  const report = buildReport(data, config, expectedTrafficBounds);
  return summaryOutput(config.summaryPath, report, formatSummary(report), report.window);
}

// Present the same measured values in saved reports and terminal output.
// This pure formatter also supports summaries from previously completed runs.
export function formatSummary(report: ReadReport): string {
  const { config, traffic, window } = report;
  const durationSeconds = parseDuration(config.duration, 'duration').ms / 1000;
  const checks: [keyof ReportChecks, string][] = [
    ['thresholds_passed', 'k6 thresholds'],
    ['volume_matches', 'Scheduled request volume'],
    ['all_started_completed', 'All started requests completed'],
    ['profile_matches', 'Route and popularity distribution'],
    ['window_recorded', 'Measurement timestamps'],
  ];
  const routes: [keyof ReadReport['latency_success_ms'], string][] = [
    ['all', 'All routes'], ['product', '/products/{id}'], ['stats', '/products/{id}/stats'],
  ];
  const failedThresholds = Object.entries(report.k6.metrics).flatMap(([metric, summary]) =>
    Object.entries(summary.thresholds ?? {})
      .filter(([, threshold]) => !threshold.ok)
      .map(([expression]) => `- ${metric}: ${expression}`));

  const sections = [
    `# k6 ${report.phase}: ${report.valid ? 'PASS' : 'FAIL'}`,
    `Profile: ${config.profile} | Duration: ${config.duration} | Offered RPS: ${formatNumber(config.offered_rps)} | VUs: ${config.pre_allocated_vus}\n` +
      `Request timeout: ${config.request_timeout} | Graceful stop: ${config.graceful_stop}`,
    `API targets (round-robin by global iteration): ${config.base_urls?.join(', ') ?? 'not recorded; see run context'}`,
    '## Planned workload\n\n' +
      'One iteration sends one HTTP GET.\n\n' +
      '```text\n' +
      'Expected volume = Offered RPS × Duration\n' +
      `                = ${config.offered_rps} requests/s × ${config.duration} (${durationSeconds} s)\n` +
      `                = ${config.expected_requests} requests\n` +
      '```\n\n' +
      'This is the scheduled volume; actual starts and completions are listed under Traffic.',
    '## Run checks\n\n' + formatTable(['Check', 'Result'],
      checks.map(([key, label]) => [label, report.checks[key] ? 'PASS' : 'FAIL'])),
    '## Traffic\n\n' + formatTable(['Metric', 'Count'], [
      ['Scheduled (expected)', String(config.expected_requests)],
      ['Started', String(traffic.requests)],
      ['Completed', String(traffic.completed)],
      ['Failed requests', String(traffic.failed)],
      ['Timeouts (included in failures)', String(traffic.timeouts)],
      ['Started without completion', String(traffic.without_completion)],
      ['Dropped iterations', String(traffic.dropped)],
    ]) + `\n\nStarted workload: product=${traffic.product}, stats=${traffic.stats}, hot=${traffic.hot}.`,
    '## Throughput\n\n' + formatTable(['Metric', 'Requests/s'], [
      ['Offered', formatNumber(config.offered_rps)],
      ['Completed within arrival window', formatNumber(traffic.completed_in_window_rps)],
      ['Successful within arrival window', formatNumber(traffic.successful_in_window_rps)],
      ['Completed over full window, including drain', formatNumber(traffic.completed_with_drain_rps)],
    ]),
    '## Successful response latency (ms)\n\n' + formatTable(
      ['Operation', 'Samples', 'Avg', 'p50', 'p95', 'p99', 'Max'],
      routes.map(([key, label]) => {
        const stats = report.latency_success_ms[key];
        return [label, String(stats?.count ?? 0), ...['avg', 'med', 'p(95)', 'p(99)', 'max']
          .map((metric) => formatNumber(stats?.[metric]))];
      }),
    ),
    '## Measurement window (UTC)\n\n' + formatTable(['Boundary', 'Value'], [
      ['Start', window.start_utc ?? 'N/A'],
      ['End of arrivals', window.offer_end_utc ?? 'N/A'],
      ['Last iteration completion', window.last_completion_utc ?? 'N/A'],
      ['End of collection', window.collection_end_utc ?? 'N/A'],
      ['Drain (ms)', formatNumber(window.drain_ms)],
    ]),
    'PASS means the configured thresholds and workload checks passed. Latency limits apply only when configured as thresholds.\n' +
      'Latency includes sending, waiting, and receiving; connection setup is measured separately. N/A means unavailable data.',
  ];
  if (failedThresholds.length > 0) {
    sections.splice(5, 0, '### Failed thresholds\n\n' + failedThresholds.join('\n'));
  }
  return sections.join('\n\n') + '\n';
}

function buildReport(
  data: K6Summary,
  config: Config,
  expectedTrafficBounds: TrafficBounds,
): ReadReport {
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
      base_urls: config.baseURLs,
      profile: config.profile,
      offered_rps: config.rate,
      pre_allocated_vus: config.vus,
      duration: config.duration.text,
      request_timeout: config.timeout.text,
      graceful_stop: config.gracefulStop.text,
      expected_requests: config.expectedRequests,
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
