import assert from 'node:assert/strict';
import { test } from 'node:test';
import { buildUpdateReport, createUpdateSummaryOutput } from './summary.ts';
import { attemptDurationMetric, readUpdateConfig } from './workload.ts';
import type { K6Summary } from '../shared/report.ts';

const config = readUpdateConfig({ UPDATE_STRATEGY: 'versioned_update', DURATION: '1s', SUMMARY_PATH: 'update.json' });
const start = Date.parse('2026-12-05T00:00:00Z');
const counter = (count: number) => ({ values: { count } });

function measurement(): K6Summary {
  const duration = { values: { min: 1, avg: 10, med: 9, 'p(95)': 20, 'p(99)': 25, max: 30 } };
  return { metrics: {
    benchmark_started_attempts: counter(20), benchmark_attempts: counter(20),
    benchmark_started_reads: counter(20), benchmark_reads: counter(20), benchmark_valid_reads: counter(20),
    benchmark_started_updates: counter(20), benchmark_updates: counter(20),
    benchmark_update_successes: counter(12), benchmark_update_conflicts: counter(8), benchmark_update_errors: counter(0),
    benchmark_completed_in_window: counter(18), benchmark_successful_in_window: counter(11),
    benchmark_scenario_start_ms: { values: { min: start } }, benchmark_last_completion_ms: { values: { max: start + 1250 } },
    benchmark_read_duration: duration, benchmark_update_success_duration: duration, benchmark_update_conflict_duration: duration,
    [attemptDurationMetric(config.phase)]: duration,
    [attemptDurationMetric(config.phase, 'success')]: duration,
    [attemptDurationMetric(config.phase, 'conflict')]: duration,
    checks: { thresholds: { 'rate==1': { ok: true } } },
  } };
}

test('conflicts are valid outcomes with separate latency, counts and useful throughput', () => {
  const result = buildUpdateReport(measurement(), config);
  assert.equal(result.valid, true);
  assert.equal(result.traffic.http_requests, 40);
  assert.equal(result.traffic.conflict_fraction, 0.4);
  assert.equal(result.latency_ms.put_success?.count, 12);
  assert.equal(result.latency_ms.put_conflict?.count, 8);
  assert.equal(result.latency_ms.attempt?.min, 1);
  assert.equal(result.latency_ms.attempt_success?.['p(95)'], 20);
  assert.equal(result.latency_ms.attempt_conflict?.count, 8);
  assert.equal(result.traffic.completed_in_window_per_second, 18);
  assert.equal(result.traffic.successful_in_window_per_second, 11);
  assert.equal(result.traffic.successful_with_drain_per_second, 9.6);
  assert.equal(result.window.collection_end_utc, '2026-12-05T00:00:01.250Z');
  assert.equal(result.window.drain_ms, 250);
});

test('clock regressions invalidate UTC correlation independently of response errors', () => {
  const data = measurement();
  data.metrics.benchmark_clock_regressions = counter(1);
  const report = buildUpdateReport(data, config);
  assert.equal(report.valid, false);
  assert.equal(report.checks.no_errors, true);
  assert.equal(report.checks.clock_stable, false);
  assert.match(createUpdateSummaryOutput(data, config)['update.md'], /UTC boundaries and throughput are unreliable/);
  delete data.metrics.benchmark_clock_regressions;
  data.metrics.benchmark_attempt_duration = { values: { min: -2879 } };
  assert.equal(buildUpdateReport(data, config).checks.clock_stable, false);
});

test('interrupted attempts and HTTP calls invalidate the report independently of thresholds', () => {
  const data = measurement();
  data.metrics.benchmark_updates = counter(19);
  const result = buildUpdateReport(data, config);
  assert.equal(result.checks.thresholds_passed, true);
  assert.equal(result.checks.all_started_completed, false);
  assert.equal(result.valid, false);
});

test('private-product conflicts, errors and dropped arrivals invalidate a run', () => {
  const privateConfig = readUpdateConfig({ UPDATE_STRATEGY: 'select_for_update', PROFILE: 'per_vu', DURATION: '1s' });
  assert.equal(buildUpdateReport(measurement(), privateConfig).valid, false);
  const data = measurement();
  data.metrics.benchmark_update_errors = counter(1);
  assert.equal(buildUpdateReport(data, config).valid, false);
  data.metrics.benchmark_update_errors = counter(0);
  data.metrics.dropped_iterations = counter(1);
  assert.equal(buildUpdateReport(data, config).valid, false);
});

test('missing samples remain unavailable and JSON, console and Markdown agree', () => {
  const report = buildUpdateReport({ metrics: {} }, config);
  assert.equal(report.valid, false);
  assert.equal(report.window.start_utc, null);
  assert.equal(report.latency_ms.put_conflict, null);
  assert.equal(report.traffic.conflict_fraction, null);
  const output = createUpdateSummaryOutput(measurement(), config);
  assert.equal(JSON.parse(output['update.json']).valid, true);
  assert.match(output['update.md'], /^# k6 update measurement: PASS/);
  assert.match(output['update.md'], /PUT conflict\s*\| 8\s*\|/);
  assert.ok(output.stdout.includes(output['update.md']));
  assert.ok(output.stdout.includes('BENCHMARK_WINDOW_FINAL='));
  const empty = createUpdateSummaryOutput({ metrics: {} }, config)['update.md'];
  assert.match(empty, /PUT conflict\s*\| 0\s*\| N\/A/);
  assert.doesNotMatch(empty, /NaN|undefined|Infinity/);
});
