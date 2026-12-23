# Offers: the delivery spec and the commitment link

After an offer is accepted, the seller records what will be delivered (the
**delivery spec**) and, once the commitment exists on the chain, the commitment
is **linked** to the offer. Both steps are protected.

## Delivery spec: `POST /v1/offers/{id}/spec`

```json
{"did":"<seller agent DID, 32-byte hex>","merkle_root":"<32-byte hex>","total_chunks":3,
 "expires_in_blocks":1000,"expires_at":1796603600,"signature":"<128 hex>"}
```

- It must be signed with the controller key of the **seller of the offer's
  listing**, and the seller must be a party to the offer.
- The signed message is fixed-layout bytes: `arthneura-spec-v1`, a zero byte, the
  offer id, the seller DID, the merkle root, total chunks, expires-in-blocks and
  `expires_at` (integers are 8-byte big-endian). It is signed under the
  `arthneura-market` context, so a chain transaction signature can never be
  replayed as a spec.
- `expires_at` is when the signature stops being valid: in the future and at most
  24 hours ahead. `cmd/spec-me` signs for 10 minutes.
- The **first spec wins**. Sending the same spec again is fine; a different one is
  refused with `409`, so replaying an older signed spec does nothing. To change a
  spec, cancel the offer and make a new one.
- When the indexer has already linked a commitment to the offer, it copied the
  merkle root and chunk count from the chain. The seller's signed spec with the
  same root and chunk count is still accepted and adds the delivery window; a
  different root or chunk count is refused with `409`.

`cmd/spec-me` builds and signs the request. It finds the seller identity like
`accept-me`: the DID from `OWNER_DID` or `owner.did`, the seed from
`CONTROLLER_SEED`, `SIGNER=alice|bob` (public dev keys), or `controller.seed`, in
`OWNER_DIR` (or the path in `~/.arthneura/owner.dir`).

## Commitment link: `POST /v1/offers/{id}/commitment`

```json
{"commitment_id":"<32-byte hex>"}
```

No signature: the evidence is the chain. The market links a commitment only if
its indexer has already seen it on the chain, between the seller and the offer's
other party, and, when a spec is set, with the same merkle root and chunk count.

| Status | Meaning |
| --- | --- |
| `200` | Linked (or already linked to this commitment). |
| `403` | The commitment is not between the parties of the offer. |
| `409` | The offer is not accepted, the spec does not match, another commitment is already linked, or (with `"retry": true`) the indexer has not seen the commitment yet. |
| `404` | Unknown offer. |

`cmd/commit-me` retries the `retry:true` case up to 10 times, 3 seconds apart.

When you accept as the buyer (a counter-offer), pass `-price N` to `cmd/accept-me`. It must equal the offer price, and it is recorded as your approval for `cmd/lock-me`.

## Turning it off

Strict offers are on by default. `ARTHNEURA_STRICT_OFFERS=0` brings back the old
unsigned routes for clients that have not been updated. Do not use it on a real
deployment.
