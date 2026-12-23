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

The DNS name must point at your server and ports 80 and 443 must be open. `DELIVER_ADDR` changes the listen address; if it is not a loopback address the provider prints a warning, because it does no TLS itself. It sets timeouts on every connection and answers only `GET /root` and `GET /chunks/{i}`.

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
- **Not covered yet:** `agent-runtime` still takes the commitment status and the close root from the market. `lock-me` does not check the merkle root. The seller DID comes from the market's listing when the offer is made. The provider's controller key is not read from the chain.
- A descriptor that is present but invalid, expired or badly signed is an error. `pull` has no other source to fall back to.

## One provider for many commitments

`cmd/provider -store` serves every commitment whose chunks the offchain client stored (`ARTHNEURA_CHUNK_STORE`, default `/tmp/arthneura-offchain-store`), each under its own path: `GET /c/<commitment id>/root` and `GET /c/<commitment id>/chunks/<i>`. For every request the provider reads the commitment's root and chunk count from the market (`MARKET_URL`) and serves nothing unless the stored chunks hash to that root. Announce `-base-url <public host>/c/<commitment id>`. `agent-runtime` does this itself: it starts `provider -store` when nothing listens on `DELIVER_ADDR`, and announces `DELIVER_BASE_URL/c/<commitment id>`.

The seller's `agent-runtime` sells the file at `<drawer>/payload/<listing_id>`. The delivery spec (root and chunk count) is computed from that file, and the same bytes are registered on chain. `csv.v1` is chunked by rows; other schemas in 1024-byte pieces. Limits: 256 KiB, at most 10000 chunks, valid UTF-8, no NUL byte, CSV rows at most 1024 bytes. If the file is missing, no spec is attached and a warning is logged, unless `ARTHNEURA_RUNTIME_DEMO_PAYLOAD=1` is set (demo only).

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
| `ARTHNEURA_CHUNK_STORE` | provider | Where the offchain client keeps chunks (`-commitment`, `-store`). Default `/tmp/arthneura-offchain-store`. |
| `CHAIN_WS` | pull | Node used to verify the root and chunk count. Default `ws://127.0.0.1:9944`. |
| `PROVIDER_CONTROLLER` | pull | Provider controller public key (hex). Turns on signature verification. |
| `PULL_TIMEOUT_SEC` | pull | Timeout per request. Default 30. |
| `PULL_MAX_CHUNKS`, `PULL_MAX_CHUNK_BYTES`, `PULL_MAX_TOTAL_BYTES` | pull | Limits on what a provider can make you download. |
| `MARKET_URL` | pull, provider | The market API. |
| `EVIDENCE_DIR` | pull | Where fetched chunks are written. |

## Migrating from the single-URL route

`POST /v1/commitments/{id}/deliver`, the `deliver_url` field and `cmd/announce -url` were removed. The route now answers 404, and commitments no longer carry `deliver_url`. Add `-base-url` to `cmd/announce` and post its output to `/delivery`. A commitment that was announced only through the old route has no descriptor: the provider must announce it again.
