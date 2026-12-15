#!/usr/bin/env bash
# Compare Redis leases off/on across three independent API processes.
set -euo pipefail
cd -- "$(dirname -- "$0")/../../../.."

if [[ $# != 0 ]]; then
  echo 'Usage: REPEATS=1 bash infrastructure/load-testing/k6/experiments/distributed-lock-load.sh' >&2
  exit 2
fi
repeats=${REPEATS:-1}
if [[ ! $repeats =~ ^[1-9][0-9]*$ ]]; then
  echo 'REPEATS must be a positive integer' >&2
  exit 2
fi
jq --version >/dev/null

# Child read/run.sh and the common phase runner use this same Compose model.
export COMPOSE_FILE=compose.yaml:infrastructure/compose/distributed-lock.yaml
export COMPOSE_PATH_SEPARATOR=:
export BASE_URL=http://api:8080
export BASE_URLS=http://api:8080,http://api-2:8080,http://api-3:8080
export PROMETHEUS_URL=http://localhost:19090
export PROMETHEUS_JOBS='api|postgres'
export APP_POSTGRES_DSN='postgres://postgres:postgres@postgres:5432/products_benchmark?sslmode=disable&connect_timeout=5'
export APP_POSTGRES_PRODUCT_UPDATE_STRATEGY=versioned_update
export APP_REDIS_ADDR=redis:6379
export APP_REDIS_TTL=${APP_REDIS_TTL:-30s}
export APP_REDIS_SINGLEFLIGHT_ENABLED=true

docker compose config --quiet
session_id="$(date -u +%Y%m%dT%H%M%SZ)_$(git rev-parse --short HEAD)"
session_dir="artifacts/distributed-lock/load/$session_id"
mkdir -p -- "$(dirname -- "$session_dir")"
mkdir -- "$session_dir" # Preserve earlier successful and failed comparisons.
commit=$(git rev-parse HEAD)
dirty=false
if [[ -n $(git status --porcelain --untracked-files=normal) ]]; then dirty=true; fi

# Match the other read experiments: restore only the benchmark database once,
# retain an exact dataset snapshot and build the API image once for both modes.
docker compose run --rm -T benchmark-db
docker compose stop api api-2 api-3
docker compose run --rm --build -T migrate -env=none -dir=/migrations -timeout=1m down-to 0
docker compose run --rm -T migrate
dataset_file="$session_dir/dataset.sql"
docker compose exec -T postgres pg_dump -U postgres -d products_benchmark \
  --data-only --table=products --table=product_views --no-owner --no-privileges > "$dataset_file"
docker compose up -d --wait redis
docker compose build api

started=false
cleanup() {
  local exit_code=$?
  trap - EXIT
  if [[ $started == true ]]; then
    # Do not leave extra API processes affecting later single-API benchmarks.
    docker compose rm --force --stop api-2 api-3 || exit_code=1
    docker compose -f compose.yaml up --no-build --no-deps -d prometheus || exit_code=1
  fi
  exit "$exit_code"
}
trap cleanup EXIT

wait_api_targets() {
  local output=$1 attempt
  for ((attempt = 0; attempt < 30; attempt++)); do
    if curl --fail --silent --show-error --max-time 3 \
        http://localhost:19090/api/v1/targets > "$output" 2>/dev/null &&
      jq -e '[.data.activeTargets[] | select(.labels.job == "api")] |
        (sort_by(.labels.instance) | map(.labels.instance) == ["api-2:8080", "api-3:8080", "api:8080"]) and
        all(.[]; .health == "up")' "$output" >/dev/null; then
      return 0
    fi
    sleep 1
  done
  echo 'All three API scrape targets must be up before generating load' >&2
  return 1
}

grafana_url='http://localhost:13000/d/product-service/product-service?from=now-10m&to=now&refresh=5s&var-database=products_benchmark'
printf 'Grafana: %s\n' "$grafana_url"
for ((repeat = 1; repeat <= repeats; repeat++)); do
  if (( repeat > 1 )); then
    session_id="$(date -u +%Y%m%dT%H%M%SZ)_$(git rev-parse --short HEAD)"
    session_dir="artifacts/distributed-lock/load/$session_id"
    mkdir -- "$session_dir"
    cp -- "$dataset_file" "$session_dir/dataset.sql"
  fi
  modes=(off on)
  if (( repeat % 2 == 0 )); then modes=(on off); fi
  for mode in "${modes[@]}"; do
    export APP_REDIS_DISTRIBUTED_LOCK_ENABLED=false
    if [[ $mode == on ]]; then export APP_REDIS_DISTRIBUTED_LOCK_ENABLED=true; fi
    export APP_REDIS_NAMESPACE="distributed_benchmark_${session_id}_${mode}"
    mode_dir="$session_dir/$mode"
    mkdir -- "$mode_dir"
    # Resolve API defaults from Compose; generator settings are in each k6 summary.
    docker compose config --format json | jq --arg commit "$commit" --argjson dirty "$dirty" --argjson repeat "$repeat" --args '
      .services.api.environment as $api |
      {commit: $commit, working_tree_dirty: $dirty, repeat: $repeat, mode_order: $ARGS.positional, api_instances: 3,
       database: "products_benchmark", update_strategy: $api.APP_POSTGRES_PRODUCT_UPDATE_STRATEGY,
       planned_settings: ($api | {
         APP_REDIS_ADDR, APP_REDIS_NAMESPACE, APP_REDIS_TTL, APP_REDIS_STATS_TTL, APP_REDIS_TIMEOUT,
         APP_REDIS_SINGLEFLIGHT_ENABLED, APP_REDIS_SINGLEFLIGHT_LOAD_TIMEOUT,
         APP_REDIS_DISTRIBUTED_LOCK_ENABLED, APP_REDIS_DISTRIBUTED_LOCK_LEASE_TTL,
         APP_REDIS_DISTRIBUTED_LOCK_WAIT_TIMEOUT, APP_REDIS_DISTRIBUTED_LOCK_POLL_INTERVAL
       })}' "${modes[@]}" > "$mode_dir/context.json"
    if [[ $started == false ]]; then
      started=true
      docker compose up --no-build -d api api-2 api-3 postgres-metrics prometheus grafana
    else
      docker compose up --no-build --no-deps --force-recreate -d api api-2 api-3
    fi
    for endpoint in \
      http://localhost:18080/health http://localhost:18081/health http://localhost:18082/health \
      http://localhost:19090/-/ready http://localhost:13000/api/dashboards/uid/product-service; do
      bash infrastructure/load-testing/k6/shared/wait-http.sh "$endpoint"
    done
    wait_api_targets "$mode_dir/prometheus-targets.json"
    docker compose images --format json > "$mode_dir/images.json"
    if (( repeat == 1 )) && [[ $mode == "${modes[0]}" ]]; then
      bash infrastructure/load-testing/k6/shared/open-grafana.sh "$grafana_url"
    fi
    for rate in 20 200; do
      vus=${PRE_ALLOCATED_VUS_20:-20}
      if (( rate == 200 )); then vus=${PRE_ALLOCATED_VUS_200:-40}; fi
      printf '\nDistributed Lock: repeat %s/%s, %s, %s total RPS\n' "$repeat" "$repeats" "$mode" "$rate"
      RATE=$rate PRE_ALLOCATED_VUS=$vus \
        bash infrastructure/load-testing/k6/read/run.sh "$mode_dir/${rate}rps"
      # Export all api instances and postgres before restarting any API.
      bash infrastructure/load-testing/k6/shared/export-prometheus.sh "$mode_dir/${rate}rps/k6-summary.json"
    done
  done
done
printf '\nDistributed Lock comparison complete: %s\n' "$session_dir"
