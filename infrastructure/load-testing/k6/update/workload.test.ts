import assert from 'node:assert/strict';
import { test } from 'node:test';
import { isProduct, isUpdatedProduct, isVersionConflict, readUpdateConfig, selectProductIndex, updateInput } from './workload.ts';

const strategy = { UPDATE_STRATEGY: 'versioned_update' };
const product = { id: 8, name: 'fixture', price: 1000, version: 3, updated_at: '2026-12-05T00:00:00Z' };

test('update configuration validates strategy, profile and drain time for two requests', () => {
  for (const env of [{}, { UPDATE_STRATEGY: 'typo' }, { ...strategy, PROFILE: 'mixed' },
    { ...strategy, SHARED_PRODUCTS: '0' }, { ...strategy, REQUEST_TIMEOUT: '5s', GRACEFUL_STOP: '10s' }]) {
    assert.throws(() => readUpdateConfig(env), JSON.stringify(env));
  }
  const config = readUpdateConfig(strategy);
  assert.equal(config.profile, 'single_product');
  assert.equal(config.productCount, 1);
  assert.equal(config.gracefulStop.ms, 15000);
});

test('fixtures are exclusive to VUs or distributed over the shared pool', () => {
  const privateConfig = readUpdateConfig({ ...strategy, PROFILE: 'per_vu', PRE_ALLOCATED_VUS: '12' });
  assert.equal(privateConfig.productCount, 12);
  for (let vu = 1; vu <= 12; vu++) {
    assert.equal(selectProductIndex(privateConfig, 13, vu), vu - 1);
    assert.equal(selectProductIndex(privateConfig, 14, vu), vu - 1);
  }
  const shared = readUpdateConfig({ ...strategy, PROFILE: 'shared_products', SHARED_PRODUCTS: '3' });
  assert.equal(shared.productCount, 3);
  assert.deepEqual(Array.from({ length: 6 }, (_, i) => selectProductIndex(shared, i, 9)), [0, 1, 2, 0, 1, 2]);
  assert.equal(selectProductIndex(readUpdateConfig(strategy), 99, 12), 0);
});

test('an attempted update always changes fields and requires exactly one version increment', () => {
  const input = updateInput(product);
  assert.notEqual(input.name, product.name);
  assert.equal(input.expected_version, 3);
  assert.notEqual(updateInput({ ...product, name: input.name }).name, input.name);
  const updated = { ...product, ...input, version: 4 };
  assert.equal(isUpdatedProduct(updated, product, input), true);
  for (const body of [product, { ...updated, version: 5 }, { ...updated, id: 9 },
    { ...updated, price: 1001 }, { ...updated, name: 'wrong' }, { ...updated, updated_at: 'bad-date' }]) {
    assert.equal(isUpdatedProduct(body, product, input), false);
  }
  assert.equal(isUpdatedProduct({ ...updated, updated_at: '2026-12-04T00:00:00Z' }, product, input), true);
});

test('response validation rejects unsafe values and unrelated conflict bodies', () => {
  assert.equal(isProduct(product, 8), true);
  for (const body of [null, [], {}, { ...product, price: Number.MAX_SAFE_INTEGER + 1 },
    { ...product, version: Number.MAX_SAFE_INTEGER }, { ...product, updated_at: 'bad-date' }]) {
    assert.equal(isProduct(body, 8), false);
  }
  assert.equal(isVersionConflict({ code: 'PRODUCT_VERSION_CONFLICT', message: 'version conflict' }), true);
  assert.equal(isVersionConflict({ code: 'OTHER_ERROR', message: 'conflict' }), false);
  assert.equal(isVersionConflict({ code: 'PRODUCT_VERSION_CONFLICT' }), false);
});
