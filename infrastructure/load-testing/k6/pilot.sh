#!/usr/bin/env bash
# Prepare the local pilot stack, open Grafana, and delegate the load to run.sh.

# Stop the workflow if stack preparation, readiness checks, or the load run fails.
set -euo pipefail
# Resolve Compose configuration and artifact paths from the repository root.
cd -- "$(dirname -- "$0")/../../.."

# Use the same dedicated database for migrations and the API.
export APP_POSTGRES_DSN='postgres://postgres:postgres@postgres:5432/products_benchmark?sslmode=disable&connect_timeout=5'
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

# Open the host browser, preferring Windows in WSL; allow headless runs to opt out.
# A browser launch failure leaves the printed URL available and does not stop the pilot.
if [ "${OPEN_GRAFANA:-true}" = true ]; then
  if command -v wslview >/dev/null 2>&1; then
    wslview "$grafana_url"
  elif [ -n "${WSL_DISTRO_NAME:-}" ] && command -v rundll32.exe >/dev/null 2>&1; then
    rundll32.exe url.dll,FileProtocolHandler "$grafana_url"
  elif command -v xdg-open >/dev/null 2>&1; then
    xdg-open "$grafana_url"
  elif command -v open >/dev/null 2>&1; then
    open "$grafana_url"
  else
    false
  fi || printf 'Could not open a browser; use the Grafana URL above.\n'
fi

# Identify this pilot by UTC time and source commit; run.sh reserves its output directory.
run_id="$(date -u +%Y%m%dT%H%M%SZ)_$(git rev-parse --short HEAD)_pilot"
# Delegate phase execution, report validation, and artifact storage to run.sh.
# Inherit workload settings from the environment, with a one-minute pilot measurement.
MEASURE_DURATION="${MEASURE_DURATION:-1m}" \
  bash infrastructure/load-testing/k6/run.sh "artifacts/baseline/pilot/$run_id"
