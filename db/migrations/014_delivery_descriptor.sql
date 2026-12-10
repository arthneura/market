-- 014: delivery descriptor v1 (see internal/delivery).
--
-- The descriptor is the provider-signed statement of where a commitment's data
-- can be fetched. The market stores and relays it; it never fetches data.
-- The old deliver_url column stays until the cutover.
--
--   delivery_descriptor  the descriptor as JSON (canonical bytes are rebuilt from its fields)
--   delivery_seq         announcement counter; an update must carry a higher seq
--   delivery_signature   the provider's 64-byte signature, so anyone can re-verify it
--   delivery_updated_at  when the market last accepted an announcement

ALTER TABLE commitments
  ADD COLUMN IF NOT EXISTS delivery_descriptor JSONB,
  ADD COLUMN IF NOT EXISTS delivery_seq BIGINT NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS delivery_signature BYTEA,
  ADD COLUMN IF NOT EXISTS delivery_updated_at TIMESTAMPTZ;

-- Either nothing is announced, or descriptor, seq and a 64-byte signature all are.
DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM pg_constraint WHERE conname = 'commitments_delivery_consistent'
  ) THEN
    ALTER TABLE commitments ADD CONSTRAINT commitments_delivery_consistent CHECK (
      (delivery_descriptor IS NULL AND delivery_signature IS NULL AND delivery_seq = 0)
      OR
      (delivery_descriptor IS NOT NULL AND delivery_seq > 0
        AND delivery_signature IS NOT NULL AND octet_length(delivery_signature) = 64)
    );
  END IF;
END $$;
