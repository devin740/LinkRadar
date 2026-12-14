#!/usr/bin/env bash
# Long-running observation: append an hourly JSON snapshot to ./observe/report-<date>.jsonl and
# print the human report. Run from cron, e.g.:
#   0 * * * * cd /opt/LinkRadar && scripts/observe.sh >/dev/null 2>&1
# Summarise later with: scripts/observe.sh --summary
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p observe
if [ "${1:-}" = "--summary" ]; then
  docker compose exec -T worker linkradar observe --hours "${HOURS:-168}"
  exit 0
fi
docker compose exec -T worker linkradar observe --hours 1 --json >> "observe/report-$(date -u +%Y%m%d).jsonl"
find observe -name 'report-*.jsonl' -mtime +60 -delete
docker compose exec -T worker linkradar observe --hours 24
