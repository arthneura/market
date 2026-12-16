#!/usr/bin/env bash
# Runs the delivery API tests against a throwaway Postgres.
# Needs Postgres binaries (macOS: brew install postgresql@16).
# Run from the repo root: bash scripts/test-delivery-api.sh
set -uo pipefail

PGBIN="${PGBIN:-$(brew --prefix postgresql@16 2>/dev/null)/bin}"
PGDIR=/tmp/deliv-pgdata
PGPORT=55434

if [ ! -x "$PGBIN/initdb" ]; then
  echo "postgres not found: run  brew install postgresql@16"
  exit 1
fi

cleanup() {
  "$PGBIN/pg_ctl" -D "$PGDIR" -m immediate stop >/dev/null 2>&1
  rm -rf "$PGDIR"
}
trap cleanup EXIT

rm -rf "$PGDIR"
"$PGBIN/initdb" -D "$PGDIR" -U arthneura --auth=trust -E UTF8 --locale=C >/dev/null || { echo "initdb failed"; exit 1; }
"$PGBIN/pg_ctl" -D "$PGDIR" -o "-p $PGPORT -c listen_addresses=127.0.0.1 -c unix_socket_directories=/tmp" \
  -l /tmp/deliv-pg.log -w start >/dev/null || { echo "postgres start failed"; cat /tmp/deliv-pg.log; exit 1; }
"$PGBIN/createdb" -h 127.0.0.1 -p "$PGPORT" -U arthneura arthneura_market || exit 1

for f in db/migrations/*.sql; do
  "$PGBIN/psql" -h 127.0.0.1 -p "$PGPORT" -U arthneura -d arthneura_market \
    -v ON_ERROR_STOP=1 -q -f "$f" >/dev/null || { echo "migration failed: $f"; exit 1; }
done

export ARTHNEURA_TEST_DSN="postgres://arthneura@127.0.0.1:$PGPORT/arthneura_market?sslmode=disable"
go test ./internal/api/ -run 'TestDelivery|TestStrictOffers|TestSignedClientRequest' -count=1 -v
exit $?
