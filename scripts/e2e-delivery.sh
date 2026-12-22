#!/usr/bin/env bash
# End-to-end check of the delivery descriptor flow with the real binaries:
# a throwaway Postgres, two market APIs (strict, and with the dev flag), the
# provider, announce and pull. Needs Go, python3, curl and the Postgres
# binaries (macOS: brew install postgresql@16).
# Run from the repo root: bash scripts/e2e-delivery.sh
set -uo pipefail
unset ARTHNEURA_ALLOW_LOCAL_DELIVERY PROVIDER_CONTROLLER CHAIN_WS

PGBIN="${PGBIN:-$(brew --prefix postgresql@16 2>/dev/null)/bin}"
WORK=/tmp/e2e-delivery
PGPORT=55435
PROVIDER_PORT=18090
STRICT_PORT=18081
DEV_PORT=18082
FAIL=0
PIDS=""

PROVIDER_URL="http://127.0.0.1:$PROVIDER_PORT"
STRICT="http://127.0.0.1:$STRICT_PORT"
DEV="http://127.0.0.1:$DEV_PORT"

if [ ! -x "$PGBIN/initdb" ]; then
  echo "postgres not found: run  brew install postgresql@16"
  exit 1
fi

cleanup() {
  for p in $PIDS; do
    kill "$p" 2>/dev/null
    wait "$p" 2>/dev/null
  done
  "$PGBIN/pg_ctl" -D "$WORK/pg" -m immediate stop >/dev/null 2>&1
  rm -rf "$WORK"
}
trap cleanup EXIT

PSQL() { "$PGBIN/psql" -h 127.0.0.1 -p "$PGPORT" -U arthneura -d arthneura_market -v ON_ERROR_STOP=1 -q "$@"; }

check() {
  if [ "$2" = "$3" ]; then
    echo "PASS  $1"
  else
    echo "FAIL  $1 (got '$3', expected '$2')"
    FAIL=1
  fi
}

jget() {
  python3 -c "
import sys, json
d = json.load(sys.stdin)
for k in sys.argv[1].split('.'):
    d = d.get(k) if isinstance(d, dict) else None
print('' if d is None else d)
" "$1"
}

post() { curl -s -o "$WORK/body.json" -w "%{http_code}" -X POST "$1" -H "Content-Type: application/json" --data-binary @"$2"; }

wait_for() {
  for i in $(seq 1 40); do
    curl -sf "$1" >/dev/null 2>&1 && return 0
    sleep 0.5
  done
  echo "timed out waiting for $1"
  return 1
}

# pull <id> [ENV=value ...]: prints the exit code, keeps the output for grep.
pull() {
  local id="$1"
  shift
  rm -rf "$WORK/ev"
  env MARKET_URL="$DEV" EVIDENCE_DIR="$WORK/ev" "$@" "$BIN/pull" -id "$id" >"$WORK/pull.out" 2>&1
  echo $?
}
said() { grep -q "$1" "$WORK/pull.out" && echo yes || echo no; }

echo "== build"
rm -rf "$WORK"
mkdir -p "$WORK/bin"
BIN="$WORK/bin"
for c in api provider announce pull spec-me commit-me offer-sign; do
  go build -o "$BIN/$c" "./cmd/$c" || { echo "build failed: $c"; exit 1; }
done
go build -tags fakechain -o "$BIN/pull" ./cmd/pull || { echo "build failed: fake pull"; exit 1; }
go build -o "$BIN/pull-real" ./cmd/pull || { echo "build failed: real pull"; exit 1; }

echo "== postgres"
"$PGBIN/initdb" -D "$WORK/pg" -U arthneura --auth=trust -E UTF8 --locale=C >/dev/null || { echo "initdb failed"; exit 1; }
"$PGBIN/pg_ctl" -D "$WORK/pg" -o "-p $PGPORT -c listen_addresses=127.0.0.1 -c unix_socket_directories=/tmp" \
  -l "$WORK/pg.log" -w start >/dev/null || { echo "postgres start failed"; cat "$WORK/pg.log"; exit 1; }
