// Pure workload rules transform inputs into configuration, requests, or
// validation results. No k6 runtime dependencies are needed, so Node tests
// can verify these functions without running the API.

export type Phase = 'preparation' | 'measurement';
export type WorkloadProfile = 'product_only' | 'stats_only' | 'mixed';
export type Route = 'product' | 'stats';
export type Popularity = 'hot' | 'other';
type Environment = Record<string, string | undefined>;
type JsonObject = Record<string, unknown>;

export interface Duration {
  /** Original k6 notation, such as "500ms" or "2m". */
  text: string;
  ms: number;
}

/**
 * Validated settings for scheduling, HTTP requests, and reporting.
 * Both phases use this type; each instance configures one run selected by phase.
 */
export interface Config {
  phase: Phase;
  profile: WorkloadProfile;
  /** Scheduled iterations per second; each sends one GET. */
  rate: number;
  duration: Duration;
  timeout: Duration;
  gracefulStop: Duration;
  /** Normalized HTTP(S) base URL without a trailing slash. */
  baseURL: string;
  summaryPath: string;
  /** Fixed number of preallocated virtual users. */
  vus: number;
  /** Scheduled volume before boundary rounding. */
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

// Accept decimal integers from the environment: invalid configuration
// must stop the run before any requests are generated.
function readPositiveInteger(env: Environment, name: string, fallback: number): number {
  const raw = env[name] ?? String(fallback);
  const value = Number(raw);
  if (!/^\d+$/.test(raw) || !Number.isSafeInteger(value) || value <= 0) {
    throw new Error(`${name} must be a positive safe integer`);
  }
  return value;
}

// Pass the duration text to k6 options; use milliseconds to calculate
// the expected request volume and the report's time boundaries.
export function parseDuration(raw: string, name: string): Duration {
  const match = /^(\d+)(ms|s|m|h)$/.exec(raw);
  const units: Record<string, number> = { ms: 1, s: 1000, m: 60000, h: 3600000 };
  const ms = match ? Number(match[1]) * units[match[2]] : NaN;
  if (!Number.isSafeInteger(ms) || ms <= 0) {
    throw new Error(`${name} must be a positive duration such as 500ms, 30s or 2m`);
  }
  return { text: raw, ms };
}

// Read environment variables, apply defaults, and validate the run settings.
// Return a Config object for one run of the selected phase (preparation or measurement).
// baseline.ts uses it to configure k6 options and HTTP requests; summary.ts uses it
// to validate traffic counts, calculate rates, and include run settings in the report.
// Throw on invalid settings during script initialization, before any requests are sent.
export function readConfig(env: Environment): Config {
  // Reject legacy parameters instead of silently ignoring them: run.sh
  // translates preparation and measurement durations into PHASE and DURATION.
  for (const name of ['WARMUP_DURATION', 'PREPARATION_DURATION', 'MEASURE_DURATION']) {
    if (env[name] !== undefined) {
      throw new Error(`Use PHASE and DURATION instead of ${name}; see README.md`);
    }
  }
  // The phase defines the run's purpose; the profile defines its HTTP request mix.
  const phase = env.PHASE ?? 'measurement';
  if (!['preparation', 'measurement'].includes(phase)) {
    throw new Error('PHASE must be preparation or measurement');
  }
  const profile = env.PROFILE ?? 'mixed';
  if (!(PROFILES as readonly string[]).includes(profile)) {
    throw new Error(`PROFILE must be one of: ${PROFILES.join(', ')}`);
  }
  const rate = readPositiveInteger(env, 'RATE', 20);
  const duration = parseDuration(env.DURATION ?? (phase === 'preparation' ? '10s' : '2m'), 'DURATION');
  const timeout = parseDuration(env.REQUEST_TIMEOUT ?? '5s', 'REQUEST_TIMEOUT');
  const gracefulStop = parseDuration(env.GRACEFUL_STOP ?? '10s', 'GRACEFUL_STOP');
  // Leave time for the HTTP call to finish and its result to be processed
  // after new iteration arrivals stop.
  if (gracefulStop.ms <= timeout.ms) {
    throw new Error('GRACEFUL_STOP must be greater than REQUEST_TIMEOUT');
  }
  // Calculate the scheduled count; verify the generated load using actual
  // counters after the run, rather than relying solely on the configured RATE.
  const expectedRequests = rate * duration.ms / 1000;
  if (expectedRequests < 1 || !Number.isSafeInteger(Math.ceil(expectedRequests))) {
    throw new Error('RATE × DURATION must produce at least one request and fit a safe integer');
  }
  // Resource paths are appended to the base URL. Strip trailing slashes and
  // reject queries or fragments that would change the resulting URL's meaning.
  const baseURL = (env.BASE_URL ?? 'http://api:8080').replace(/\/+$/, '');
  if (!/^https?:\/\/[^\s/?#@:]+(?::\d+)?(?:\/[^\s?#]*)?$/.test(baseURL)) {
    throw new Error('BASE_URL must be an HTTP(S) URL without credentials, query or fragment');
  }
  const summaryPath = env.SUMMARY_PATH ?? 'k6-summary.json';
  if (!summaryPath || ['stdout', 'stderr'].includes(summaryPath)) {
    throw new Error('SUMMARY_PATH must be a file path');
  }
  return {
    phase: phase as Phase,
    profile: profile as WorkloadProfile,
    rate,
    duration,
    timeout,
    gracefulStop,
    baseURL,
    summaryPath,
    vus: readPositiveInteger(env, 'PRE_ALLOCATED_VUS', 20),
    expectedRequests,
  };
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
  const lower = Math.max(1, Math.floor(config.expectedRequests) - 1);
  const upper = Math.ceil(config.expectedRequests) + 1;
  if (!Number.isSafeInteger(upper)) throw new Error('Request count bounds exceed a safe integer');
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
    ? isValidProductBody(body, request.id)
    : isValidStatsBody(body, request.id);
}

function isValidProductBody(body: JsonObject, requestedId: number): boolean {
  return body.id === requestedId &&
    typeof body.name === 'string' && body.name.trim().length > 0 &&
    // Seed data includes an int64 max price that JSON.parse cannot represent exactly.
    // Validate the price's type and sign rather than exact int64 representation.
    typeof body.price === 'number' && Number.isInteger(body.price) && body.price >= 0 &&
    isNonNegativeInteger(body.version) && body.version > 0 &&
    isTimestamp(body.updated_at);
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
