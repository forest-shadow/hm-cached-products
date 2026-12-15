// Pure workload rules transform inputs into configuration, requests, or
// validation results. No k6 runtime dependencies are needed, so Node tests
// can verify these functions without running the API.

import { iterationBounds, parseBaseURL, readRunConfig } from '../shared/config.ts';
import type { Environment, RunConfig } from '../shared/config.ts';
import { isProductResponse } from '../shared/product-response.ts';
export { parseDuration } from '../shared/config.ts';
export type { Phase } from '../shared/config.ts';
export type WorkloadProfile = 'product_only' | 'stats_only' | 'mixed';
export type Route = 'product' | 'stats';
export type Popularity = 'hot' | 'other';
type JsonObject = Record<string, unknown>;

/** Shared run settings plus the read workload GET mix and expected volume. */
export interface Config extends RunConfig {
  baseURLs: string[];
  profile: WorkloadProfile;
  expectedRequests: number;
}

/** One request selected from the deterministic workload sequence. */
export interface WorkloadRequest {
  id: number;
  route: Route;
  popularity: Popularity;
  /** Route template used to group HTTP metrics. */
  name: string;
  /** Actual resource path, including query parameters. */
  path: string;
}

/** Route counts sum to requests; hot overlaps both routes. */
export interface TrafficCounts {
  requests: number;
  product: number;
  stats: number;
  hot: number;
}

/** Inclusive count limits used by thresholds and report validation. */
export interface TrafficBounds {
  lower: TrafficCounts;
  upper: TrafficCounts;
}

// IDs match the project seed data. Popularity describes request frequency,
// not whether a product is currently cached.
export const HOT_PRODUCT_ID = 3;
export const OTHER_PRODUCT_IDS = [1, 2, 4, 5, 6, 7];
export const PROFILES: WorkloadProfile[] = ['product_only', 'stats_only', 'mixed'];
const BLOCK_SIZE = 100;
const PERMUTATION_STEP = 37; // Coprime with 100: each slot in the block is visited once.
const PRODUCT_SLOTS = 70;
const HOT_GROUP_SIZE = 5; // Four requests to the hot ID, one to another ID.
const DISTRIBUTION_CYCLE = BLOCK_SIZE * OTHER_PRODUCT_IDS.length;

// Workload-specific validation builds on the common phase and HTTP settings.
export function readConfig(env: Environment): Config {
  const common = readRunConfig(env);
  const profile = env.PROFILE ?? 'mixed';
  if (!(PROFILES as readonly string[]).includes(profile)) {
    throw new Error(`PROFILE must be one of: ${PROFILES.join(', ')}`);
  }
  const baseURLs = env.BASE_URLS === undefined
    ? [common.baseURL]
    : env.BASE_URLS.split(',').map((url) => parseBaseURL(url.trim(), 'BASE_URLS entry'));
  if (new Set(baseURLs).size !== baseURLs.length) {
    throw new Error('BASE_URLS must contain distinct API addresses');
  }
  return { ...common, baseURLs, profile: profile as WorkloadProfile, expectedRequests: common.expectedIterations };
}

// Select by the global iteration, without per-VU connection affinity or an
// additional proxy. RATE remains the total offered RPS across all addresses.
export function selectBaseURL(iteration: number, baseURLs: readonly string[]): string {
  return baseURLs[iteration % baseURLs.length];
}

