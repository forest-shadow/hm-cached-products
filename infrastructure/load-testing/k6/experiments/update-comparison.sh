#!/usr/bin/env bash
# Prepare the benchmark stack and run each update strategy once.
set -euo pipefail
cd -- "$(dirname -- "$0")/../../../.."
jq --version >/dev/null

# Both runs use the dedicated benchmark database and identical workload settings.
export APP_POSTGRES_DSN='postgres://postgres:postgres@postgres:5432/products_benchmark?sslmode=disable&connect_timeout=5'
# Baseline must bypass Redis even when caching is enabled in the parent environment.
export APP_REDIS_ADDR=''
export BASE_URL=http://api:8080
export RATE=${RATE:-200}
export PRE_ALLOCATED_VUS=${PRE_ALLOCATED_VUS:-100}
export MEASURE_DURATION=${MEASURE_DURATION:-1m}
run_id="$(date -u +%Y%m%dT%H%M%SZ)_$(git rev-parse --short HEAD)"
comparison_dir="artifacts/baseline/update-comparison/$run_id"
mkdir -p -- "$(dirname -- "$comparison_dir")"
mkdir -- "$comparison_dir" # Preserve previous comparisons, including failed ones.

docker compose run --rm -T benchmark-db
docker compose run --rm --build -T migrate

# Build once, start monitoring and the first strategy, then reuse the same image.
export APP_POSTGRES_PRODUCT_UPDATE_STRATEGY=select_for_update
docker compose up --build -d api postgres-metrics prometheus grafana
grafana_url='http://localhost:13000/d/product-service/product-service?from=now-10m&to=now&refresh=5s&var-database=products_benchmark'
printf 'Grafana: %s\nComparison artifacts: %s\n' "$grafana_url" "$comparison_dir"

for strategy in select_for_update versioned_update; do
  if [[ $strategy != "$APP_POSTGRES_PRODUCT_UPDATE_STRATEGY" ]]; then
    export APP_POSTGRES_PRODUCT_UPDATE_STRATEGY=$strategy
    docker compose up -d --no-deps --force-recreate api
  fi

  # Readiness is checked after each API restart, before preparation or measurement.
  for endpoint in http://localhost:18080/health http://localhost:13000/api/dashboards/uid/product-service; do
    curl --fail --silent --show-error --retry 30 --retry-all-errors \
      --retry-delay 1 --retry-max-time 60 --max-time 3 "$endpoint" >/dev/null
  done
  if [[ $strategy == select_for_update ]]; then
    bash infrastructure/load-testing/k6/shared/open-grafana.sh "$grafana_url"
  fi
  printf '\nUpdate strategy: %s\n' "$strategy"
  docker compose logs --tail=20 api
  UPDATE_STRATEGY="$strategy" \
    bash infrastructure/load-testing/k6/update/run.sh "$comparison_dir/$strategy"
  # Capture the previous API's final scrapes before switching strategies.
  bash infrastructure/load-testing/k6/shared/export-prometheus.sh \
    "$comparison_dir/$strategy/k6-summary.json"
done

printf '\nComparison complete: %s\n' "$comparison_dir"
