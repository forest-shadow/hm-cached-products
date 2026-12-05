#!/usr/bin/env bash
# Sourced by scenario runners. Share phase execution without choosing a workload.

# Inputs: scenario path under /scripts, artifact directory, phase, duration,
# summary filename, log filename, and any scenario-specific Compose env arguments.
run_phase() {
  local scenario=$1 run_dir=$2 phase=$3 duration=$4 summary=$5 log=$6 exit_code=0
  shift 6

  # Run one phase in a fresh k6 process and retain diagnostics even on failure.
  docker compose run --rm --no-deps -T --user "$(id -u):$(id -g)" \
    -e "PHASE=$phase" -e "DURATION=$duration" -e "PROFILE=$PROFILE" \
    -e "RATE=${RATE:-20}" -e "PRE_ALLOCATED_VUS=${PRE_ALLOCATED_VUS:-20}" \
    -e "REQUEST_TIMEOUT=${REQUEST_TIMEOUT:-5s}" -e "GRACEFUL_STOP=$GRACEFUL_STOP" \
    -e "BASE_URL=${BASE_URL:-http://api:8080}" \
    -e "SUMMARY_PATH=/results/${run_dir#artifacts/}/$summary" \
    "$@" \
    k6 run --quiet "/scripts/$scenario" > "$run_dir/$log" 2>&1 || exit_code=$?

  cat -- "$run_dir/$log"

  # Matching starts/completions is checked in the report, in addition to k6's
  # own thresholds. An invalid preparation must stop before measurement.
  python3 - "$run_dir/$summary" "$phase" "$exit_code" <<'PYTHON'
import json
import sys

path, phase, exit_code = sys.argv[1:]
with open(path) as source:
    report = json.load(source)
if exit_code != "0" or report["phase"] != phase or report["valid"] is not True:
    raise SystemExit(f"Invalid {phase}: k6 exit={exit_code}, checks={report['checks']}; inspect {path}")
PYTHON
}

# Called by each public run.sh with a fixed scenario and optional env arguments.
# PROFILE and GRACEFUL_STOP defaults belong to that scenario's runner.
run_phases() {
  local scenario=$1 run_dir=${2%/}
  shift 2
  cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../../../.."

  if [[ $run_dir != artifacts/* || $run_dir == */../* || $run_dir == */./* || $run_dir == */.. || $run_dir == */. ]]; then
    echo 'Run directory must be a new path under artifacts/ without traversal segments' >&2
    return 2
  fi
  mkdir -p -- "$(dirname -- "$run_dir")"
  mkdir -- "$run_dir" # Refuse to overwrite previous runs, including failed ones.

  local preparation=${PREPARATION_DURATION:-10s} measurement=${MEASURE_DURATION:-2m}
  if [[ $preparation != 0s ]]; then
    run_phase "$scenario" "$run_dir" preparation "$preparation" preparation-summary.json preparation.log "$@"
  fi
  run_phase "$scenario" "$run_dir" measurement "$measurement" k6-summary.json k6.log "$@"
}
