#!/usr/bin/env bash
# Wait quietly for an HTTP endpoint; report only the final failure.
set -euo pipefail
if [[ $# != 1 ]]; then
  echo 'Usage: bash wait-http.sh <url>' >&2
  exit 2
fi

if error=$(curl --fail --silent --show-error --retry 30 --retry-all-errors \
  --retry-delay 1 --retry-max-time 60 --max-time 3 --output /dev/null "$1" 2>&1); then
  exit 0
else
  exit_code=$?
fi

# curl emits errors for individual retries; retain only the last diagnostic.
printf 'Service unavailable: %s — %s\n' "$1" "${error##*$'\n'}" >&2
exit "$exit_code"
