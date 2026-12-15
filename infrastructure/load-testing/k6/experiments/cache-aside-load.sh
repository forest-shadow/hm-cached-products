#!/usr/bin/env bash
# Measure Cache-Aside without singleflight using the saved baseline workload.
set -euo pipefail
cd -- "$(dirname -- "$0")/../../../.."

if [[ $# != 0 ]]; then
  echo 'Usage: REPEATS=5 OPEN_GRAFANA=false bash infrastructure/load-testing/k6/experiments/cache-aside-load.sh' >&2
  exit 2
fi
repeats=${REPEATS:-5}
if [[ ! $repeats =~ ^[1-9][0-9]*$ ]]; then
  echo 'REPEATS must be a positive integer' >&2
  exit 2
fi

# Keep the original control workload even when the parent enables singleflight.
export APP_REDIS_SINGLEFLIGHT_ENABLED=false
export APP_REDIS_DISTRIBUTED_LOCK_ENABLED=false
jq --version >/dev/null

# Pin the saved baseline workload; inherited pilot settings must not change it.
export BASE_URL=http://api:8080
unset BASE_URLS # Keep the saved single-API baseline workload.
export PROFILE=mixed
export PREPARATION_DURATION=10s
export MEASURE_DURATION=2m
export REQUEST_TIMEOUT=5s
export GRACEFUL_STOP=10s
export APP_POSTGRES_DSN='postgres://postgres:postgres@postgres:5432/products_benchmark?sslmode=disable&connect_timeout=5'
export APP_POSTGRES_PRODUCT_UPDATE_STRATEGY=versioned_update
export APP_REDIS_ADDR=redis:6379
export APP_REDIS_TTL=30s
export APP_REDIS_STATS_TTL=30s
export APP_REDIS_TIMEOUT=100ms

session_id="$(date -u +%Y%m%dT%H%M%SZ)_$(git rev-parse --short HEAD)"
session_dir="artifacts/cache-aside/load/$session_id"
mkdir -p -- "$(dirname -- "$session_dir")"
mkdir -- "$session_dir"

# Restore only the benchmark database, once for the whole series, as in baseline.
docker compose run --rm -T benchmark-db
docker compose stop api
docker compose run --rm --build -T migrate -env=none -dir=/migrations -timeout=1m down-to 0
docker compose run --rm -T migrate
dataset_file="$session_dir/dataset.sql"
docker compose exec -T postgres pg_dump -U postgres -d products_benchmark \
  --data-only --table=products --table=product_views --no-owner --no-privileges \
  > "$dataset_file"
docker compose up -d --wait redis
docker compose build api

grafana_url='http://localhost:13000/d/product-service/product-service?from=now-10m&to=now&refresh=5s&var-database=products_benchmark'
printf 'Grafana: %s\n' "$grafana_url"

for ((repeat = 1; repeat <= repeats; repeat++)); do
  if (( repeat > 1 )); then
    session_id="$(date -u +%Y%m%dT%H%M%SZ)_$(git rev-parse --short HEAD)"
    session_dir="artifacts/cache-aside/load/$session_id"
    mkdir -- "$session_dir"
    cp -- "$dataset_file" "$session_dir/dataset.sql"
  fi
  printf 'Cache-Aside session %s/%s: %s\n' \
    "$repeat" "$repeats" "$session_dir"
  # A fresh namespace isolates benchmark data without deleting any Redis keys.
  export APP_REDIS_NAMESPACE="products_benchmark_${session_id}_${repeat}"
  printf '# Повтор %s\n\nRedis namespace: `%s`.\n' \
    "$repeat" "$APP_REDIS_NAMESPACE" \
    > "$session_dir/README.md"
  if (( repeat == 1 )); then
    docker compose up --no-build -d api postgres-metrics prometheus grafana
  else
    docker compose up --no-build --no-deps --force-recreate -d api
  fi
  for endpoint in \
    http://localhost:18080/health \
    http://localhost:19090/-/ready \
    http://localhost:13000/api/dashboards/uid/product-service; do
    bash infrastructure/load-testing/k6/shared/wait-http.sh "$endpoint"
  done
  docker compose images --format json > "$session_dir/images.json"
  if (( repeat == 1 )); then
    bash infrastructure/load-testing/k6/shared/open-grafana.sh "$grafana_url"
  fi

  for rate in 20 200; do
    vus=20
    if (( rate == 200 )); then vus=40; fi
    printf '\nCache-Aside: repeat %s/%s, %s RPS\n' \
      "$repeat" "$repeats" "$rate"
    RATE=$rate PRE_ALLOCATED_VUS=$vus \
      bash infrastructure/load-testing/k6/read/run.sh "$session_dir/${rate}rps"
    bash infrastructure/load-testing/k6/shared/export-prometheus.sh "$session_dir/${rate}rps/k6-summary.json"
  done
done
