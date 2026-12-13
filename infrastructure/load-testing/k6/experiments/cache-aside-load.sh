#!/usr/bin/env bash
# Measure Cache-Aside with optional singleflight and the saved baseline workload.
set -euo pipefail
cd -- "$(dirname -- "$0")/../../../.."

if [[ $# != 0 ]]; then
  echo 'Usage: APP_REDIS_SINGLEFLIGHT_ENABLED=false REPEATS=5 OPEN_GRAFANA=false bash infrastructure/load-testing/k6/experiments/cache-aside-load.sh' >&2
  exit 2
fi
repeats=${REPEATS:-5}
if [[ ! $repeats =~ ^[1-9][0-9]*$ ]]; then
  echo 'REPEATS must be a positive integer' >&2
  exit 2
fi

# Direct runs preserve the original Cache-Aside experiment by default.
export APP_REDIS_SINGLEFLIGHT_ENABLED=${APP_REDIS_SINGLEFLIGHT_ENABLED:-false}
case "$APP_REDIS_SINGLEFLIGHT_ENABLED" in
  true|false) ;;
  *)
    echo 'APP_REDIS_SINGLEFLIGHT_ENABLED must be true or false' >&2
    exit 2
    ;;
esac

experiment=cache-aside
namespace_prefix=products_benchmark
if [[ $APP_REDIS_SINGLEFLIGHT_ENABLED == true ]]; then
  experiment=cache-aside-singleflight
  namespace_prefix=products_benchmark_singleflight
fi
artifacts_dir="artifacts/$experiment/load"
jq --version >/dev/null

# Pin the saved baseline workload; inherited pilot settings must not change it.
export BASE_URL=http://api:8080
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
export APP_REDIS_SINGLEFLIGHT_LOAD_TIMEOUT=5s

session_id="$(date -u +%Y%m%dT%H%M%SZ)_$(git rev-parse --short HEAD)"
session_dir="$artifacts_dir/$session_id"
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
    session_dir="$artifacts_dir/$session_id"
    mkdir -- "$session_dir"
    cp -- "$dataset_file" "$session_dir/dataset.sql"
  fi
  printf 'Cache-Aside (singleflight=%s) session %s/%s: %s\n' \
    "$APP_REDIS_SINGLEFLIGHT_ENABLED" "$repeat" "$repeats" "$session_dir"
  # A fresh namespace isolates benchmark data without deleting any Redis keys.
  export APP_REDIS_NAMESPACE="${namespace_prefix}_${session_id}_${repeat}"
  printf '# Повтор %s\n\nRedis namespace: `%s`.\nSingleflight: `%s`.\nSingleflight load timeout: `%s`.\n' \
    "$repeat" "$APP_REDIS_NAMESPACE" "$APP_REDIS_SINGLEFLIGHT_ENABLED" "$APP_REDIS_SINGLEFLIGHT_LOAD_TIMEOUT" \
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
    printf '\nCache-Aside (singleflight=%s): repeat %s/%s, %s RPS\n' \
      "$APP_REDIS_SINGLEFLIGHT_ENABLED" "$repeat" "$repeats" "$rate"
    RATE=$rate PRE_ALLOCATED_VUS=$vus \
      bash infrastructure/load-testing/k6/read/run.sh "$session_dir/${rate}rps"
    bash infrastructure/load-testing/k6/shared/export-prometheus.sh "$session_dir/${rate}rps/k6-summary.json"
  done
done
