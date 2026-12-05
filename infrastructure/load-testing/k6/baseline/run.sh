#!/usr/bin/env bash
# Run the read workload using shared preparation, measurement and report checks.
set -euo pipefail

if [[ $# != 1 ]]; then
  echo 'Usage: bash infrastructure/load-testing/k6/baseline/run.sh artifacts/<stage>/load/<new-run-id>' >&2
  exit 2
fi

export PROFILE=${PROFILE:-mixed}
export GRACEFUL_STOP=${GRACEFUL_STOP:-10s}
source "$(dirname -- "$0")/../shared/run-phases.sh"
run_phases baseline/scenario.ts "$1"
