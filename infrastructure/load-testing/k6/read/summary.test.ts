import assert from 'node:assert/strict';
import { test } from 'node:test';
import { countBounds, readConfig } from './workload.ts';
import { createSummaryOutput, formatSummary } from './summary.ts';
import type { Config } from './workload.ts';
import type { ReadReport, K6Summary } from './summary.ts';

/** Fixture with an editable, known threshold; other metrics may be removed. */
interface TestMeasurement extends K6Summary {
  metrics: K6Summary['metrics'] & {
    checks: { thresholds: Record<string, { ok: boolean }> };
  };
}

const config = readConfig({ DURATION: '1s', SUMMARY_PATH: 'report.json' });
const startMs = Date.parse('2026-12-03T12:00:00Z');
const counter = (count: number): { values: { count: number } } => ({ values: { count } });
const duration = { values: { min: 1, avg: 2, med: 2, 'p(95)': 3, 'p(99)': 4, max: 5 } };

function measurement(): TestMeasurement {
  return {
    metrics: {
      benchmark_started_requests: counter(20),
      benchmark_requests: counter(20),
      benchmark_failed_requests: counter(0),
      benchmark_product_requests: counter(14),
      benchmark_stats_requests: counter(6),
      benchmark_hot_requests: counter(16),
      benchmark_product_successful_requests: counter(14),
      benchmark_stats_successful_requests: counter(6),
      benchmark_completed_in_window: counter(17),
      benchmark_successful_in_window: counter(17),
      benchmark_scenario_start_ms: { values: { min: startMs } },
      benchmark_last_completion_ms: { values: { max: startMs + 1250 } },
      benchmark_success_duration: duration,
      benchmark_product_success_duration: duration,
      benchmark_stats_success_duration: duration,
      checks: { thresholds: { 'rate==1': { ok: true } } },
    },
  };
}

function report(data: K6Summary, runConfig: Config = config): ReadReport {
  const outputs = createSummaryOutput(data, runConfig, countBounds(runConfig));
  return JSON.parse(outputs[runConfig.summaryPath]) as ReadReport;
}

test('report distinguishes completions in the offer window from the full collection envelope', () => {
  const data = measurement();
  const result = report(data);
  assert.equal(result.valid, true);
  assert.equal(result.window.offer_end_utc, '2026-12-03T12:00:01.000Z');
  assert.equal(result.window.collection_end_utc, '2026-12-03T12:00:01.250Z');
  assert.equal(result.window.drain_ms, 250);
  assert.equal(result.traffic.completed_in_window_rps, 17);
  assert.equal(result.traffic.successful_in_window_rps, 17);
  assert.equal(result.traffic.completed_with_drain_rps, 16);
  assert.ok(result.latency_success_ms.all);
  assert.ok(result.latency_success_ms.product);
  assert.ok(result.latency_success_ms.stats);
  assert.equal(result.latency_success_ms.all.count, 20);
  assert.equal(result.latency_success_ms.product.count, 14);
  assert.equal(result.latency_success_ms.stats.count, 6);
  assert.deepEqual(result.k6, data);
});

test('an unfinished request invalidates the run even when individual thresholds pass', () => {
  const data = measurement();
  data.metrics.benchmark_requests = counter(19);
  const result = report(data);
  assert.equal(result.checks.thresholds_passed, true);
  assert.equal(result.checks.volume_matches, true);
  assert.equal(result.checks.all_started_completed, false);
  assert.equal(result.traffic.without_completion, 1);
  assert.equal(result.valid, false);
});

test('read reports preserve all API targets for a multi-instance experiment', () => {
  const config = readConfig({ DURATION: '1s', BASE_URLS: 'http://api:8080,http://api-2:8080,http://api-3:8080' });
  const outputs = createSummaryOutput(measurement(), config, countBounds(config));
  const saved = JSON.parse(outputs[config.summaryPath]) as ReadReport;
  assert.deepEqual(saved.config.base_urls, config.baseURLs);
  assert.match(outputs['k6-summary.md'], /API targets .*http:\/\/api:8080, http:\/\/api-2:8080, http:\/\/api-3:8080/);
});

test('older saved summaries can still be formatted without recorded API targets', () => {
  const saved = report(measurement());
  delete saved.config.base_urls;
  assert.match(formatSummary(saved), /API targets .*not recorded; see run context/);
});