"$PGBIN/createdb" -h 127.0.0.1 -p "$PGPORT" -U arthneura arthneura_market || exit 1
for f in db/migrations/*.sql; do
  PSQL -f "$f" >/dev/null || { echo "migration failed: $f"; exit 1; }
done

echo "== provider"
DELIVER_ADDR="127.0.0.1:$PROVIDER_PORT" "$BIN/provider" >"$WORK/provider.log" 2>&1 &
PIDS="$PIDS $!"
wait_for "$PROVIDER_URL/root" || { cat "$WORK/provider.log"; exit 1; }
ROOT=$(curl -s "$PROVIDER_URL/root" | jget root)
TOTAL=$(curl -s "$PROVIDER_URL/root" | jget total)
export FAKE_CHAIN_ROOT="$ROOT" FAKE_CHAIN_TOTAL="$TOTAL"

PROVIDER_DID=$(python3 -c "print('a1'*32)")
CONSUMER_DID=$(python3 -c "print('b2'*32)")
C1=$(python3 -c "print('11'*32)")
C2=$(python3 -c "print('22'*32)")
C3=$(python3 -c "print('33'*32)")
C4=$(python3 -c "print('44'*32)")

pubkey_of() {
  ARTHNEURA_ALLOW_LOCAL_DELIVERY=1 SIGNER="$1" "$BIN/announce" -id "$C1" -base-url "$PROVIDER_URL" 2>&1 >/dev/null \
    | sed -n 's/^controller public key: //p'
}
ALICE_PUB=$(pubkey_of alice)
BOB_PUB=$(pubkey_of bob)
if [ -z "$ALICE_PUB" ] || [ -z "$BOB_PUB" ]; then echo "could not read the dev public keys"; exit 1; fi

echo "== seed"
PSQL -c "INSERT INTO agents (did, controller, raw_event, status) VALUES (decode('$PROVIDER_DID','hex'), '$ALICE_PUB', jsonb_build_object('block', 1), 'active')" || exit 1
for id in $C1 $C2 $C3 $C4; do
  PSQL -c "INSERT INTO commitments (commitment_id, provider, consumer, merkle_root, total_chunks, expires_at, block, status, raw_event, metadata) VALUES (decode('$id','hex'), decode('$PROVIDER_DID','hex'), decode('$CONSUMER_DID','hex'), decode('$ROOT','hex'), $TOTAL, 100000, 1, 'acknowledged', jsonb_build_object('block', 1), 'csv.v1')" || exit 1
done

echo "== market APIs"
DB_DSN="postgres://arthneura@127.0.0.1:$PGPORT/arthneura_market?sslmode=disable"
env -u ARTHNEURA_ALLOW_LOCAL_DELIVERY HTTP_ADDR="127.0.0.1:$STRICT_PORT" DATABASE_URL="$DB_DSN" "$BIN/api" >"$WORK/api-strict.log" 2>&1 &
PIDS="$PIDS $!"
ARTHNEURA_ALLOW_LOCAL_DELIVERY=1 HTTP_ADDR="127.0.0.1:$DEV_PORT" DATABASE_URL="$DB_DSN" "$BIN/api" >"$WORK/api-dev.log" 2>&1 &
PIDS="$PIDS $!"
wait_for "$STRICT/health" || { cat "$WORK/api-strict.log"; exit 1; }
wait_for "$DEV/health" || { cat "$WORK/api-dev.log"; exit 1; }

announce_v2() { # signer id seq ttl outfile
  ARTHNEURA_ALLOW_LOCAL_DELIVERY=1 SIGNER="$1" "$BIN/announce" -id "$2" -base-url "$PROVIDER_URL" -seq "$3" -ttl "$4" 2>/dev/null >"$5"
}

echo "== descriptor flow"
announce_v2 alice "$C1" 10 1h "$WORK/c1-seq10.json"
check "strict API refuses a localhost descriptor" 400 "$(post "$STRICT/v1/commitments/$C1/delivery" "$WORK/c1-seq10.json")"
check "dev API accepts it" 200 "$(post "$DEV/v1/commitments/$C1/delivery" "$WORK/c1-seq10.json")"
check "the market serves the descriptor" "$PROVIDER_URL" "$(curl -s "$DEV/v1/commitments/$C1" | jget delivery.descriptor.base_url)"

check "pull with the dev flag and the controller key succeeds" 0 \
  "$(pull "$C1" ARTHNEURA_ALLOW_LOCAL_DELIVERY=1 PROVIDER_CONTROLLER="$ALICE_PUB")"
check "pull fetched the right bytes" "helloworldarth" "$(cat "$WORK/ev/received.bin" 2>/dev/null)"
check "pull used the descriptor" yes "$(said 'descriptor seq=10')"
check "pull without the dev flag refuses a local descriptor" 1 "$(pull "$C1")"
check "  and says the descriptor is invalid" yes "$(said 'invalid delivery descriptor')"
check "pull with the wrong controller key refuses" 1 \
  "$(pull "$C1" ARTHNEURA_ALLOW_LOCAL_DELIVERY=1 PROVIDER_CONTROLLER="$BOB_PUB")"
check "  and says the signature check failed" yes "$(said 'descriptor signature check failed')"
check "pull without a controller key still works" 0 "$(pull "$C1" ARTHNEURA_ALLOW_LOCAL_DELIVERY=1)"
check "  and says the signature was not verified" yes "$(said 'NOT verified')"
check "pull refuses a root the chain does not have" 1 "$(pull "$C1" ARTHNEURA_ALLOW_LOCAL_DELIVERY=1 FAKE_CHAIN_ROOT="$(python3 -c "print('ee'*32)")")"
check "  and says the market does not match" yes "$(said 'market does not match the chain')"
check "pull refuses a chunk count the chain does not have" 1 "$(pull "$C1" ARTHNEURA_ALLOW_LOCAL_DELIVERY=1 FAKE_CHAIN_TOTAL=999)"
check "the real pull refuses when the node is unreachable" 1 "$(env MARKET_URL="$DEV" CHAIN_WS=ws://127.0.0.1:1 EVIDENCE_DIR="$WORK/ev" "$BIN/pull-real" -id "$C1" >"$WORK/pull.out" 2>&1; echo $?)"
check "  and says it cannot verify" yes "$(said 'cannot verify against the chain')"

echo "== replay, wrong signer, unknown commitment"
announce_v2 alice "$C1" 20 1h "$WORK/c1-seq20.json"
check "a newer seq (20) is accepted" 200 "$(post "$DEV/v1/commitments/$C1/delivery" "$WORK/c1-seq20.json")"
check "replaying the older announcement (seq 10) is refused" 409 "$(post "$DEV/v1/commitments/$C1/delivery" "$WORK/c1-seq10.json")"
check "the stored seq is still 20" 20 "$(curl -s "$DEV/v1/commitments/$C1" | jget delivery.descriptor.seq)"
announce_v2 bob "$C1" 30 1h "$WORK/c1-bob.json"
check "a signature from another key is refused" 403 "$(post "$DEV/v1/commitments/$C1/delivery" "$WORK/c1-bob.json")"
OTHER=$(python3 -c "print('99'*32)")
check "an unknown commitment is refused" 404 "$(post "$DEV/v1/commitments/$OTHER/delivery" "$WORK/c1-seq20.json")"

echo "== expiry"
announce_v2 alice "$C3" 1 2s "$WORK/c3.json"
check "a short-lived descriptor is accepted" 200 "$(post "$DEV/v1/commitments/$C3/delivery" "$WORK/c3.json")"
sleep 3
check "pull refuses it once it has expired" 1 "$(pull "$C3" ARTHNEURA_ALLOW_LOCAL_DELIVERY=1 PROVIDER_CONTROLLER="$ALICE_PUB")"
check "  and says it is in the past" yes "$(said 'in the past')"

echo "== the older single-URL route is gone"
printf '%s' "{\"url\":\"$PROVIDER_URL\",\"expires_at\":1,\"signature\":\"00\"}" >"$WORK/legacy.json"
code="$(post "$DEV/v1/commitments/$C2/deliver" "$WORK/legacy.json")"
case "$code" in 404|405) code=gone ;; esac
check "POST /deliver no longer exists" gone "$code"
check "announce refuses to run without -base-url" 1 "$(SIGNER=alice "$BIN/announce" -id "$C2" >/dev/null 2>&1; echo $?)"

echo "== the helper the demo scripts use"

check "the helper's built-in controller key is alice's" "$ALICE_PUB" "$(. scripts/lib-delivery.sh; echo "$PROVIDER_CONTROLLER")"
check "the helper announces a descriptor" "delivery announced: $PROVIDER_URL" \
  "$(. scripts/lib-delivery.sh; MARKET_URL="$DEV" DELIVER_URL="$PROVIDER_URL" announce_delivery "$C4")"
check "the market serves what the helper announced" "$PROVIDER_URL" "$(curl -s "$DEV/v1/commitments/$C4" | jget delivery.descriptor.base_url)"
check "pull works with the helper's settings" 0 "$(pull "$C4" ARTHNEURA_ALLOW_LOCAL_DELIVERY=1 PROVIDER_CONTROLLER="$ALICE_PUB")"

echo "== offers: signed spec and chain-checked commitment"
OEXP=$(( $(date +%s) + 3600 ))
sign() { local who="$1"; shift; SIGNER="$who" "$BIN/offer-sign" "$@" | jget signature; }

PSQL -c "INSERT INTO agents (did, controller, raw_event, status) VALUES (decode('$CONSUMER_DID','hex'), '$BOB_PUB', jsonb_build_object('block', 1), 'active')" || exit 1
STRANGER_DID=$(python3 -c "print('77'*32)")
C5=$(python3 -c "print('55'*32)")
PSQL -c "INSERT INTO commitments (commitment_id, provider, consumer, merkle_root, total_chunks, expires_at, block, status, raw_event, metadata) VALUES (decode('$C5','hex'), decode('$PROVIDER_DID','hex'), decode('$STRANGER_DID','hex'), decode('$ROOT','hex'), $TOTAL, 100000, 1, 'acknowledged', jsonb_build_object('block', 1), 'csv.v1')" || exit 1

LSIG=$(sign alice -action listing -did "$PROVIDER_DID" -title "e2e offers" -schema csv.v1 -price 1000 -exp "$OEXP")
printf '%s' "{\"seller_did\":\"$PROVIDER_DID\",\"title\":\"e2e offers\",\"schema\":\"csv.v1\",\"price\":1000,\"expires_at\":$OEXP,\"signature\":\"$LSIG\"}" > "$WORK/listing.json"
post "$DEV/v1/listings" "$WORK/listing.json" >/dev/null
LID=$(jget id < "$WORK/body.json")
OSIG=$(sign bob -action create -id "$LID" -did "$CONSUMER_DID" -price 1000 -exp "$OEXP")
printf '%s' "{\"listing_id\":$LID,\"from_did\":\"$CONSUMER_DID\",\"to_did\":\"$PROVIDER_DID\",\"price\":1000,\"expires_at\":$OEXP,\"signature\":\"$OSIG\"}" > "$WORK/offer.json"
post "$DEV/v1/offers" "$WORK/offer.json" >/dev/null
OID=$(jget id < "$WORK/body.json")
ASIG=$(sign alice -action accept -id "$OID" -did "$PROVIDER_DID" -price 1000 -exp "$OEXP")
printf '%s' "{\"did\":\"$PROVIDER_DID\",\"price\":1000,\"expires_at\":$OEXP,\"signature\":\"$ASIG\"}" > "$WORK/accept.json"
check "the seller accepts the offer" 200 "$(post "$DEV/v1/offers/$OID/accept" "$WORK/accept.json")"

printf '%s' "{\"merkle_root\":\"$ROOT\",\"total_chunks\":$TOTAL,\"expires_in_blocks\":1000}" > "$WORK/unsigned-spec.json"
check "an unsigned spec is refused" 400 "$(post "$DEV/v1/offers/$OID/spec" "$WORK/unsigned-spec.json")"

spec_rc() {
  env OWNER_DID="$PROVIDER_DID" SIGNER="$1" OFFER_ID="$OID" MERKLE_ROOT="$ROOT" TOTAL_CHUNKS="$TOTAL" MARKET_URL="$DEV" "$BIN/spec-me" >"$WORK/spec.out" 2>&1
  echo $?
}
check "spec-me signed with the consumer's key is refused" 1 "$(spec_rc bob)"
check "spec-me signed with the seller's key is accepted" 0 "$(spec_rc alice)"
check "the stamp says the commitment is not linked yet" "commitment not linked" "$(curl -s "$DEV/v1/offers/$OID/stamp" | jget reason)"

commit_rc() {
  env OFFER_ID="$OID" COMMITMENT_ID="$1" MARKET_URL="$DEV" "$BIN/commit-me" >"$WORK/commit.out" 2>&1
  echo $?
}
check "commit-me refuses a commitment between other parties" 1 "$(commit_rc "$C5")"
check "commit-me links the real commitment" 0 "$(commit_rc "$C1")"
check "the stamp is ready" True "$(curl -s "$DEV/v1/offers/$OID/stamp" | jget ready)"
check "linking the same commitment again is fine" 0 "$(commit_rc "$C1")"
check "linking a different commitment is refused" 1 "$(commit_rc "$C2")"

echo
if [ "$FAIL" = 0 ]; then echo "ALL PASS"; else echo "SOME FAILED"; fi
exit $FAIL
