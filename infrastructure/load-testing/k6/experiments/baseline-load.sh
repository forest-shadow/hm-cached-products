#!/usr/bin/env bash
# Prepare the baseline stack once, then repeat reads at 20 and 200 RPS.
set -euo pipefail
cd -- "$(dirname -- "$0")/../../../.."

if [[ $# != 0 ]]; then
  echo 'Usage: REPEATS=1 PROFILE=mixed MEASURE_DURATION=2m bash infrastructure/load-testing/k6/experiments/baseline-load.sh' >&2
  exit 2
fi
repeats=${REPEATS:-1}
if [[ ! $repeats =~ ^[1-9][0-9]*$ ]]; then
  echo 'REPEATS must be a positive integer' >&2
  exit 2
fi
jq --version >/dev/null

# Migrations and API share a dedicated database; restore its seed once per series.
export APP_POSTGRES_DSN='postgres://postgres:postgres@postgres:5432/products_benchmark?sslmode=disable&connect_timeout=5'
# Baseline must bypass Redis even when caching is enabled in the parent environment.
export APP_REDIS_ADDR=''
export BASE_URL=http://api:8080
unset BASE_URLS # This control measures the existing single-API stack.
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

grafana_url='http://localhost:13000/d/product-service/product-service?from=now-10m&to=now&refresh=5s&var-database=products_benchmark'
printf 'Grafana: %s\n' "$grafana_url"

for ((repeat = 1; repeat <= repeats; repeat++)); do
  # Match Cache-Aside: restart API between repeats, retaining the same data/image.
  if (( repeat > 1 )); then
    session_id="$(date -u +%Y%m%dT%H%M%SZ)_$(git rev-parse --short HEAD)"
    session_dir="artifacts/baseline/load/$session_id"
    mkdir -- "$session_dir"
    docker compose up --no-build --no-deps --force-recreate -d api
  fi
  printf 'Baseline session %s/%s: %s\n' "$repeat" "$repeats" "$session_dir"
  for endpoint in \
    http://localhost:18080/health \
    http://localhost:19090/-/ready \
    http://localhost:13000/api/dashboards/uid/product-service; do
    bash infrastructure/load-testing/k6/shared/wait-http.sh "$endpoint"
  done
  if (( repeat == 1 )); then
    bash infrastructure/load-testing/k6/shared/open-grafana.sh "$grafana_url"
  fi

  # Each level has its own preparation, measurement, report and VU budget.
  # A failed phase or metrics export stops before any subsequent level/repeat.
  for rate in 20 200; do
    vus=${PRE_ALLOCATED_VUS_20:-20}
    if (( rate == 200 )); then vus=${PRE_ALLOCATED_VUS_200:-40}; fi
    printf '\nBaseline: repeat %s/%s, %s RPS\n' "$repeat" "$repeats" "$rate"
    RATE=$rate PRE_ALLOCATED_VUS=$vus \
      bash infrastructure/load-testing/k6/read/run.sh "$session_dir/${rate}rps"
    bash infrastructure/load-testing/k6/shared/export-prometheus.sh "$session_dir/${rate}rps/k6-summary.json"
  done
done
