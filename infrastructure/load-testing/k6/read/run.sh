#!/usr/bin/env bash
# Run the read workload using shared preparation, measurement and report checks.
set -euo pipefail

if [[ $# != 1 ]]; then
  echo 'Usage: bash infrastructure/load-testing/k6/read/run.sh artifacts/<stage>/load/<new-run-id>' >&2
  exit 2
fi

export PROFILE=${PROFILE:-mixed}
export GRACEFUL_STOP=${GRACEFUL_STOP:-10s}
source "$(dirname -- "$0")/../shared/run-phases.sh"
# Do not pass an empty list: the existing single-API default stays unchanged.
if [[ ${BASE_URLS+x} ]]; then
  run_phases read/scenario.ts "$1" -e "BASE_URLS=$BASE_URLS"
else
  run_phases read/scenario.ts "$1"
fi
