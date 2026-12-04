import assert from 'node:assert/strict';
import { test } from 'node:test';
import { countBounds, readConfig } from './workload.ts';
import { createSummaryOutput } from './summary.ts';
import type { Config } from './workload.ts';
import type { BaselineReport, K6Summary } from './summary.ts';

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

function report(data: K6Summary, runConfig: Config = config): BaselineReport {
  const outputs = createSummaryOutput(data, runConfig, countBounds(runConfig));
  return JSON.parse(outputs[runConfig.summaryPath]) as BaselineReport;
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
