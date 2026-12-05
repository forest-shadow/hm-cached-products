// Pure report construction for the update workload, using the baseline's helpers.
import { iterationBounds } from '../shared/config.ts';
import { formatNumber, formatTable, latencySummary, metricCount, readWindow, summaryOutput, thresholdsPassed, toUTC } from '../shared/report.ts';
import type { K6Summary, SummaryOutput } from '../shared/report.ts';
import type { UpdateConfig } from './workload.ts';
import { attemptDurationMetric } from './workload.ts';

export type UpdateReport = ReturnType<typeof buildUpdateReport>;

export function createUpdateSummaryOutput(data: K6Summary, config: UpdateConfig): SummaryOutput {
  const report = buildUpdateReport(data, config);
  return summaryOutput(config.summaryPath, report, formatUpdateSummary(report), report.window);
}

export function buildUpdateReport(data: K6Summary, config: UpdateConfig) {
  const metrics = data.metrics;
  const count = (name: string): number => metricCount(metrics, name);
  const started = count('benchmark_started_attempts');
  const completed = count('benchmark_attempts');
  const readStarted = count('benchmark_started_reads');
  const reads = count('benchmark_reads');
  const validReads = count('benchmark_valid_reads');
  const updateStarted = count('benchmark_started_updates');
  const updates = count('benchmark_updates');
  const successes = count('benchmark_update_successes');
  const conflicts = count('benchmark_update_conflicts');
  const errors = count('benchmark_update_errors');
  const dropped = count('dropped_iterations');
  const completedInWindow = count('benchmark_completed_in_window');
  const successfulInWindow = count('benchmark_successful_in_window');
  const window = readWindow(metrics, config.duration.ms);
  const bounds = iterationBounds(config);
  const seconds = config.duration.ms / 1000;
  const collectionSeconds = window.startMs === undefined || window.collectionEndMs === undefined
    ? null : (window.collectionEndMs - window.startMs) / 1000;
  const checks = {
    thresholds_passed: thresholdsPassed(metrics),
    volume_matches: started >= bounds.lower && started <= bounds.upper && dropped === 0,
    all_started_completed: started === completed && readStarted === reads && updateStarted === updates,
    outcomes_match: reads === completed && validReads === updateStarted &&
      successes + conflicts + errors === completed && successes + conflicts <= updates && updates <= reads,
    no_errors: errors === 0 && validReads === reads,
    // Also recognize the negative Date.now() durations in reports from the old script.
    clock_stable: count('benchmark_clock_regressions') === 0 && (metrics.benchmark_attempt_duration?.values?.min ?? 0) >= 0,
    successful_changes_recorded: successes > 0,
    profile_matches: config.profile !== 'per_vu' || conflicts === 0,
    window_recorded: window.startMs !== undefined && window.lastCompletionMs !== undefined,
  };

  return {
    schema_version: 1,
    workload: 'update',
    phase: config.phase,
    valid: Object.values(checks).every(Boolean),
    checks,
    config: {
      strategy: config.strategy, profile: config.profile, products: config.productCount,
      offered_attempts_per_second: config.rate, pre_allocated_vus: config.vus,
      duration: config.duration.text, request_timeout: config.timeout.text, graceful_stop: config.gracefulStop.text,
      expected_attempts: config.expectedIterations,
    },
    window: {
      start_utc: toUTC(window.startMs), offer_end_utc: toUTC(window.offerEndMs),
      last_completion_utc: toUTC(window.lastCompletionMs), collection_end_utc: toUTC(window.collectionEndMs),
      drain_ms: window.lastCompletionMs === undefined || window.offerEndMs === undefined
        ? null : Math.max(0, window.lastCompletionMs - window.offerEndMs),
    },
    traffic: {
      started, completed, without_completion: started - completed,
      reads_started: readStarted, reads, valid_reads: validReads, updates_started: updateStarted, updates,
      successes, conflicts, errors, timeouts: count('benchmark_timeouts'), dropped,
      clock_regressions: count('benchmark_clock_regressions'),
      // Fixtures are intentionally excluded: only GET and PUT in the scenario.
      http_requests: reads + updates,
      conflict_fraction: updates === 0 ? null : conflicts / updates,
      completed_in_window: completedInWindow, successful_in_window: successfulInWindow,
      completed_in_window_per_second: completedInWindow / seconds,
      successful_in_window_per_second: successfulInWindow / seconds,
      successful_with_drain_per_second: collectionSeconds === null ? null : successes / collectionSeconds,
    },
    latency_ms: {
      read: latencySummary(metrics, 'benchmark_read_duration', validReads),
      put_success: latencySummary(metrics, 'benchmark_update_success_duration', successes),
      put_conflict: latencySummary(metrics, 'benchmark_update_conflict_duration', conflicts),
      attempt: latencySummary(metrics, attemptDurationMetric(config.phase), completed),
      attempt_success: latencySummary(metrics, attemptDurationMetric(config.phase, 'success'), successes),
      attempt_conflict: latencySummary(metrics, attemptDurationMetric(config.phase, 'conflict'), conflicts),
    },
    k6: data,
  };
}