// The global iteration number produces a reproducible request sequence
// without relying on randomness or the state of an individual VU.
export function selectRequest(iteration: number, profile: WorkloadProfile): WorkloadRequest {
  // Permute 100 slots while preserving exact proportions within each full block.
  const slot = ((iteration % BLOCK_SIZE) * PERMUTATION_STEP) % BLOCK_SIZE;
  const isStatsRequest = profile === 'stats_only' || (profile === 'mixed' && slot >= PRODUCT_SLOTS);
  // In mixed mode, each route has its own slots: products 0–69, stats 0–29.
  // This applies the four-out-of-five rule independently to each route.
  const routeSlot = profile === 'mixed' && isStatsRequest ? slot - PRODUCT_SLOTS : slot;
  const isHotProduct = routeSlot % HOT_GROUP_SIZE !== HOT_GROUP_SIZE - 1;

  // Rotate other IDs between blocks so each appears equally often within
  // each active route over a cycle of 600 iterations.
  const blockNumber = Math.floor(iteration / BLOCK_SIZE);
  const otherProductOrdinal = Math.floor(routeSlot / HOT_GROUP_SIZE);
  const otherProductIndex = (otherProductOrdinal + blockNumber) % OTHER_PRODUCT_IDS.length;
  const id = isHotProduct ? HOT_PRODUCT_ID : OTHER_PRODUCT_IDS[otherProductIndex];

  // name is the template for grouping HTTP metrics; path is the actual resource path.
  return {
    id,
    route: isStatsRequest ? 'stats' : 'product',
    popularity: isHotProduct ? 'hot' : 'other',
    name: isStatsRequest ? '/products/{id}/stats' : '/products/{id}',
    path: isStatsRequest ? `/products/${id}/stats?window=24h` : `/products/${id}`,
  };
}

// Calculate the expected mix of the first N iterations, including partial blocks.
// Profile periodicity limits the calculation to 600 positions even for large N.
export function expectedCounts(iterations: number, profile: WorkloadProfile): TrafficCounts {
  const counts = { requests: iterations, product: 0, stats: 0, hot: 0 };
  const cycles = Math.floor(iterations / DISTRIBUTION_CYCLE);
  const remainder = iterations % DISTRIBUTION_CYCLE;
  // Each position occurs in every full cycle, and possibly once more in the remainder.
  for (let i = 0; i < DISTRIBUTION_CYCLE; i++) {
    const weight = cycles + (i < remainder ? 1 : 0);
    const request = selectRequest(i, profile);
    counts[request.route] += weight;
    if (request.popularity === 'hot') counts.hot += weight;
  }
  return counts;
}

export function countBounds(config: Config): TrafficBounds {
  // Allow for duration boundary effects by rounding the expected count and adding ±1 iteration.
  // Derive route and popularity bounds from the allowed sequence prefix lengths.
  // A separate threshold still forbids dropped_iterations.
  const { lower, upper } = iterationBounds(config);
  return { lower: expectedCounts(lower, config.profile), upper: expectedCounts(upper, config.profile) };
}

// JSON contract primitives: counters must be integers without precision loss,
// and dates must be strings that parse to finite timestamps.
const isObject = (value: unknown): value is JsonObject => value !== null && typeof value === 'object' && !Array.isArray(value);
const isNonNegativeInteger = (value: unknown): value is number =>
  typeof value === 'number' && Number.isSafeInteger(value) && value >= 0;
const isTimestamp = (value: unknown): value is string => typeof value === 'string' && Number.isFinite(Date.parse(value));

// Validate the response shape and its consistency with the requested resource.
// Exact field values and cache freshness require separate functional tests.
export function isValidResponseBody(
  body: unknown,
  request: Pick<WorkloadRequest, 'route' | 'id'>,
): boolean {
  if (!isObject(body)) return false;

  return request.route === 'product'
    ? isProductResponse(body, request.id)
    : isValidStatsBody(body, request.id);
}

function isValidStatsBody(body: JsonObject, requestedId: number): boolean {
  if (body.product_id !== requestedId || body.window !== '24h') return false;

  // Partial aggregates cannot exceed the total view count.
  if (!(isNonNegativeInteger(body.view_count) &&
    isNonNegativeInteger(body.unique_view_days) &&
    isNonNegativeInteger(body.views_since_update) &&
    body.unique_view_days <= body.view_count &&
    body.views_since_update <= body.view_count)) return false;

  // No views is a valid result: counters are zero and timestamps are null.
  if (body.view_count === 0) {
    return body.unique_view_days === 0 && body.views_since_update === 0 &&
      body.first_viewed_at === null && body.last_viewed_at === null;
  }
  // When views exist, require timestamps in chronological order.
  return body.unique_view_days > 0 && isTimestamp(body.first_viewed_at) && isTimestamp(body.last_viewed_at) &&
    Date.parse(body.first_viewed_at) <= Date.parse(body.last_viewed_at);
}
