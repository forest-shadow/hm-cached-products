import assert from 'node:assert/strict';
import { test } from 'node:test';
import { countBounds, expectedCounts, PROFILES, readConfig, selectRequest, isValidResponseBody } from './workload.ts';
import type { Route, WorkloadRequest } from './workload.ts';

test('mixed blocks contain the required route and popularity shares', () => {
  for (let block = 0; block < 6; block++) {
    const counts = { product: 0, stats: 0, hotProduct: 0, hotStats: 0 };
    for (let i = block * 100; i < (block + 1) * 100; i++) {
      const request = selectRequest(i, 'mixed');
      counts[request.route]++;
      if (request.popularity === 'hot') counts[request.route === 'product' ? 'hotProduct' : 'hotStats']++;
    }
    assert.deepEqual(counts, { product: 70, stats: 30, hotProduct: 56, hotStats: 24 });
  }
});

test('all profiles distribute other IDs equally per route over the full cycle', () => {
  for (const profile of PROFILES) {
    const idsByRoute: Record<Route, Partial<Record<number, number>>> = { product: {}, stats: {} };
    for (let i = 0; i < 600; i++) {
      const request = selectRequest(i, profile);
      assert.match(request.path, /^\/products\/[1-7](\/stats\?window=24h)?$/);
      assert.equal(request.popularity === 'hot', request.id === 3);
      if (request.popularity === 'other') {
        const ids = idsByRoute[request.route];
        ids[request.id] = (ids[request.id] ?? 0) + 1;
      }
    }
    for (const ids of Object.values(idsByRoute)) {
      if (Object.keys(ids).length === 0) continue;
      assert.deepEqual(Object.keys(ids).map(Number), [1, 2, 4, 5, 6, 7]);
      assert.equal(new Set(Object.values(ids)).size, 1);
    }
  }
});

test('expected prefix counts agree with generated traffic, including partial cycles', () => {
  for (const profile of PROFILES) {
    for (const n of [0, 1, 2, 19, 99, 100, 599, 600, 601, 2401]) {
      const actual = { requests: n, product: 0, stats: 0, hot: 0 };
      for (let i = 0; i < n; i++) {
        const request = selectRequest(i, profile);
        actual[request.route]++;
        actual.hot += request.popularity === 'hot' ? 1 : 0;
      }
      assert.deepEqual(expectedCounts(n, profile), actual);
    }
  }
});

test('configuration fails early for typos, unsafe values and incompatible timeouts', () => {
  const invalid = [
    { PROFILE: 'mix' }, { PHASE: 'warmup' }, { RATE: '0' }, { RATE: '' },
    { RATE: '2e2' }, { PRE_ALLOCATED_VUS: '-1' }, { RATE: '9007199254740992' },
    { DURATION: '' }, { DURATION: '0s' }, { DURATION: '1m30s' },
    { RATE: '1', DURATION: '1ms' }, { DURATION: '9007199254740992h' },
    { REQUEST_TIMEOUT: '10s', GRACEFUL_STOP: '10s' },
    { BASE_URL: 'http://user:password@api:8080' }, { BASE_URL: 'http://api?x=1' },
    { SUMMARY_PATH: '' }, { SUMMARY_PATH: 'stdout' }, { MEASURE_DURATION: '2m' },
  ];
  for (const env of invalid) assert.throws(() => readConfig(env), JSON.stringify(env));
  const config = readConfig({ PHASE: 'preparation', BASE_URL: 'http://api:8080///' });
  assert.equal(config.duration.ms, 10000);
  assert.equal(config.baseURL, 'http://api:8080');
  assert.deepEqual(countBounds(readConfig({})), {
    lower: expectedCounts(2399, 'mixed'), upper: expectedCounts(2401, 'mixed'),
  });
});

const productRequest: Pick<WorkloadRequest, 'route' | 'id'> = { route: 'product', id: 7 };
const product = {
  id: 7, name: 'High price product', price: 9223372036854775807,
  version: 1, updated_at: '2026-11-28T00:00:00Z',
};

test('product contract catches wrong resources, missing fields and malformed values', () => {
  assert.equal(isValidResponseBody(product, productRequest), true);
  for (const body of [null, [], {}, { ...product, id: 3 }, { ...product, name: '' },
    { ...product, price: '1990' }, { ...product, price: -1 }, { ...product, price: Infinity },
    { ...product, version: 0 }, { ...product, updated_at: null }]) {
    assert.equal(isValidResponseBody(body, productRequest), false);
  }
});

const statsRequest: Pick<WorkloadRequest, 'route' | 'id'> = { route: 'stats', id: 1 };
const emptyStats = {
  product_id: 1, window: '24h', view_count: 0, unique_view_days: 0,
  views_since_update: 0, first_viewed_at: null, last_viewed_at: null,
};
const stats = {
  ...emptyStats, view_count: 3, unique_view_days: 1, views_since_update: 2,
  first_viewed_at: '2026-11-28T00:00:00Z', last_viewed_at: '2026-11-28T01:00:00Z',
};

test('stats contract supports empty aggregates and rejects inconsistent results', () => {
  assert.equal(isValidResponseBody(emptyStats, statsRequest), true);
  assert.equal(isValidResponseBody(stats, statsRequest), true);
  for (const body of [{ ...stats, product_id: 2 }, { ...stats, window: '7d' },
    { ...stats, unique_view_days: 4 }, { ...stats, views_since_update: -1 },
    { ...stats, last_viewed_at: '2026-11-27T00:00:00Z' },
    { ...stats, first_viewed_at: null }, { ...emptyStats, last_viewed_at: undefined }]) {
    assert.equal(isValidResponseBody(body, statsRequest), false);
  }
});
