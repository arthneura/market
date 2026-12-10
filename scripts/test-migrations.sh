#!/usr/bin/env bash
# Applies every migration to a throwaway Postgres and checks the delivery
# descriptor columns, constraint and the monotonic-seq update.
# Needs Postgres binaries (macOS: brew install postgresql@16).
# Run from the repo root: bash scripts/test-migrations.sh
set -uo pipefail

PGBIN="${PGBIN:-$(brew --prefix postgresql@16 2>/dev/null)/bin}"
PGDIR=/tmp/migr-pgdata
PGPORT=55433
FAIL=0

if [ ! -x "$PGBIN/initdb" ]; then
  echo "postgres not found: run  brew install postgresql@16"
  exit 1
fi

cleanup() {
  "$PGBIN/pg_ctl" -D "$PGDIR" -m immediate stop >/dev/null 2>&1
  rm -rf "$PGDIR"
}
trap cleanup EXIT

PSQL() {
  "$PGBIN/psql" -h 127.0.0.1 -p "$PGPORT" -U arthneura -d arthneura_market \
    -v ON_ERROR_STOP=1 -q -t -A "$@"
}
check() {
  if [ "$2" = "$3" ]; then
    echo "PASS  $1"
  else
    echo "FAIL  $1 (got '$3', expected '$2')"
    FAIL=1
  fi
}
expect_error() {
  if PSQL -c "$2" >/dev/null 2>&1; then
    echo "FAIL  $1 (statement was accepted)"
    FAIL=1
  else
    echo "PASS  $1"
  fi
}

rm -rf "$PGDIR"
"$PGBIN/initdb" -D "$PGDIR" -U arthneura --auth=trust -E UTF8 --locale=C >/dev/null || { echo "initdb failed"; exit 1; }
"$PGBIN/pg_ctl" -D "$PGDIR" -o "-p $PGPORT -c listen_addresses=127.0.0.1 -c unix_socket_directories=/tmp" \
  -l /tmp/migr-pg.log -w start >/dev/null || { echo "postgres start failed"; cat /tmp/migr-pg.log; exit 1; }
"$PGBIN/createdb" -h 127.0.0.1 -p "$PGPORT" -U arthneura arthneura_market || exit 1

for f in db/migrations/*.sql; do
  PSQL -f "$f" >/dev/null || { echo "FAIL  migration $f"; exit 1; }
done
echo "PASS  all migrations applied"

NEW=db/migrations/014_delivery_descriptor.sql
PSQL -f "$NEW" >/dev/null || { echo "FAIL  $NEW is not idempotent"; exit 1; }
echo "PASS  014 applies a second time without error"

ID="decode(repeat('aa',32),'hex')"
DESC="jsonb_build_object('v', 1, 'method', 'https', 'base_url', 'https://a.example.com', 'seq', 5, 'expires_at', 1796603600)"
SIG="decode(repeat('ab',64),'hex')"

check "delivery columns exist" \
  "delivery_descriptor,delivery_seq,delivery_signature,delivery_updated_at" \
  "$(PSQL -c "SELECT string_agg(column_name, ',' ORDER BY column_name) FROM information_schema.columns WHERE table_name = 'commitments' AND column_name LIKE 'delivery_%'")"
check "old deliver_url column is still there" "1" \
  "$(PSQL -c "SELECT count(*) FROM information_schema.columns WHERE table_name = 'commitments' AND column_name = 'deliver_url'")"

PSQL -c "INSERT INTO commitments (commitment_id) VALUES ($ID)" >/dev/null || { echo "FAIL  cannot insert a bare commitment"; exit 1; }
check "a new commitment starts with seq 0" "0" "$(PSQL -c "SELECT delivery_seq FROM commitments WHERE commitment_id = $ID")"
check "a new commitment starts with no descriptor" "t" "$(PSQL -c "SELECT delivery_descriptor IS NULL FROM commitments WHERE commitment_id = $ID")"

expect_error "descriptor without a signature is rejected" \
  "UPDATE commitments SET delivery_descriptor = $DESC, delivery_seq = 5 WHERE commitment_id = $ID"
expect_error "signature of the wrong length is rejected" \
  "UPDATE commitments SET delivery_descriptor = $DESC, delivery_seq = 5, delivery_signature = decode('aabb','hex') WHERE commitment_id = $ID"
expect_error "seq without a descriptor is rejected" \
  "UPDATE commitments SET delivery_seq = 3 WHERE commitment_id = $ID"
expect_error "descriptor with seq 0 is rejected" \
  "UPDATE commitments SET delivery_descriptor = $DESC, delivery_signature = $SIG WHERE commitment_id = $ID"

PSQL -c "UPDATE commitments SET delivery_descriptor = $DESC, delivery_seq = 5, delivery_signature = $SIG, delivery_updated_at = now() WHERE commitment_id = $ID" >/dev/null \
  || echo "FAIL  a complete announcement was rejected"
check "a complete announcement is accepted" "5" "$(PSQL -c "SELECT delivery_seq FROM commitments WHERE commitment_id = $ID")"

bump() {
  PSQL -c "WITH u AS (UPDATE commitments SET delivery_descriptor = $DESC, delivery_seq = $1, delivery_signature = $SIG, delivery_updated_at = now() WHERE commitment_id = $ID AND delivery_seq < $1 RETURNING 1) SELECT count(*) FROM u"
}
check "an older seq (4) does not update" "0" "$(bump 4)"
check "the same seq (5) does not update" "0" "$(bump 5)"
check "a newer seq (6) updates" "1" "$(bump 6)"

PSQL -c "INSERT INTO commitments (commitment_id, provider) VALUES ($ID, decode('01','hex')) ON CONFLICT (commitment_id) DO UPDATE SET provider = EXCLUDED.provider, updated_at = now()" >/dev/null
check "re-indexing a commitment keeps its delivery data" "6" "$(PSQL -c "SELECT delivery_seq FROM commitments WHERE commitment_id = $ID")"

PSQL -f "$NEW" >/dev/null
check "running 014 again keeps existing data" "6" "$(PSQL -c "SELECT delivery_seq FROM commitments WHERE commitment_id = $ID")"

echo
if [ "$FAIL" = 0 ]; then echo "ALL PASS"; else echo "SOME FAILED"; fi
exit $FAIL
