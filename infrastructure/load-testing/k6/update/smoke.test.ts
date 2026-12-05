// Runtime contract tests exercise real k6 against a version-aware HTTP mock.
import assert from 'node:assert/strict';
import { mkdtemp, rm, writeFile } from 'node:fs/promises';
import http from 'node:http';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { runK6 } from '../shared/runtime-test.ts';
import { UPDATE_PROFILES } from './workload.ts';
import type { ProductBody } from '../shared/product-response.ts';
import type { UpdateReport } from './summary.ts';

const binary = process.env.K6_BINARY;

test('k6 update runtime: fixtures, real changes, conflicts and failures', { skip: !binary }, async (t) => {
  assert.ok(binary);
  const directory = await mkdtemp(join(tmpdir(), 'update-k6-'));
  const products = new Map<number, ProductBody>();
  let nextId = 100;
  let updateCalls = 0;
  const server = http.createServer(async (request, response) => {
    const [, mode, , idString] = (request.url ?? '/').split('/');
    const id = Number(idString);
    let raw = '';
    for await (const chunk of request) raw += chunk.toString();
    const input = raw ? JSON.parse(raw) as Record<string, unknown> : {};
    const send = (status: number, body?: unknown) => {
      response.writeHead(status, { 'Content-Type': 'application/json' });
      response.end(body === undefined ? undefined : JSON.stringify(body));
    };
    if (request.method === 'POST') {
      const product = { id: nextId++, name: String(input.name), price: Number(input.price), version: 1, updated_at: '2026-12-05T00:00:00Z' };
      products.set(product.id, product);
      send(201, product);
    } else if (request.method === 'DELETE') {
      send(products.delete(id) ? 204 : 404);
    } else if (request.method === 'GET') {
      if (mode === 'read-error') send(500, { code: 'INTERNAL_ERROR' });
      else send(200, products.get(id));
    } else if (request.method === 'PUT') {
      updateCalls++;
      // Delay before matching the version so concurrent attempts can race.
      const finish = () => {
        if (mode === 'timeout') { send(500, { code: 'INTERNAL_ERROR' }); return; }
        if (mode === 'http-error') { send(500, { code: 'INTERNAL_ERROR' }); return; }
        if (mode === 'bad-conflict') { send(409, { code: 'UNRELATED_CONFLICT', message: 'wrong error' }); return; }
        const current = products.get(id);
        assert.ok(current);
        if (current.version !== input.expected_version) {
          send(409, { code: 'PRODUCT_VERSION_CONFLICT', message: 'version conflict' });
          return;
        }
        assert.notEqual(current.name, input.name, 'workload must change a field');
        const updated = {
          ...current, name: String(input.name), price: Number(input.price), version: current.version + 1,
          updated_at: mode === 'earlier-timestamp' ? new Date(Date.parse(current.updated_at) - 3000).toISOString() : current.updated_at,
        };
        products.set(id, updated);
        send(200, mode === 'wrong-body' ? { ...updated, version: updated.version + 1 } : updated);
      };
      if (mode === 'timeout') setTimeout(finish, 250);
      else if (['race', 'slow'].includes(mode)) setTimeout(finish, 80);
      else finish();
    } else send(405);
  });
  await new Promise<void>((resolve, reject) => {
    server.once('error', reject);
    server.listen(0, '127.0.0.1', resolve);
  });
  const address = server.address();
  assert.ok(address && typeof address !== 'string');
  const baseURL = `http://127.0.0.1:${address.port}`;
  t.after(async () => {
    server.closeAllConnections();
    await new Promise<void>((resolve, reject) => server.close((error) => error ? reject(error) : resolve()));
    await rm(directory, { recursive: true, force: true });
  });

  async function run(mode: string, overrides: Record<string, string> = {}, script = new URL('./scenario.ts', import.meta.url)) {
    const result = await runK6<UpdateReport>(binary!, script, join(directory, 'report.json'), {
      BASE_URL: `${baseURL}/${mode}`, UPDATE_STRATEGY: 'versioned_update', PROFILE: 'single_product',
      PHASE: 'measurement', RATE: '40', DURATION: '1s', PRE_ALLOCATED_VUS: '12',
      REQUEST_TIMEOUT: '500ms', GRACEFUL_STOP: '2s', ...overrides,
    });
    assert.equal(products.size, 0, 'teardown must clean up all fixtures');
    assert.ok(result.markdown.startsWith(`# k6 update ${result.report.phase}:`));
    return result;
  }

  await t.test('both strategy labels and all profiles pass with overlapping writes', async () => {
    for (const strategy of ['select_for_update', 'versioned_update']) {
      for (const profile of UPDATE_PROFILES) {
        const { code, report, log } = await run('race', { UPDATE_STRATEGY: strategy, PROFILE: profile });
        assert.equal(code, 0, log);
        assert.equal(report.valid, true, JSON.stringify(report.checks));
        assert.equal(report.config.strategy, strategy);
        // Shared fixtures may legitimately conflict when GET → PUT pairs overlap.
        assert.equal(report.traffic.successes + report.traffic.conflicts, report.traffic.completed);
        assert.equal(report.traffic.errors, 0);
        assert.equal(report.traffic.http_requests, 2 * report.traffic.completed);
        assert.equal(report.latency_ms.put_conflict?.count ?? 0, report.traffic.conflicts);
        if (profile === 'per_vu') {
          assert.equal(report.traffic.conflicts, 0);
          assert.equal(report.latency_ms.put_conflict, null);
        }
      }
    }
  });
  await t.test('wall-clock rollback is diagnosed while monotonic iteration latency stays nonnegative', async () => {
    const wrapper = new URL(`file://${join(directory, 'clock-rollback.js')}`);
    await writeFile(wrapper, `
      export { options, setup, teardown, updateOnce, handleSummary } from ${JSON.stringify(fileURLToPath(new URL('./scenario.ts', import.meta.url)))};
      const realNow = Date.now;
      let calls = 0;
      Date.now = () => realNow() - (calls++ > 0 ? 3000 : 0);
    `);
    const { code, report, log } = await run('ok', {}, wrapper);
    assert.notEqual(code, 0);
    assert.equal(report.valid, false);
    assert.equal(report.checks.clock_stable, false);
    assert.ok(report.traffic.clock_regressions > 0);
    assert.equal(report.traffic.errors, 0);
    assert.ok(report.latency_ms.attempt && report.latency_ms.attempt.min !== undefined && report.latency_ms.attempt.min >= 0);
    assert.match(log, /BENCHMARK_CLOCK_REGRESSION=/);
    assert.doesNotMatch(log, /UPDATE_RESPONSE_ERROR=/);
  });
  await t.test('a timestamp correction does not turn a correctly versioned response into a PUT error', async () => {
    const { code, report, log } = await run('earlier-timestamp');
    assert.equal(code, 0, log);
    assert.equal(report.valid, true);
    assert.equal(report.traffic.errors, 0);
  });
  await t.test('racing writes produce valid 409 results with no retries', async () => {
    const before = updateCalls;
    const { code, report, log } = await run('race');
    assert.equal(code, 0, log);
    assert.equal(report.valid, true);
    assert.ok(report.traffic.successes > 0);
    assert.ok(report.traffic.conflicts > 0);
    assert.ok(report.latency_ms.put_conflict);
    assert.equal(updateCalls - before, report.traffic.completed);
    assert.equal(report.traffic.errors, 0);
  });
  await t.test('private fixtures avoid conflicts even with overlapping writes', async () => {
    const { code, report, log } = await run('race', { PROFILE: 'per_vu' });
    assert.equal(code, 0, log);
    assert.equal(report.valid, true);
    assert.equal(report.traffic.conflicts, 0);
  });
  await t.test('preparation records its own metadata and fresh fixture state', async () => {
    const { code, report, log } = await run('ok', { PHASE: 'preparation' });
    assert.equal(code, 0, log);
    assert.equal(report.valid, true);
    assert.equal(report.phase, 'preparation');
  });
  await t.test('HTTP errors, invalid successes and unrelated 409 responses fail', async () => {
    for (const mode of ['http-error', 'wrong-body', 'bad-conflict', 'read-error']) {
      const { code, report, log } = await run(mode);
      assert.notEqual(code, 0);
      assert.equal(report.valid, false);
      assert.ok(report.traffic.errors > 0);
      assert.match(log, /UPDATE_RESPONSE_ERROR=/);
      if (mode === 'read-error') assert.equal(report.traffic.updates, 0);
    }
  });
  await t.test('timeouts are errors and remain distinct from version conflicts', async () => {
    const { code, report } = await run('timeout', { REQUEST_TIMEOUT: '100ms' });
    assert.notEqual(code, 0);
    assert.equal(report.valid, false);
    assert.ok(report.traffic.timeouts > 0);
  });
  await t.test('drain completions and dropped iterations are reported', async () => {
    const drained = await run('slow');
    assert.equal(drained.code, 0, drained.log);
    assert.ok(drained.report.window.drain_ms !== null && drained.report.window.drain_ms > 0);
    const dropped = await run('slow', { PRE_ALLOCATED_VUS: '1', RATE: '100' });
    assert.notEqual(dropped.code, 0);
    assert.equal(dropped.report.valid, false);
    assert.ok(dropped.report.traffic.dropped > 0);
  });
});
