#!/usr/bin/env bash
# Restore a library dump made by scripts/backup.sh.
#   scripts/restore.sh backups/linkradar-YYYYmmddTHHMMSSZ.dump
# Stops web/worker, recreates the database, restores, runs migrations (forward-only), restarts.
# The dump must come from the same or an older schema version (see docs/OPERATIONS.md).
set -euo pipefail
cd "$(dirname "$0")/.."
dump="${1:?usage: scripts/restore.sh <dump file>}"
[ -f "$dump" ] || { echo "no such file: $dump" >&2; exit 1; }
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
