# Delivery

How a provider tells the world where a commitment's bytes can be fetched, and how a consumer fetches and checks them.

The market stores and relays this announcement. It never fetches the data, never holds keys or funds, and never decides a dispute.

## The delivery descriptor (v1)

A small JSON document the provider signs:

```json
{"v":1,"method":"https","base_url":"https://provider.example.com","seq":1796988941,"expires_at":1796992541}
```

| Field | Rule |
| --- | --- |
| `v` | Must be `1`. |
| `method` | `https`. `http` is accepted only with the dev flag (see below). |
| `base_url` | Starts with `method://`. Lowercase host. A public host only: no `localhost`, no loopback, private, link-local, carrier-grade NAT or multicast address, no numeric spellings such as `0x7f.0.0.1` or `2130706433`, no single-label name and no `.local`, `.internal`, `.lan` or `.home.arpa` name. Optional port (1-65535) and path; the path must not end in `/` or contain `.` or `..`. No credentials, query or fragment. At most 2048 bytes. |
| `seq` | Integer from 1 to 2^63-1. Every new announcement for a commitment must carry a **higher** seq than the last one. |
| `expires_at` | Unix seconds. In the future and at most 24 hours ahead. Announce again, with a higher seq, before it runs out. |

The signature covers a fixed-layout message: `arthneura-deliver-v2`, a zero byte, the 32-byte commitment id, and the blake2b-256 hash of the canonical descriptor. It is made under its own signing context (`arthneura-market`), so a chain transaction signature can never be replayed as an announcement.

The consumer fetches `<base_url>/chunks/<i>` for each chunk. `GET <base_url>/root` is a convenience for the provider's own checks; the consumer relies on the root recorded on the commitment.

## Flow

### 1. Provider: serve the data

```bash
go run ./cmd/provider
```

