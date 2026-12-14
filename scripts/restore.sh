#!/usr/bin/env bash
# Restore a library dump made by scripts/backup.sh.
#   scripts/restore.sh backups/linkradar-YYYYmmddTHHMMSSZ.dump
# Stops web/worker, recreates the database, restores, runs migrations (forward-only), restarts.
# The dump must come from the same or an older schema version (see docs/OPERATIONS.md).
set -euo pipefail
cd "$(dirname "$0")/.."
dump="${1:?usage: scripts/restore.sh <dump file | backup name from 管理后台 → 数据备份>}"
if [ ! -f "$dump" ]; then
  # a backup made from the admin page lives in the "backups" volume: copy it out first
  name="$(basename "$dump")"
  mkdir -p backups
  docker compose run --rm --no-deps -T --entrypoint cat migrate "/app/backups/$name" > "backups/$name" 2>/dev/null \
    && [ -s "backups/$name" ] || { rm -f "backups/$name"; echo "no such file: $dump" >&2; exit 1; }
  dump="backups/$name"
  echo "copied $name from the backups volume"
fi
read -r -p "This REPLACES database linkradar with $dump. Type 'restore' to continue: " ok
[ "$ok" = "restore" ] || { echo "aborted"; exit 1; }
docker compose stop web worker
docker compose exec -T postgres psql -U linkradar -d postgres -v ON_ERROR_STOP=1 \
  -c "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname='linkradar' AND pid <> pg_backend_pid()" \
  -c "DROP DATABASE IF EXISTS linkradar" -c "CREATE DATABASE linkradar OWNER linkradar"
docker compose exec -T postgres pg_restore -U linkradar -d linkradar --no-owner --exit-on-error < "$dump"
docker compose run --rm migrate
docker compose start web worker
echo "restored; check: docker compose exec worker linkradar observe --hours 1"
