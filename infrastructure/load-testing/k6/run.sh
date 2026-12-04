#!/usr/bin/env bash
# Run preparation and measurement separately; preserve failed phase artifacts.

# Stop the workflow when orchestration or report validation fails.
set -euo pipefail
# Resolve artifact paths and Compose configuration from the repository root.
cd -- "$(dirname -- "$0")/../../.."

# Require a run directory under artifacts/ and reject paths with traversal segments.
if [[ $# != 1 || $1 != artifacts/* || $1 == */../* || $1 == */./* || $1 == */.. || $1 == */. ]]; then
  echo 'Usage: bash infrastructure/load-testing/k6/run.sh artifacts/<stage>/load/<new-run-id>' >&2
  exit 2
fi
# Reserve a new directory for this run's artifacts, preserving all previous runs.
run_dir=${1%/}
mkdir -p -- "$(dirname -- "$run_dir")"
mkdir -- "$run_dir" # Refuse to overwrite any existing run, even a failed one.

# Shared workload settings and phase durations, overridable through the environment.
profile=${PROFILE:-mixed}
rate=${RATE:-20}
vus=${PRE_ALLOCATED_VUS:-20}
preparation=${PREPARATION_DURATION:-10s}
measurement=${MEASURE_DURATION:-2m}

# Run one phase to completion, display its log, and validate its result.
# Inputs: phase name, duration, JSON report filename, and log filename.
run_phase() {
  local phase=$1 duration=$2 summary=$3 log=$4 exit_code=0

  # Start a fresh k6 process with phase-specific and shared settings passed through
  # the environment; readConfig() builds its configuration during initialization.
  # Keep the API running independently and write artifacts as the calling user.
  # Preserve the command's exit status so failed runs can still be inspected.
  docker compose run --rm --no-deps -T --user "$(id -u):$(id -g)" \
    -e "PHASE=$phase" -e "DURATION=$duration" -e "PROFILE=$profile" \
    -e "RATE=$rate" -e "PRE_ALLOCATED_VUS=$vus" \
    -e "REQUEST_TIMEOUT=${REQUEST_TIMEOUT:-5s}" -e "GRACEFUL_STOP=${GRACEFUL_STOP:-10s}" \
    -e "BASE_URL=${BASE_URL:-http://api:8080}" \
    -e "SUMMARY_PATH=/results/${run_dir#artifacts/}/$summary" \
    k6 run --quiet /scripts/baseline.ts > "$run_dir/$log" 2>&1 || exit_code=$?

  # Display the saved log after completion, including diagnostics from failed runs.
  cat -- "$run_dir/$log"

  # Require both a successful exit status and a readable report for this phase.
  # The report's valid flag includes checks across metrics, such as matching start
  # and completion counts. Failed validation stops the workflow before the next phase.
  python3 - "$run_dir/$summary" "$phase" "$exit_code" <<'PY'
import json
import sys

path, phase, exit_code = sys.argv[1:]
with open(path) as source:
    report = json.load(source)
if exit_code != "0" or report["phase"] != phase or report["valid"] is not True:
    raise SystemExit(f"Invalid {phase}: k6 exit={exit_code}, checks={report['checks']}; inspect {path}")
PY
}

# Complete and validate preparation before measurement; 0s disables preparation.
if [[ $preparation != 0s ]]; then
  run_phase preparation "$preparation" preparation-summary.json preparation.log
fi
run_phase measurement "$measurement" k6-summary.json k6.log