The provider listens on `127.0.0.1:8090` and speaks plain HTTP. To serve other machines, put a TLS reverse proxy in front of it. With [Caddy](https://caddyserver.com), which gets a certificate by itself, a `Caddyfile` is:

```text
provider.example.com {
	reverse_proxy 127.0.0.1:8090
}
```

The DNS name must point at your server and ports 80 and 443 must be open. `DELIVER_ADDR` changes the listen address; if it is not a loopback address the provider prints a warning, because it does no TLS itself. It sets timeouts on every connection and answers only `GET /root` and `GET /chunks/{i}`. With `-store` it serves several commitments and also answers `leaves` for sealed deals (see [below](#one-provider-for-many-commitments)).

### 2. Provider: announce

After the commitment exists on the chain and the market has indexed it:

```bash
SIGNER=alice go run ./cmd/announce -id <commitment-id> -base-url https://provider.example.com \
  | curl -s -X POST http://127.0.0.1:8080/v1/commitments/<commitment-id>/delivery \
      -H 'Content-Type: application/json' -d @-
```

`cmd/announce` validates the descriptor with the market's own rules before signing and prints the exact request body on stdout (the controller key and seq go to stderr). Options:

| Flag | Meaning |
| --- | --- |
| `-id` | The 32-byte hex commitment id. |
| `-base-url` | Switches to the descriptor format. |
| `-seq` | Defaults to the current unix time, so it always grows without any stored state. Two announcements in the same second conflict; wait a second. |
| `-ttl` | Lifetime of the descriptor. Default `1h`, at most `24h`. |

`SIGNER=alice|bob` selects the public lab dev keys. Otherwise set `ANNOUNCE_SEED` to your controller's 32-byte hex seed.

### 3. Consumer: pull

```bash
PROVIDER_CONTROLLER=<provider controller public key, hex> \
MARKET_URL=https://market.example.com \
go run ./cmd/pull -offer 3        # or: -id <commitment-id>
```

`pull` reads the commitment, uses its descriptor, fetches every chunk and checks each one against the committed Merkle root. A chunk must come back with the index that was asked for.

## What the market API accepts

`POST /v1/commitments/{id}/delivery` with `{"descriptor": {...}, "signature": "<128 hex>"}`. The body is limited to 8 KB and must be strict JSON (unknown fields are refused).

| Status | Meaning |
| --- | --- |
| `200` | Stored. The body is the commitment, including `delivery`. |
| `400` | Bad id, bad JSON, bad signature encoding, or an invalid descriptor (the message says which rule). |
| `403` | The signature does not verify against the provider's controller key, or the provider agent is not active. |
| `404` | Unknown commitment. |
| `409` | `seq` is not higher than the stored one. The body has `current_seq`. |
| `413` | Body too large. |

`GET /v1/commitments/{id}` and the list include `delivery: {descriptor, signature}` once announced. The signature is stored so anyone can verify it without trusting the market.

## Trust: what is checked and what is not

- **Always checked by `pull`:** the descriptor's own rules (public host, expiry window, format), and the data itself: every chunk against the Merkle root.
- **Checked at connect time:** the address `pull` actually connects to must be public. A name that looked public when announced cannot point `pull` at a private address later (DNS rebinding). Redirects and proxy environment variables are ignored.
- **Checked only if you ask:** the descriptor signature. Set `PROVIDER_CONTROLLER` to the provider's controller public key. Take it from **your own chain node**, not from the market: a market that lies about the descriptor can lie about the key too. Without it, `pull` prints a note that the signature was not verified.
- **Always checked by `pull`:** the Merkle root and chunk count the market reports must match the commitment on the chain (`CHAIN_WS`, default `ws://127.0.0.1:9944`, finalized head). If they differ, or the node cannot be read, `pull` stops before fetching anything. Use your own node or an RPC you trust.
- **Checked before locking (`lock-me`):** the chain commitment must name the approved seller and this buyer, be pending, and cost no more than the price the buyer approved. The approval is `<drawer>/approved/<offer_id>.json`, written when the buyer signs an offer (`cmd/owner offer`, `cmd/offer-me`; set `OWNER_DIR`) or accepts a counter (`cmd/accept-me -price N`). No approval means no lock, and one approval pays for only one commitment. `lock-me` needs `OFFER_ID`.
- **Not covered yet:** for plain deals, `agent-runtime` still takes the commitment status and the close root from the market. `lock-me` does not check the merkle root. The seller DID comes from the market's listing when the offer is made. The provider's controller key is not read from the chain.
- A descriptor that is present but invalid, expired or badly signed is an error. `pull` has no other source to fall back to.

## One provider for many commitments

`cmd/provider -store` serves every commitment whose chunks the offchain client stored (`ARTHNEURA_CHUNK_STORE`, default `/tmp/arthneura-offchain-store`), each under its own path: `GET /c/<commitment id>/root` and `GET /c/<commitment id>/chunks/<i>`. For a sealed deal it also serves `GET /c/<commitment id>/leaves`, returned as `{"leaves":"<hex>"}` with one 32-byte hash per chunk. A commitment that is not in `ARTHNEURA_CHUNK_STORE` is looked up in `ARTHNEURA_SEALED_STORE`, if set. For every request the provider reads the commitment's root and chunk count from the market (`MARKET_URL`) and serves nothing unless the stored chunks hash to that root. Announce `-base-url <public host>/c/<commitment id>`. The seller's `agent-runtime` announces `DELIVER_BASE_URL/c/<commitment id>` by itself. It also starts `provider -store` when the drawer has a `rules.json` and nothing listens on `DELIVER_ADDR`; without that file, start the provider yourself.

The seller's `agent-runtime` sells the file at `<drawer>/payload/<listing_id>`. The delivery spec (root and chunk count) is computed from that file, and the same bytes are registered on chain. `csv.v1` is chunked by rows; other schemas in 1024-byte pieces. Limits: 256 KiB, at most 10000 chunks, valid UTF-8, no NUL byte, CSV rows at most 1024 bytes. If the file is missing, no spec is attached and a warning is logged, unless `ARTHNEURA_RUNTIME_DEMO_PAYLOAD=1` is set (demo only).

## Sealed deals (pay on key reveal)

In a plain deal the buyer can fetch the data before paying. In a sealed deal the provider serves only encrypted chunks. The buyer locks the price on chain, the seller then publishes the key, and the buyer checks the data against what the seller committed to.

The chain holds the price in escrow and decides every outcome. The market carries the offer and the delivery announcement. It never sees the key before the seller puts it on chain.

The automation is off by default. It needs `offchain-vector-db` from `arthneura-core`, at core pull request 65 or newer, and a node whose runtime has `prove_schema_violation` (spec version 102).

### Turning it on

Set `ARTHNEURA_SEALED=1` for the `agent-runtime` of both sides. The runtime runs `offchain-vector-db`, `pull`, `lock-me`, `spec-me` and `announce` from `~/.arthneura/bin`, and `provider` if it starts one.

The flag controls whether new money can be committed. It does not abandon a deal that is already under way:

| Side | Needs the flag | Continues without it |
| --- | --- | --- |
| Seller | Preparing a new sealed sale. | Spec, register, reveal and settle for a sale that has a state file. |
| Buyer | Recording a new sealed purchase, and locking the price. | Pull, check, settle and refund for a recorded purchase. |

A sealed sale needs a real payload file at `<drawer>/payload/<listing_id>`. The demo payload is refused.

### The steps

| Step | Who | What happens |
| --- | --- | --- |
| Prepare | Seller | A new random key is made. The chunks are encrypted, and a second Merkle tree of salted plaintext hashes (the leaves) is built. Nothing goes on chain. |
| Spec | Seller | The offer spec carries the root of the encrypted chunks. |
| Register | Seller | `register_sealed` records both roots and the hash of the key. The commitment is then linked to the offer. |
| Pull | Buyer | `pull` fetches the encrypted chunks and the leaves and checks both against the roots on chain. |
| Lock | Buyer | `lock-me` checks the approval, the client checks the files again, and the price goes into escrow. |
| Reveal | Seller | The key is published on chain. |
| Check | Buyer | Every chunk is decrypted and compared with its leaf. For `csv.v1`, every row is also checked against the schema rules. |
| Settle | Buyer, or anyone after the check window | The seller is paid. |

Pull and lock happen before the reveal, so the buyer must have every file locally before any money moves.

When the buyer signs or accepts an offer, the approval record keeps the listing's schema. `-schema` on `offer-me`, `owner offer` and `accept-me` refuses a listing that differs from what the buyer expects; without it, the schema is the one the market lists at that moment. `lock-me` then refuses a sealed commitment whose on-chain metadata differs from the approval, or an approval with no schema. The offer signature does not cover the schema. Calling `lock` on `offchain-vector-db` directly skips this check.

`lock` on `offchain-vector-db` also refuses what could never be proven on chain later: a chunk that is empty or over 1024 bytes and, for `csv.v1`, fewer than two chunks, more than 10,000, more than 256 KiB counting a newline on every row, or on-chain metadata that is `csv.v1` with spaces around it.

### Deadlines and money

| Situation | Result |
| --- | --- |
| The buyer does not lock before the commitment expires. | Nothing was locked. |
| The seller does not reveal within 600 blocks of the lock. | `settle_sealed` refunds the buyer and penalises the seller. Until someone calls it, the price stays in escrow. |
| A chunk does not match its leaf, and the buyer proves it within 14400 blocks of the reveal. | The buyer is refunded and the seller is penalised. |
| A `csv.v1` row or header breaks the rules, and the buyer proves it within 14400 blocks of the reveal. | The buyer is refunded and the seller is penalised. The key is already public, so the buyer keeps the data. |
| The check passes and the buyer settles. | The seller is paid at once. |
| The buyer does nothing for more than 14400 blocks after the reveal. | Anyone can call `settle_sealed`, and the seller is paid. |

`close_commitment` and `raise_dispute` are refused for sealed deals, and so is `expire_commitment` once the price is locked.

A `reveal_key` call that the chain rejects still makes the key public. Before submitting, the client reads finalized state and refuses unless the chain would accept the call and more than 30 blocks of the reveal window remain.

### What the runtime does

Each cycle, the seller reveals and settles, and the buyer checks, settles and refunds, from the finalized chain. A restart continues from the state files, and a lock that the indexer missed is still seen. The market is still needed before the lock, to carry the offer, the commitment link and the delivery announcement.

`reveal` and `settle` are stopped after 3 minutes, so that one stuck call does not hold up other deals. A stopped transaction may still be included; the next cycle reads the chain and carries on from there.

A deal that has finished gets a `done` value in its state file and is not touched again.

| `done` | Side | Meaning |
| --- | --- | --- |
| `paid` | both | The seller was paid. |
| `refunded_fraud` | both | A fraud proof or a `csv.v1` row proof was accepted. |
| `refunded_no_reveal` | both | The buyer was refunded because no key was revealed in time. |
| `lock_expired` | both | The commitment expired before the price was locked. |
| `gone` | both | The node has no such commitment. |
| `missed` | seller | The reveal window closed without a reveal. |
| `held_schema` | buyer | The client passed the data but the runtime's own `csv.v1` check did not. The buyer runtime does not pay. The two follow the same rules, so this is a safety net. |
| `fraud_too_late` | buyer | The check window closed before a proof was accepted. |

### Files

| Path | Holds |
| --- | --- |
| `<drawer>/sealed/<offer_id>.json` | Seller state. |
| `<drawer>/sealed-store/` | Seller's encrypted chunks and leaves. |
| `~/.arthneura/seal-keys/` | Seller's keys. A key is used for one deal only. Keep these private and do not delete one while its deal is open. |
| `<drawer>/sealed-buy/<offer_id>.json` | Buyer state. |
| `<drawer>/sealed-buy/<commitment id>/` | Buyer's chunks and leaves, and `received`, the decrypted file, after a passing check. |

### Known limitations

- A fraud proof shows only that a chunk differs from what the seller committed to. A `csv.v1` row proof shows only that a row breaks the format rules. Neither can show that the data is false or worthless. Other schemas have no row proof.
- `held_schema` does not protect the buyer's money. After the check window the seller can settle and is paid.
- The weight of `prove_schema_violation` is a hand-written value, not a benchmark.
- If the seller's runtime stops after `register_sealed` and before it saves the commitment id, the offer can be left stuck, or a retry can register a second commitment for it.
- The indexer does not backfill. An event it misses before the lock can leave the market behind the chain.
- `check`, `lock-me`, `spec-me` and the runtime's `curl` calls have no outer timeout, so a hung call can delay a reveal.
- The seller's settle after the check window is covered by unit tests but has not been run against a live chain.

## Local development

`ARTHNEURA_ALLOW_LOCAL_DELIVERY=1` lets `http`, `localhost` and private addresses through, in the market API, in `cmd/announce` and in `cmd/pull`. It also turns off the connect-time address guard. Never set it on a real deployment.

```bash
DELIVER_ADDR=127.0.0.1:8090 go run ./cmd/provider
ARTHNEURA_ALLOW_LOCAL_DELIVERY=1 SIGNER=alice go run ./cmd/announce -id <id> -base-url http://127.0.0.1:8090
```

The API reads the flag once, when it starts.

## Settings

| Variable | Used by | Meaning |
| --- | --- | --- |
| `ARTHNEURA_ALLOW_LOCAL_DELIVERY` | api, announce, pull | `1` allows http and local addresses. Development only. |
| `DELIVER_ADDR` | provider, agent-runtime | Listen address. Default `127.0.0.1:8090`. |
| `DELIVER_BASE_URL` | agent-runtime | Public address of the provider, used in announcements. `DELIVER_URL` is read if it is unset. Default `http://127.0.0.1:8090`, which works only with the dev flag. |
| `ARTHNEURA_SEALED` | agent-runtime, lock-me | `1` allows new sealed deals. See [Sealed deals](#sealed-deals-pay-on-key-reveal). |
| `ARTHNEURA_SEALED_STORE` | provider | Second chunk store, for sealed deals. `agent-runtime` sets it for the provider it starts. |
| `ARTHNEURA_CHUNK_STORE` | provider | Where the offchain client keeps chunks (`-commitment`, `-store`). Default `/tmp/arthneura-offchain-store`. |
| `CHAIN_WS` | pull | Node used to verify the root and chunk count. Default `ws://127.0.0.1:9944`. |
| `PROVIDER_CONTROLLER` | pull | Provider controller public key (hex). Turns on signature verification. |
| `PULL_TIMEOUT_SEC` | pull | Timeout per request. Default 30. |
| `PULL_MAX_CHUNKS`, `PULL_MAX_CHUNK_BYTES`, `PULL_MAX_TOTAL_BYTES` | pull | Limits on what a provider can make you download. |
| `MARKET_URL` | pull, provider | The market API. |
| `EVIDENCE_DIR` | pull | Where fetched chunks are written. |

## Migrating from the single-URL route

`POST /v1/commitments/{id}/deliver`, the `deliver_url` field and `cmd/announce -url` were removed. The route now answers 404, and commitments no longer carry `deliver_url`. Add `-base-url` to `cmd/announce` and post its output to `/delivery`. A commitment that was announced only through the old route has no descriptor: the provider must announce it again.
