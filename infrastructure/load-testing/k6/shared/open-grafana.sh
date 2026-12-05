#!/usr/bin/env bash
# Open a ready Grafana dashboard on the host; allow headless runs to opt out.
set -euo pipefail
if [[ ${OPEN_GRAFANA:-true} != true ]]; then
  exit 0
fi
grafana_url=$1

# Prefer Windows in WSL. A browser failure leaves the printed URL usable.
if command -v wslview >/dev/null 2>&1; then
  wslview "$grafana_url"
elif [[ -n ${WSL_DISTRO_NAME:-} ]] && command -v rundll32.exe >/dev/null 2>&1; then
  rundll32.exe url.dll,FileProtocolHandler "$grafana_url"
elif command -v xdg-open >/dev/null 2>&1; then
  xdg-open "$grafana_url"
elif command -v open >/dev/null 2>&1; then
  open "$grafana_url"
else
  false
fi || printf 'Could not open a browser; use the Grafana URL above.\n'
