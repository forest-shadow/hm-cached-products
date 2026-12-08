#!/usr/bin/env bash
# Prepare the local pilot stack, open Grafana, and delegate the load to run.sh.

# Stop the workflow if stack preparation, readiness checks, or the load run fails.
set -euo pipefail
# Resolve Compose configuration and artifact paths from the repository root.
cd -- "$(dirname -- "$0")/../../../.."
jq --version >/dev/null

# Use the same dedicated database for migrations and the API.
export APP_POSTGRES_DSN='postgres://postgres:postgres@postgres:5432/products_benchmark?sslmode=disable&connect_timeout=5'
# Baseline must bypass Redis even when caching is enabled in the parent environment.
export APP_REDIS_ADDR=''
# Create the benchmark database if missing and apply migrations, retaining existing data.
docker compose run --rm -T benchmark-db
docker compose run --rm --build -T migrate
# Build the current API and start monitoring; leave the stack running for later inspection.
docker compose up --build -d api postgres-metrics prometheus grafana

# Require a responsive API and provisioned Grafana dashboard before generating load.
# Abort preparation if either endpoint remains unavailable after the bounded retries.
for endpoint in http://localhost:18080/health http://localhost:13000/api/dashboards/uid/product-service; do
  curl --fail --silent --show-error --retry 30 --retry-all-errors \
    --retry-delay 1 --retry-max-time 60 --max-time 3 "$endpoint" >/dev/null
done

# Show recent activity for the benchmark database with automatic dashboard refresh.
grafana_url='http://localhost:13000/d/product-service/product-service?from=now-5m&to=now&refresh=5s&var-database=products_benchmark'
printf 'Grafana: %s\n' "$grafana_url"

bash infrastructure/load-testing/k6/shared/open-grafana.sh "$grafana_url"

# Identify this pilot by UTC time and source commit; run.sh reserves its output directory.
run_id="$(date -u +%Y%m%dT%H%M%SZ)_$(git rev-parse --short HEAD)_pilot"
# Delegate phase execution, report validation, and artifact storage to run.sh.
# Inherit workload settings from the environment, with a one-minute pilot measurement.
MEASURE_DURATION="${MEASURE_DURATION:-1m}" \
  bash infrastructure/load-testing/k6/read/run.sh "artifacts/baseline/pilot/$run_id"
bash infrastructure/load-testing/k6/shared/export-prometheus.sh \
  "artifacts/baseline/pilot/$run_id/k6-summary.json"
