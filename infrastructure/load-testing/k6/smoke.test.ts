// Runtime contract tests against a local mock, not a performance benchmark.
import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { mkdtemp, readFile, rm } from 'node:fs/promises';
import http from 'node:http';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { test } from 'node:test';
import { PROFILES } from './workload.ts';
import type { Phase, WorkloadProfile } from './workload.ts';
import type { BaselineReport } from './summary.ts';

type MockMode = 'ok' | 'wrong-body' | 'http-error' | 'slow' | 'timeout';

interface RunOverrides {
  PROFILE?: WorkloadProfile;
  PHASE?: Phase;
  RATE?: string;
  PRE_ALLOCATED_VUS?: string;
  REQUEST_TIMEOUT?: string;
}

interface RunResult {
  code: number | null;
  report: BaselineReport;
  log: string;
}

const binary = process.env.K6_BINARY;

test('k6 runtime: profiles, body errors, timeout, drain and insufficient VUs', { skip: !binary }, async (t) => {
  assert.ok(binary);
  const k6Binary = binary;
  const directory = await mkdtemp(join(tmpdir(), 'baseline-k6-'));
  const server = http.createServer((request, response) => {
    const [, mode, , idString, stats] = (request.url ?? '/').split('/');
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
    const child = spawn(k6Binary, ['run', '--quiet', fileURLToPath(new URL('./baseline.ts', import.meta.url))], {
      env: {
        ...process.env, BASE_URL: `http://127.0.0.1:${port}/${mode}`, SUMMARY_PATH: output,
        PHASE: 'measurement', PROFILE: 'mixed', RATE: '20', PRE_ALLOCATED_VUS: '20',
        DURATION: '1s', REQUEST_TIMEOUT: '500ms', GRACEFUL_STOP: '1s', ...overrides,
      },
      stdio: ['ignore', 'pipe', 'pipe'],
    });
    let log = '';
    child.stdout.on('data', (data: Buffer) => { log += data.toString(); });
    child.stderr.on('data', (data: Buffer) => { log += data.toString(); });
    const code = await new Promise<number | null>((resolve, reject) => {
      child.on('error', reject);
      child.on('close', resolve);
    });
    let report: BaselineReport;
    try { report = JSON.parse(await readFile(output, 'utf8')) as BaselineReport; }
    catch (error) { throw new Error(`Missing k6 report: ${log}`, { cause: error }); }
    const markdown = await readFile(output.replace(/\.json$/, '.md'), 'utf8');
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
