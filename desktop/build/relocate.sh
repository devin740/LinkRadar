#!/usr/bin/env bash
# Prevent resolving libpq from the build directory after installation.
set -euo pipefail
root=${1:?PostgreSQL prefix required}
while IFS= read -r -d '' p; do
 if [[ "$(file -b "$p")" = ELF* ]]; then
  if [[ "$p" = "$root"/bin/* ]]; then rpath='$ORIGIN/../lib'; else rpath='$ORIGIN:$ORIGIN/..'; fi
  patchelf --set-rpath "$rpath" "$p"
 fi
done < <(find "$root/bin" "$root/lib" -type f -print0)
for tool in initdb postgres pg_ctl pg_dump pg_restore pg_isready; do
 "$root/bin/$tool" --version
done
