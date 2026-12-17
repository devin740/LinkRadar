#!/usr/bin/env bash
# Allocate a combined 80% of Docker's CPU count. Preserve explicit per-service limits.
set -euo pipefail
cores=${1:-$(docker info --format '{{.NCPU}}' 2>/dev/null || echo 1)}
[[ "$cores" =~ ^[1-9][0-9]*$ ]] || exit 1
for entry in PG:42 WORKER:19 WEB:10 BROWSER:9; do
  key="LR_CPUS_${entry%:*}"
  value=$((cores * ${entry#*:}))
  printf '%s=%d.%02d\n' "$key" "$((value/100))" "$((value%100))"
done
