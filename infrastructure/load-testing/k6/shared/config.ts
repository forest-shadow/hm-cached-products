// Shared configuration for k6 entry points. Keep this module free of k6 imports
// so the same validation can run in Node tests before starting the API.
export type Environment = Record<string, string | undefined>;
export type Phase = 'preparation' | 'measurement';

export interface Duration {
  text: string;
  ms: number;
}

export interface RunConfig {
  phase: Phase;
  /** Iterations per second; a workload defines the requests in one iteration. */
  rate: number;
  duration: Duration;
  timeout: Duration;
  gracefulStop: Duration;
  baseURL: string;
  summaryPath: string;
  vus: number;
  expectedIterations: number;
}

export function readPositiveInteger(env: Environment, name: string, fallback: number): number {
  const raw = env[name] ?? String(fallback);
  const value = Number(raw);
  if (!/^\d+$/.test(raw) || !Number.isSafeInteger(value) || value <= 0) {
    throw new Error(`${name} must be a positive safe integer`);
  }
  return value;
}

export function parseDuration(raw: string, name: string): Duration {
  const match = /^(\d+)(ms|s|m|h)$/.exec(raw);
  const units: Record<string, number> = { ms: 1, s: 1000, m: 60000, h: 3600000 };
  const ms = match ? Number(match[1]) * units[match[2]] : NaN;
  if (!Number.isSafeInteger(ms) || ms <= 0) {
    throw new Error(`${name} must be a positive duration such as 500ms, 30s or 2m`);
  }
  return { text: raw, ms };
}

export function parseBaseURL(raw: string, name = 'BASE_URL'): string {
  const url = raw.replace(/\/+$/, '');
  if (!/^https?:\/\/[^\s/?#@:]+(?::\d+)?(?:\/[^\s?#]*)?$/.test(url)) {
    throw new Error(`${name} must be an HTTP(S) URL without credentials, query or fragment`);
  }
  return url;
}

// requestsPerIteration reserves enough drain time for sequential HTTP calls.
// Warm-up and measurement are still separate processes, selected by PHASE.
export function readRunConfig(env: Environment, requestsPerIteration = 1): RunConfig {
  for (const name of ['WARMUP_DURATION', 'PREPARATION_DURATION', 'MEASURE_DURATION']) {
    if (env[name] !== undefined) throw new Error(`Use PHASE and DURATION instead of ${name}; see README.md`);
  }
  const phase = env.PHASE ?? 'measurement';
  if (!['preparation', 'measurement'].includes(phase)) {
    throw new Error('PHASE must be preparation or measurement');
  }
  const rate = readPositiveInteger(env, 'RATE', 20);
  const duration = parseDuration(env.DURATION ?? (phase === 'preparation' ? '10s' : '2m'), 'DURATION');
  const timeout = parseDuration(env.REQUEST_TIMEOUT ?? '5s', 'REQUEST_TIMEOUT');
  const gracefulStop = parseDuration(env.GRACEFUL_STOP ?? (requestsPerIteration === 1 ? '10s' : '15s'), 'GRACEFUL_STOP');
  if (gracefulStop.ms <= requestsPerIteration * timeout.ms) {
    throw new Error(`GRACEFUL_STOP must be greater than ${requestsPerIteration} × REQUEST_TIMEOUT`);
  }
  const expectedIterations = rate * duration.ms / 1000;
  if (expectedIterations < 1 || !Number.isSafeInteger(Math.ceil(expectedIterations) + 1)) {
    throw new Error('RATE × DURATION must produce at least one iteration and fit safe count bounds');
  }
  const baseURL = parseBaseURL(env.BASE_URL ?? 'http://api:8080');
  const summaryPath = env.SUMMARY_PATH ?? 'k6-summary.json';
  if (!summaryPath || ['stdout', 'stderr'].includes(summaryPath)) {
    throw new Error('SUMMARY_PATH must be a file path');
  }
  return {
    phase: phase as Phase, rate, duration, timeout, gracefulStop, baseURL, summaryPath,
    vus: readPositiveInteger(env, 'PRE_ALLOCATED_VUS', 20), expectedIterations,
  };
}

// Arrival scheduling can differ by one iteration at the duration boundary.
// Dropped iterations are checked separately and are never allowed by this margin.
export function iterationBounds(config: RunConfig): { lower: number; upper: number } {
  return {
    lower: Math.max(1, Math.floor(config.expectedIterations) - 1),
    upper: Math.ceil(config.expectedIterations) + 1,
  };
}
