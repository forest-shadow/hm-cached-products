#!/usr/bin/env bash
# Export raw Prometheus samples for the measurement window recorded by any k6 workload.
set -euo pipefail
if [[ $# -lt 1 || $# -gt 2 ]]; then
  echo 'Usage: bash export-prometheus.sh <k6-summary.json> [prometheus.json]' >&2
  exit 2
fi
summary=$1
output=${2:-"$(dirname -- "$summary")/prometheus.json"}
if [[ -e $output ]]; then
  echo "Refusing to overwrite $output" >&2
  exit 2
fi

start_utc=$(jq -er '.window.start_utc | strings' "$summary")
end_utc=$(jq -er '.window.collection_end_utc | strings' "$summary")
# Round outwards to whole seconds and include ten seconds of scrape history on each side.
start=$(date -u -d "$start_utc" +%s)
end=$(( $(date -u -d "$end_utc" +%s) + 1 ))
current=$(date -u +%s)
if (( end <= start || end > current + 5 )); then
  echo 'Invalid or future measurement window' >&2
  exit 2
fi
query_end=$((end + 10))
wait_seconds=$((query_end - current))
if (( wait_seconds > 0 )); then
  sleep "$wait_seconds"
fi

endpoint="${PROMETHEUS_URL:-http://localhost:19090}"
endpoint="${endpoint%/}/api/v1/query"
jobs=$(jq -rn --arg jobs "${PROMETHEUS_JOBS:-api|postgres}" '$jobs | tojson')
query="{job=~$jobs}[$((end - start + 20))s]"
mkdir -p -- "$(dirname -- "$output")"
temporary=$(mktemp -d "$(dirname -- "$output")/.prometheus-export.XXXXXX")
trap 'rm -rf -- "$temporary"' EXIT
curl --fail --silent --show-error --max-time 30 --get "$endpoint" \
  --data-urlencode "query=$query" --data-urlencode "time=$query_end" \
  --output "$temporary/response.json"
jq -e '.status == "success" and .data.resultType == "matrix" and (.data.result | length > 0)' \
  "$temporary/response.json" >/dev/null || {
    echo 'Prometheus returned an error or no historical samples' >&2
    exit 1
  }
jq --arg exported_at "$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
  --arg endpoint "$endpoint" --arg query "$query" --argjson time "$query_end" \
  --slurpfile summary "$summary" \
  '{exported_at_utc: $exported_at, window: $summary[0].window,
    request: {endpoint: $endpoint, query: $query, time: $time}, response: .}' \
  "$temporary/response.json" > "$temporary/export.json"
# Publish a complete file atomically; an existing export is never replaced.
ln -- "$temporary/export.json" "$output"
printf 'Prometheus export: %s\n' "$output"
