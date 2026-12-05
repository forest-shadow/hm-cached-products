#!/usr/bin/env bash
# Run the update workload against an API configured with the declared strategy.
set -euo pipefail

if [[ $# != 1 ]]; then
  echo 'Usage: UPDATE_STRATEGY=<strategy> bash infrastructure/load-testing/k6/update/run.sh artifacts/baseline/update-comparison/<new-run-id>' >&2
  exit 2
fi
case "${UPDATE_STRATEGY:-}" in
  select_for_update|versioned_update) ;;
  *) echo 'UPDATE_STRATEGY must match the running API: select_for_update or versioned_update' >&2; exit 2 ;;
esac

export PROFILE=${PROFILE:-single_product}
export GRACEFUL_STOP=${GRACEFUL_STOP:-15s}
source "$(dirname -- "$0")/../shared/run-phases.sh"
run_phases update/scenario.ts "$1" \
  -e "UPDATE_STRATEGY=$UPDATE_STRATEGY" -e "SHARED_PRODUCTS=${SHARED_PRODUCTS:-3}"
