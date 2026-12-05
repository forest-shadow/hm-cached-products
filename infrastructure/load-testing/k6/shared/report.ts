// Shared k6 report primitives; pure functions usable by every workload and Node tests.
/** Available aggregate keys depend on the metric type and summaryTrendStats. */
export type MetricValues = Partial<Record<string, number>>;

export interface SummaryMetric {
  values?: MetricValues;
  thresholds?: Record<string, { ok: boolean }>;
}

export type SummaryMetrics = Record<string, SummaryMetric>;

/** Only metrics are interpreted; other k6 fields are retained as-is. */
export interface K6Summary {
  metrics: SummaryMetrics;
}

/** Unix milliseconds; undefined means the observation was not recorded. */
export interface MeasurementWindow {
  startMs: number | undefined;
  offerEndMs: number | undefined;
  lastCompletionMs: number | undefined;
  collectionEndMs: number | undefined;
}

/** Millisecond aggregates with a separate successful response sample count. */
export interface LatencySummary extends MetricValues {
  count: number;
}

/** k6 writes each string to its destination after handleSummary returns. */
export type SummaryOutput = Record<string, string>;

// Keep JSON, Markdown, console output and final UTC markers consistent.
export function summaryOutput(summaryPath: string, report: unknown, markdown: string, window: unknown): SummaryOutput {
  return {
    [summaryPath]: JSON.stringify(report, null, 2) + '\n',
    [summaryPath.replace(/\.json$/i, '') + '.md']: markdown,
    stdout: `\n${markdown}\nBENCHMARK_WINDOW_FINAL=${JSON.stringify(window)}\n`,
  };
}

// Align Markdown columns so the same table is readable in a plain terminal.
export function formatTable(headers: string[], rows: string[][]): string {
  const widths = headers.map((header, i) => Math.max(header.length, ...rows.map((row) => row[i].length)));
  const line = (row: string[]): string => '| ' + row.map((cell, i) => cell.padEnd(widths[i])).join(' | ') + ' |';
  return [line(headers), line(widths.map((width) => '-'.repeat(width))), ...rows.map(line)].join('\n');
}

// Missing observations must not appear as zero latency or a numeric NaN.
export function formatNumber(value: number | null | undefined): string {
  return value == null || !Number.isFinite(value) ? 'N/A' : value.toFixed(2);
}

// k6 summary structure: each metric name maps to an object with aggregates in values.
export function metricValues(metrics: SummaryMetrics, name: string): MetricValues | undefined {
  return metrics[name]?.values;
}

// Unused counters may be absent, which means zero for counts.
// Timestamps use metricValues directly to preserve missing values.
export function metricCount(metrics: SummaryMetrics, name: string): number {
  return metricValues(metrics, name)?.count ?? 0;
}

// Use Gauge min/max to capture the shared start and latest completion,
// regardless of the order in which observations from different VUs reach the metrics system.
export function readWindow(metrics: SummaryMetrics, durationMs: number): MeasurementWindow {
  const startMs = metricValues(metrics, 'benchmark_scenario_start_ms')?.min;
  const lastCompletionMs = metricValues(metrics, 'benchmark_last_completion_ms')?.max;
  const offerEndMs = startMs === undefined ? undefined : startMs + durationMs;
  const collectionEndMs = lastCompletionMs === undefined || offerEndMs === undefined
    ? undefined
    : Math.max(offerEndMs, lastCompletionMs);

  return { startMs, offerEndMs, lastCompletionMs, collectionEndMs };
}

// Keep missing timestamps as explicit null values; the window check will fail.
export function toUTC(milliseconds: number | undefined): string | null {
  return milliseconds === undefined ? null : new Date(milliseconds).toISOString();
}

// Check every declared threshold result, including submetrics.
// Metrics without thresholds add no constraints to this condition.
export function thresholdsPassed(metrics: SummaryMetrics): boolean {
  return Object.values(metrics).every((metric) =>
    Object.values(metric.thresholds ?? {}).every((threshold) => threshold.ok));
}

// A separate successful response counter provides the Trend sample size.
export function latencySummary(metrics: SummaryMetrics, name: string, samples: number): LatencySummary | null {
  return samples === 0 ? null : { count: samples, ...metricValues(metrics, name) };
}
