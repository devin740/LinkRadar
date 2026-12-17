#!/usr/bin/env bash
# Import a trusted LinkRadar custom-format dump into a separate database.
# Keep the old database for rollback. Never restore a dump from an untrusted party.
set -euo pipefail
cd "$(dirname "$0")/.."
umask 077
dump="${1:?usage: scripts/restore.sh <file.dump | admin backup name>}"
if [ ! -f "$dump" ]; then
  name="$(basename "$dump")"
  [[ "$name" =~ ^linkradar-[A-Za-z0-9_-]+\.dump$ ]] || { echo "Invalid backup name" >&2; exit 1; }
  mkdir -p backups
  tmp="$(mktemp backups/.import.XXXXXX)"
  if ! docker compose run --rm --no-deps -T --entrypoint cat migrate "/app/backups/$name" >"$tmp" || [ ! -s "$tmp" ]; then
    rm -f "$tmp"
    exit 1
  fi
  dump="backups/$name"
  ln "$tmp" "$dump" && rm "$tmp" || { rm -f "$tmp"; exit 1; }
fi

pg() { docker compose exec -T postgres "$@"; }
sql() { pg psql -X -U linkradar -v ON_ERROR_STOP=1 -d "$@"; }
stamp="$(date -u +%Y%m%d%H%M%S)_$$"
stage="lr_import_$stamp"
previous="lr_previous_$stamp"
read -r -p "Import trusted backup $dump and switch databases? Type 'restore' to continue: " ok
[ "$ok" = restore ] || { echo "Aborted"; exit 1; }
# A failed import, validation or migration cannot overwrite the current library.
pg pg_restore --list < "$dump" >/dev/null
pg createdb -U linkradar -T template0 "$stage"
stopped=0
cleanup() {
  if [ "$stopped" = 1 ]; then docker compose start web worker || true; fi
  pg dropdb --if-exists -U linkradar "$stage" || true
}
trap cleanup EXIT
pg pg_restore -U linkradar -d "$stage" --single-transaction --no-owner --no-privileges --exit-on-error < "$dump"
sql "$stage" -c 'SELECT count(*) AS resources FROM public.resources' \
  -c 'SELECT count(*) AS administrators FROM public.admin_users' -c 'DELETE FROM public.sessions'
versions="$(sql "$stage" -Atc 'SELECT version FROM public.schema_migrations ORDER BY version')"
[ -n "$versions" ] || { echo "Empty migration history" >&2; exit 1; }
while read -r version; do
  [[ "$version" =~ ^[0-9]+_[a-zA-Z0-9_]+$ && -f "migrations/$version.sql" ]] || {
    echo "Unknown migration. Update the target installation first." >&2; exit 1;
  }
done <<< "$versions"
# Use the service's own credentials, without putting the connection URL on the host command line.
docker compose run --rm --no-deps -T -e "IMPORT_DB=$stage" --entrypoint sh migrate -ec '
  export DATABASE_URL="${DATABASE_URL%/*}/$IMPORT_DB?sslmode=disable"
  exec linkradar migrate
'
stopped=1
docker compose stop web worker
# The two renames either both commit or both roll back. Unexpected clients
# keep the switch from taking place instead of being forcibly disconnected.
sql postgres -1 -c "ALTER DATABASE linkradar RENAME TO $previous" \
  -c "ALTER DATABASE $stage RENAME TO linkradar"
trap - EXIT
echo "Previous database retained as $previous. Check the restored instance before removing it."
docker compose start web worker
for ((attempt=0; attempt<30; attempt++)); do
  if docker compose exec -T web curl -fsS --max-time 3 http://127.0.0.1:8080/readyz >/dev/null 2>&1; then
    echo "Restored. Web is ready. Sign in again with an account from the backup."
    exit 0
  fi
  sleep 2
done
echo "Database switched, but Web is not ready. Inspect docker compose logs web before proceeding." >&2
exit 1