export function formatUpdateSummary(report: UpdateReport): string {
  const { config, traffic, window } = report;
  const failedThresholds = Object.entries(report.k6.metrics).flatMap(([metric, summary]) =>
    Object.entries(summary.thresholds ?? {}).filter(([, threshold]) => !threshold.ok)
      .map(([expression]) => `- ${metric}: ${expression}`));
  const latencyRows: [keyof UpdateReport['latency_ms'], string][] = [
    ['read', 'GET product'], ['put_success', 'PUT success'], ['put_conflict', 'PUT conflict'],
    ['attempt', 'GET → PUT, all outcomes'], ['attempt_success', 'GET → PUT, success'], ['attempt_conflict', 'GET → PUT, conflict'],
  ];
  const sections = [
    `# k6 update ${report.phase}: ${report.valid ? 'PASS' : 'FAIL'}`,
    `Strategy: ${config.strategy} | Profile: ${config.profile} | Products: ${config.products}\n` +
      `Duration: ${config.duration} | Offered attempts/s: ${config.offered_attempts_per_second} | VUs: ${config.pre_allocated_vus}\n` +
      `Request timeout: ${config.request_timeout} | Graceful stop: ${config.graceful_stop}`,
    '## Planned workload\n\n' +
      'One iteration reads a product and attempts one actual change with its version. No retries after 409.\n\n' +
      `Expected attempts = ${config.offered_attempts_per_second} attempts/s × ${config.duration} = ${config.expected_attempts}.\n` +
      'With valid reads, HTTP requests/s is twice the attempted updates/s. Setup and teardown are excluded from custom traffic and latency metrics.',
    '## Run checks\n\n' + formatTable(['Check', 'Result'],
      Object.entries(report.checks).map(([name, passed]) => [name, passed ? 'PASS' : 'FAIL'])),
    '## Traffic\n\n' + formatTable(['Metric', 'Count'], [
      ['Attempts started', String(traffic.started)], ['Attempts completed', String(traffic.completed)],
      ['Started without completion', String(traffic.without_completion)],
      ['GET completed', String(traffic.reads)], ['PUT completed', String(traffic.updates)],
      ['Successful changes', String(traffic.successes)], ['Version conflicts (409)', String(traffic.conflicts)],
      ['Errors (GET or PUT)', String(traffic.errors)], ['Timeouts (included in errors)', String(traffic.timeouts)],
      ['Dropped iterations', String(traffic.dropped)],
      ['Clock regressions (observations)', String(traffic.clock_regressions)],
      ['Conflict fraction of PUT', formatNumber(traffic.conflict_fraction)],
    ]),
    '## Throughput\n\n' + formatTable(['Metric', 'Attempts/s'], [
      ['Completed within arrival window', formatNumber(traffic.completed_in_window_per_second)],
      ['Successful changes within arrival window', formatNumber(traffic.successful_in_window_per_second)],
      ['Successful changes including drain', formatNumber(traffic.successful_with_drain_per_second)],
    ]),
    '## Latency (ms)\n\n' + formatTable(['Operation', 'Samples', 'Avg', 'p50', 'p95', 'p99', 'Max'],
      latencyRows.map(([key, label]) => {
        const stats = report.latency_ms[key];
        return [label, String(stats?.count ?? 0), ...['avg', 'med', 'p(95)', 'p(99)', 'max'].map((name) => formatNumber(stats?.[name]))];
      })),
    '## Measurement window (UTC)\n\n' + formatTable(['Boundary', 'Value'], [
      ['Start', window.start_utc ?? 'N/A'], ['End of arrivals', window.offer_end_utc ?? 'N/A'],
      ['Last iteration completion', window.last_completion_utc ?? 'N/A'],
      ['End of collection', window.collection_end_utc ?? 'N/A'], ['Drain (ms)', formatNumber(window.drain_ms)],
    ]),
    'PASS validates the generated workload and response contracts, including expected conflicts. It does not confirm server monitoring or a performance advantage.\n' +
      'HTTP latency is sending + waiting + receiving; attempt latency uses k6 iteration_duration, including connection setup, validation and metric recording. N/A means no samples.\n' +
      'Strategy is a run label; configure and verify the API separately. Compare server metrics over the recorded UTC window.',
  ];
  if (!report.checks.clock_stable) sections.push('Clock regression detected: UTC boundaries and throughput are unreliable. Stabilize the host/VM clock and repeat the run.');
  if (failedThresholds.length > 0) sections.splice(4, 0, '### Failed thresholds\n\n' + failedThresholds.join('\n'));
  return sections.join('\n\n') + '\n';
}
