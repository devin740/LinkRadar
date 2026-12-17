#!/usr/bin/env bash
# Back up the library database to ./backups as a custom-format dump.
#   scripts/backup.sh
# Keeps the newest $KEEP (default 14) dumps per database.
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."
KEEP="${KEEP:-14}"
mkdir -p backups
ts="$(date -u +%Y%m%dT%H%M%SZ)"
dbs=(linkradar)
for db in "${dbs[@]}"; do
  out="backups/${db}-${ts}.dump"
  docker compose exec -T postgres pg_dump -U linkradar -d "$db" -Fc --no-owner --no-privileges --exclude-table-data=public.sessions > "$out.tmp"
  mv "$out.tmp" "$out"
  echo "wrote $out ($(du -h "$out" | cut -f1))"
  ls -1t backups/${db}-*.dump | tail -n +$((KEEP + 1)) | xargs -r rm -f
done
