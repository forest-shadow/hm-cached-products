#!/usr/bin/env bash
# Prepare the baseline stack once, then measure reads at 20 and 200 RPS.
set -euo pipefail
cd -- "$(dirname -- "$0")/../../../.."

if [[ $# != 0 ]]; then
  echo 'Usage: PROFILE=mixed MEASURE_DURATION=2m bash infrastructure/load-testing/k6/experiments/baseline-load.sh' >&2
  exit 2
fi
jq --version >/dev/null

# Migrations and API share a dedicated database; each session restores its seed.
export APP_POSTGRES_DSN='postgres://postgres:postgres@postgres:5432/products_benchmark?sslmode=disable&connect_timeout=5'
# Baseline must bypass Redis even when caching is enabled in the parent environment.
export APP_REDIS_ADDR=''
export BASE_URL=http://api:8080
export PROFILE=${PROFILE:-mixed}
export PREPARATION_DURATION=${PREPARATION_DURATION:-10s}
export MEASURE_DURATION=${MEASURE_DURATION:-2m}

# Reserve the session before preparing the stack; never append to an existing session.
session_id="$(date -u +%Y%m%dT%H%M%SZ)_$(git rev-parse --short HEAD)"
session_dir="artifacts/baseline/load/$session_id"
mkdir -p -- "$(dirname -- "$session_dir")"
mkdir -- "$session_dir"

docker compose run --rm -T benchmark-db
# Stop API traffic before rolling back and reapplying the benchmark migrations.
# down-to 0 also works for a newly created database with no applied migrations.
docker compose stop api
docker compose run --rm --build -T migrate -env=none -dir=/migrations -timeout=1m down-to 0
docker compose run --rm -T migrate
docker compose up --build -d api postgres-metrics prometheus grafana

# Wait for the API and monitoring before delegating preparation and measurement.
for endpoint in \
  http://localhost:18080/health \
  http://localhost:19090/-/ready \
  http://localhost:13000/api/dashboards/uid/product-service; do
  curl --fail --silent --show-error --retry 30 --retry-all-errors \
    --retry-delay 1 --retry-max-time 60 --max-time 3 "$endpoint" >/dev/null
done

grafana_url='http://localhost:13000/d/product-service/product-service?from=now-10m&to=now&refresh=5s&var-database=products_benchmark'
printf 'Grafana: %s\nBaseline session: %s\n' "$grafana_url" "$session_dir"
bash infrastructure/load-testing/k6/shared/open-grafana.sh "$grafana_url"

# Each level has its own preparation, measurement, report and VU budget.
# A failed preparation or measurement stops the session before the next level.
printf '\nBaseline: 20 RPS\n'
RATE=20 PRE_ALLOCATED_VUS="${PRE_ALLOCATED_VUS_20:-20}" \
  bash infrastructure/load-testing/k6/read/run.sh "$session_dir/20rps"
bash infrastructure/load-testing/k6/shared/export-prometheus.sh "$session_dir/20rps/k6-summary.json"

printf '\nBaseline: 200 RPS\n'
RATE=200 PRE_ALLOCATED_VUS="${PRE_ALLOCATED_VUS_200:-40}" \
  bash infrastructure/load-testing/k6/read/run.sh "$session_dir/200rps"
bash infrastructure/load-testing/k6/shared/export-prometheus.sh "$session_dir/200rps/k6-summary.json"
