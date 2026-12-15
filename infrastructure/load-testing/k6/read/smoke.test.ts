// Runtime contract tests against a local mock, not a performance benchmark.
import assert from 'node:assert/strict';
import { mkdtemp, rm } from 'node:fs/promises';
import http from 'node:http';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { test } from 'node:test';
import { runK6 } from '../shared/runtime-test.ts';
import { PROFILES } from './workload.ts';
import type { Phase, WorkloadProfile } from './workload.ts';
import type { ReadReport } from './summary.ts';

type MockMode = 'ok' | 'wrong-body' | 'http-error' | 'slow' | 'timeout';

interface RunOverrides {
  BASE_URLS?: string;
  PROFILE?: WorkloadProfile;
  PHASE?: Phase;
  RATE?: string;
  PRE_ALLOCATED_VUS?: string;
  REQUEST_TIMEOUT?: string;
}

interface RunResult {
  code: number | null;
  report: ReadReport;
  log: string;
}

const binary = process.env.K6_BINARY;

test('k6 runtime: profiles, body errors, timeout, drain and insufficient VUs', { skip: !binary }, async (t) => {
  assert.ok(binary);
  const k6Binary = binary;
  const directory = await mkdtemp(join(tmpdir(), 'read-k6-'));
  const requestsByTarget = new Map<string, number>();
  const server = http.createServer((request, response) => {
    const [, mode, , idString, stats] = (request.url ?? '/').split('/');
    requestsByTarget.set(mode, (requestsByTarget.get(mode) ?? 0) + 1);
    const id = Number(idString);
    const body = stats ? {
      product_id: id, window: '24h', view_count: 0, unique_view_days: 0,
      views_since_update: 0, first_viewed_at: null, last_viewed_at: null,
    } : { id, name: 'Test product', price: 1990, version: 1, updated_at: '2026-11-28T00:00:00Z' };
    const send = () => {
      response.writeHead(mode === 'http-error' ? 500 : 200, { 'Content-Type': 'application/json' });
      response.end(mode === 'wrong-body' ? '{}' : JSON.stringify(body));
    };
    if (['slow', 'timeout'].includes(mode)) setTimeout(send, 250);
    else send();
  });
  await new Promise<void>((resolve, reject) => {
    server.once('error', reject);
    server.listen(0, '127.0.0.1', resolve);
  });
  const address = server.address();
  assert.ok(address && typeof address !== 'string');
  const port = address.port;
  t.after(async () => {
    server.closeAllConnections();
    await new Promise<void>((resolve, reject) => {
      server.close((error) => error ? reject(error) : resolve());
    });
    await rm(directory, { recursive: true, force: true });
  });

  async function run(mode: MockMode, overrides: RunOverrides = {}): Promise<RunResult> {
    const output = join(directory, `${mode}-${overrides.PROFILE ?? 'mixed'}.json`);
    const { code, report, markdown, log } = await runK6<ReadReport>(k6Binary, new URL('./scenario.ts', import.meta.url), output, {
      BASE_URL: `http://127.0.0.1:${port}/${mode}`,
      BASE_URLS: `http://127.0.0.1:${port}/${mode}`,
      PHASE: 'measurement', PROFILE: 'mixed', RATE: '20', PRE_ALLOCATED_VUS: '20',
      DURATION: '1s', REQUEST_TIMEOUT: '500ms', GRACEFUL_STOP: '1s', ...overrides,
    });
    assert.ok(markdown.startsWith(`# k6 ${report.phase}: ${report.valid ? 'PASS' : 'FAIL'}\n`));
    return { code, report, log };
  }

  await t.test('all profiles pass with separate route latency and phase metadata', async () => {
    for (const profile of PROFILES) {
      const { code, report, log } = await run('ok', { PROFILE: profile });
      assert.equal(code, 0, log);
      assert.equal(report.valid, true, JSON.stringify(report.checks));
      assert.equal(report.traffic.requests, report.traffic.completed);
      assert.ok(report.latency_success_ms.all);
      const p99 = report.latency_success_ms.all['p(99)'];
      assert.ok(p99 !== undefined && p99 >= 0);
      assert.equal(report.latency_success_ms.all.count, report.traffic.completed);
      if (profile !== 'stats_only') assert.ok(report.latency_success_ms.product);
      if (profile !== 'product_only') assert.ok(report.latency_success_ms.stats);
      assert.ok(report.window.offer_end_utc);
      assert.ok(report.window.start_utc);
      assert.equal(Date.parse(report.window.offer_end_utc) - Date.parse(report.window.start_utc), 1000);
    }
    const { code, report, log } = await run('ok', { PHASE: 'preparation' });
    assert.equal(code, 0, log);
    assert.equal(report.phase, 'preparation');
  });
  await t.test('HTTP 200 with an incorrect body fails', async () => {
    const { code, report } = await run('wrong-body');
    assert.notEqual(code, 0);
    assert.equal(report.valid, false);
    assert.equal(report.traffic.failed, report.traffic.completed);
    assert.equal(report.k6.metrics.http_req_failed.values?.rate, 0);
  });
  await t.test('one read workload sends correct requests to all three target addresses', async () => {
    const targets = ['api-1', 'api-2', 'api-3'].map((name) => `http://127.0.0.1:${port}/${name}`);
    const { code, report, log } = await run('ok', { BASE_URLS: targets.join(','), RATE: '30' });
    assert.equal(code, 0, log);
    assert.equal(report.valid, true);
    assert.deepEqual(report.config.base_urls, targets);
    const counts = ['api-1', 'api-2', 'api-3'].map((name) => requestsByTarget.get(name) ?? 0);
    assert.ok(counts.every((n) => n > 0));
    assert.ok(Math.max(...counts) - Math.min(...counts) <= 1);
    assert.equal(counts.reduce((sum, n) => sum + n, 0), report.traffic.completed);
  });
  await t.test('HTTP errors fail and remain in the report', async () => {
    const { code, report } = await run('http-error');
    assert.notEqual(code, 0);
    assert.equal(report.valid, false);
    assert.ok(report.traffic.failed > 0);
  });
  await t.test('timeouts fail and are counted separately', async () => {
    const { code, report } = await run('timeout', { REQUEST_TIMEOUT: '100ms' });
    assert.notEqual(code, 0);
    assert.equal(report.valid, false);
    assert.ok(report.traffic.timeouts > 0);
  });
  await t.test('slow successful requests expose the drain and window completion counts', async () => {
    const { code, report, log } = await run('slow');
    assert.equal(code, 0, log);
    assert.equal(report.valid, true);
    assert.ok(report.window.drain_ms !== null && report.window.drain_ms > 0);
    assert.ok(report.traffic.completed_in_window < report.traffic.completed);
    assert.equal(report.window.collection_end_utc, report.window.last_completion_utc);
  });
  await t.test('insufficient VUs fail volume and dropped-iteration checks', async () => {
    const { code, report } = await run('slow', { RATE: '100', PRE_ALLOCATED_VUS: '1' });
    assert.notEqual(code, 0);
    assert.equal(report.valid, false);
    assert.equal(report.checks.volume_matches, false);
    assert.ok(report.traffic.dropped > 0);
  });
});