test('a wrong route distribution or failed threshold invalidates the run', () => {
  const wrongProfile = measurement();
  wrongProfile.metrics.benchmark_stats_requests = counter(7);
  assert.equal(report(wrongProfile).checks.profile_matches, false);
  assert.equal(report(wrongProfile).valid, false);

  const failedChecks = measurement();
  failedChecks.metrics.checks.thresholds['rate==1'].ok = false;
  assert.equal(report(failedChecks).checks.thresholds_passed, false);
  assert.equal(report(failedChecks).valid, false);
});

test('an unused route has null latency and missing optional counters read as zero', () => {
  const data = measurement();
  data.metrics.benchmark_product_requests = counter(20);
  data.metrics.benchmark_product_successful_requests = counter(20);
  delete data.metrics.benchmark_stats_requests;
  delete data.metrics.benchmark_stats_successful_requests;
  delete data.metrics.benchmark_stats_success_duration;
  const result = report(data, readConfig({ PROFILE: 'product_only', DURATION: '1s' }));
  assert.equal(result.valid, true);
  assert.equal(result.latency_success_ms.stats, null);
  assert.equal(result.traffic.stats, 0);
  assert.equal(result.traffic.timeouts, 0);
  assert.equal(result.traffic.dropped, 0);
});

test('no observations produce an invalid report with explicit missing windows and latencies', () => {
  const result = report({ metrics: {} });
  assert.equal(result.valid, false);
  assert.equal(result.checks.window_recorded, false);
  assert.equal(result.window.start_utc, null);
  assert.equal(result.window.collection_end_utc, null);
  assert.equal(result.traffic.completed_with_drain_rps, null);
  assert.deepEqual(result.latency_success_ms, { all: null, product: null, stats: null });
});

test('console and Markdown reports show the same results and retain machine-readable boundaries', () => {
  const outputs = createSummaryOutput(measurement(), config, countBounds(config));
  const markdown = outputs['report.md'];
  const json = JSON.parse(outputs['report.json']) as ReadReport;
  assert.ok(markdown.startsWith('# k6 measurement: PASS\n'));
  assert.match(markdown, /One iteration sends one HTTP GET/);
  assert.ok(markdown.includes(
    'Expected volume = Offered RPS × Duration\n' +
    '                = 20 requests/s × 1s (1 s)\n' +
    '                = 20 requests',
  ));
  assert.ok(markdown.indexOf('## Planned workload') < markdown.indexOf('## Run checks'));
  assert.match(markdown, /Successful within arrival window\s*\| 17\.00/);
  assert.match(markdown, /Completed over full window, including drain\s*\| 16\.00/);
  assert.match(markdown, /\/products\/\{id\}\s*\| 14\s*\| 2\.00\s*\| 2\.00\s*\| 3\.00\s*\| 4\.00\s*\| 5\.00/);
  assert.match(markdown, /Drain \(ms\)\s*\| 250\.00/);
  assert.equal(outputs.stdout, `\n${markdown}\nBENCHMARK_WINDOW_FINAL=${JSON.stringify(json.window)}\n`);
});

test('a failed run names the failed checks and individual threshold expressions', () => {
  const data = measurement();
  data.metrics.benchmark_requests = counter(19);
  data.metrics.checks.thresholds['rate==1'].ok = false;
  const outputs = createSummaryOutput(data, config, countBounds(config));
  assert.match(outputs['report.md'], /^# k6 measurement: FAIL/);
  assert.match(outputs['report.md'], /All started requests completed\s*\| FAIL/);
  assert.match(outputs['report.md'], /Started without completion\s*\| 1/);
  assert.match(outputs['report.md'], /### Failed thresholds\n\n- checks: rate==1/);
});

test('missing samples and boundaries are shown as unavailable rather than zero latency', () => {
  const outputs = createSummaryOutput({ metrics: {} }, config, countBounds(config));
  assert.match(outputs['report.md'], /All routes\s*\| 0\s*\| N\/A\s*\| N\/A/);
  assert.match(outputs['report.md'], /Start\s*\| N\/A/);
  assert.doesNotMatch(outputs['report.md'], /undefined|NaN|Infinity/);
});

test('readable report paths follow the JSON file and remain distinct for other extensions', () => {
  for (const [summaryPath, markdownPath] of [
    ['/results/preparation-summary.json', '/results/preparation-summary.md'],
    ['report.JSON', 'report.md'], ['report', 'report.md'], ['report.md', 'report.md.md'],
  ]) {
    const runConfig = { ...config, summaryPath };
    const outputs = createSummaryOutput(measurement(), runConfig, countBounds(runConfig));
    assert.ok(outputs[markdownPath].startsWith('# k6 measurement:'));
    assert.equal((JSON.parse(outputs[summaryPath]) as ReadReport).valid, true);
  }
});
