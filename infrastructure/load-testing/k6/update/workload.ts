// Pure rules for the GET → PUT workload; no k6 runtime dependencies.
import { readPositiveInteger, readRunConfig } from '../shared/config.ts';
import type { Environment, Phase, RunConfig } from '../shared/config.ts';
import { isProductResponse } from '../shared/product-response.ts';
import type { ProductBody } from '../shared/product-response.ts';

export const UPDATE_PROFILES = ['single_product', 'shared_products', 'per_vu'] as const;
export type UpdateProfile = typeof UPDATE_PROFILES[number];
export type UpdateStrategy = 'select_for_update' | 'versioned_update';

export interface UpdateConfig extends RunConfig {
  profile: UpdateProfile;
  strategy: UpdateStrategy;
  productCount: number;
}

export interface UpdateInput {
  name: string;
  price: number;
  expected_version: number;
}

export function readUpdateConfig(env: Environment): UpdateConfig {
  const common = readRunConfig(env, 2);
  const strategy = env.UPDATE_STRATEGY;
  if (strategy !== 'select_for_update' && strategy !== 'versioned_update') {
    throw new Error('UPDATE_STRATEGY must match the running API: select_for_update or versioned_update');
  }
  const profile = env.PROFILE ?? 'single_product';
  if (!(UPDATE_PROFILES as readonly string[]).includes(profile)) {
    throw new Error(`PROFILE must be one of: ${UPDATE_PROFILES.join(', ')}`);
  }
  const sharedCount = readPositiveInteger(env, 'SHARED_PRODUCTS', 3);
  return {
    ...common, strategy, profile: profile as UpdateProfile,
    productCount: profile === 'per_vu' ? common.vus : profile === 'single_product' ? 1 : sharedCount,
  };
}

// VUs run one iteration at a time: an exclusive fixture per VU avoids conflicts.
// Shared profiles rotate by global iteration, independently of VU scheduling.
export function selectProductIndex(config: UpdateConfig, iteration: number, vuId: number): number {
  return config.profile === 'per_vu' ? vuId - 1 : iteration % config.productCount;
}

// Fixtures have small prices; reject unsafe values before reflecting JSON into PUT.
export function isProduct(body: unknown, id?: number): body is ProductBody {
  if (body === null || typeof body !== 'object') return false;
  const value = body as ProductBody;
  return Number.isSafeInteger(value.id) && value.id > 0 &&
    Number.isSafeInteger(value.price) && Number.isSafeInteger(value.version + 1) &&
    isProductResponse(body, id ?? value.id);
}

// Always change a field, including when a previous run used the same fixture.
// Different VUs proposing the same next value must still conflict on stale versions.
export function updateInput(current: ProductBody): UpdateInput {
  const name = `k6-update-version-${current.version + 1}`;
  return {
    name: current.name === name ? `${name}-changed` : name,
    price: current.price,
    expected_version: current.version,
  };
}

export function isUpdatedProduct(body: unknown, current: ProductBody, input: UpdateInput): boolean {
  // Wall clocks can be corrected backwards; the version establishes update order.
  return isProduct(body, current.id) && body.name === input.name && body.price === input.price &&
    body.version === current.version + 1;
}

// k6 measures iteration_duration with Go's monotonic clock. Select the scenario
// to exclude setup/teardown, and optionally select the outcome set at iteration end.
export function attemptDurationMetric(phase: Phase, outcome?: 'success' | 'conflict'): string {
  return `iteration_duration{scenario:${phase}${outcome ? `,outcome:${outcome}` : ''}}`;
}

export function isVersionConflict(body: unknown): boolean {
  if (body === null || typeof body !== 'object') return false;
  const error = body as Record<string, unknown>;
  return error.code === 'PRODUCT_VERSION_CONFLICT' && typeof error.message === 'string' && error.message.length > 0;
}
