#!/usr/bin/env bash
# Run inside a fresh, private directory with pgsql/ and a Linux acceptance test binary.
set -euo pipefail
umask 077
[[ "$EUID" != 0 && -x "$PWD/pgsql/bin/initdb" && -x "$PWD/soak.test" && ! -e "$PWD/data" ]]
[[ "$PWD" =~ ^/[[:alnum:]/_.-]+$ && ${#PWD} -lt 80 ]]
export PATH="$PWD/pgsql/bin:$PATH"
export LR_SOAK=${LR_SOAK:-24h}
printf '%s\n' "$$" > supervisor.pid
sha256sum soak.test pgsql/bin/postgres > binaries.sha256
date -u +%FT%TZ > started
initdb --no-sync --locale=C -E UTF8 -D "$PWD/data" -U lrfixture --auth-local=trust --auth-host=reject >init.log
pg_ctl -D "$PWD/data" -l "$PWD/postgres.log" -o "-h '' -k $PWD -p 5452" -w start
pid=""
finish(){
 local result=$?
 trap - EXIT
 if [[ -n "$pid" ]] && kill -0 "$pid" 2>/dev/null; then
  kill -TERM "$pid" 2>/dev/null || true
  wait "$pid" || true
 fi
 pg_ctl -D "$PWD/data" -m fast -w stop || result=1
 date -u +%FT%TZ > ended
 echo "$result" > exit-code
 exit "$result"
}
trap finish EXIT
trap 'exit 130' INT TERM
export TEST_DATABASE_URL="postgres://lrfixture@/postgres?host=$PWD&port=5452&sslmode=disable"
./soak.test -test.v -test.run '^TestIsolatedSoak$' -test.timeout 25h >samples.log 2>&1 &
pid=$!
wait "$pid"
pid=""
grep -q '^--- PASS: TestIsolatedSoak' samples.log
