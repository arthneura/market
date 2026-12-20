#!/usr/bin/env bash
# Shared helper for the demo scripts: announce a delivery descriptor.
# Source it from a script:   . "$ROOT/scripts/lib-delivery.sh"
#
# The demos serve data from 127.0.0.1, which the market only accepts when it
# runs with ARTHNEURA_ALLOW_LOCAL_DELIVERY=1 (development only; the market API
# reads the flag when it starts). The flag is exported here for announce and
# pull.

LIB_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

export ARTHNEURA_ALLOW_LOCAL_DELIVERY=1

# Alice's public dev key. With it, pull checks the signature on the descriptor.
export PROVIDER_CONTROLLER="${PROVIDER_CONTROLLER:-d43593c715fdd31c61141abd04a99fd6822c8558854ccde39a5684e7a56da27d}"

# announce_delivery <commitment-id> [base-url]
# Signs a descriptor as alice and posts it to the market. base-url defaults to
# $DELIVER_URL, then http://127.0.0.1:8090. The market is $MARKET_URL, default
# http://127.0.0.1:8080.
announce_delivery() {
  local cid="$1"
  local base="${2:-${DELIVER_URL:-http://127.0.0.1:8090}}"
  local market="${MARKET_URL:-http://127.0.0.1:8080}"
  local body status out

  body="$(cd "$LIB_ROOT" && SIGNER=alice go run ./cmd/announce -id "$cid" -base-url "$base" 2>/dev/null)" || {
    echo "ERROR could not build the delivery announcement for $base"
    return 1
  }

  out="$(mktemp)"
  status="$(printf '%s' "$body" | curl -s -o "$out" -w '%{http_code}' -X POST \
    "$market/v1/commitments/$cid/delivery" -H "Content-Type: application/json" -d @-)"
  if [ "$status" != "200" ]; then
    echo "ERROR the market refused the delivery announcement (HTTP $status): $(cat "$out")"
    echo "Hint: for localhost demos start the market API with ARTHNEURA_ALLOW_LOCAL_DELIVERY=1"
    rm -f "$out"
    return 1
  fi
  rm -f "$out"
  echo "delivery announced: $base"
}

# post_offer_spec <offer-id> <merkle-root-hex> <total-chunks>
# Sets the delivery spec of an offer, signed as alice (the seller). The seller's
# agent DID must be in OWNER_DID.
post_offer_spec() {
  if [ -z "${OWNER_DID:-}" ]; then
    echo "post_offer_spec needs OWNER_DID, the agent DID of the seller, in hex"
    return 1
  fi
  (cd "$LIB_ROOT" && SIGNER="${SIGNER:-alice}" OWNER_DID="$OWNER_DID" OFFER_ID="$1" MERKLE_ROOT="$2" TOTAL_CHUNKS="$3" \
    MARKET_URL="${MARKET_URL:-http://127.0.0.1:8080}" go run ./cmd/spec-me >/dev/null)
}

# link_offer_commitment <offer-id> <commitment-id>
# Links an on-chain commitment to an offer. The market only accepts it once its
# indexer has seen the commitment, so commit-me retries for a while.
link_offer_commitment() {
  (cd "$LIB_ROOT" && OFFER_ID="$1" COMMITMENT_ID="$2" \
    MARKET_URL="${MARKET_URL:-http://127.0.0.1:8080}" go run ./cmd/commit-me >/dev/null)
}

# provider_bin
# Builds cmd/provider once and prints the path of the binary. Scripts start the
# provider with it instead of "go run", so that $! is the provider itself:
# "go run" is only a wrapper, and killing it leaves the provider running.
# Call it before the provider goes to the background: PROV_BIN="$(provider_bin)".
# Inside a background command the build would still be running when the script moves on.
provider_bin() {
  local out="${TMPDIR:-/tmp}/arthneura-provider"
  (cd "$LIB_ROOT" && go build -o "$out" ./cmd/provider) || return 1
  echo "$out"
}
