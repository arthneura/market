package store

import (
	"context"
	"encoding/hex"

	"github.com/arthneura/arthneura-market/internal/delivery"
)

// Delivery is a provider-signed delivery descriptor as stored for a commitment.
// Signature is the provider's 64-byte signature in hex, so any client can
// re-verify the announcement without trusting the market.
type Delivery struct {
	Descriptor delivery.Descriptor `json:"descriptor"`
	Signature  string              `json:"signature"`
}

// withDelivery attaches the stored descriptor to a commitment. A row whose
// descriptor cannot be parsed is returned without one rather than failing the
// whole read.
func withDelivery(c Commitment, desc, sig []byte) Commitment {
	if len(desc) == 0 || len(sig) == 0 {
		return c
	}
	d, err := delivery.Parse(desc)
	if err != nil {
		return c
	}
	c.Delivery = &Delivery{Descriptor: d, Signature: hex.EncodeToString(sig)}
	return c
}

// SetDeliveryDescriptor saves an announcement only if its seq is higher than
// the stored one; the comparison and the write are one atomic statement.
//
// It returns applied=false and the current seq when the announcement is stale
// (equal or lower seq), and pgx.ErrNoRows when the commitment does not exist.
func (s *Store) SetDeliveryDescriptor(ctx context.Context, id []byte, d delivery.Descriptor, sig []byte) (applied bool, currentSeq int64, err error) {
	tag, err := s.pool.Exec(ctx, `
        UPDATE commitments
        SET delivery_descriptor = $2::jsonb,
            delivery_seq = $3,
            delivery_signature = $4,
            delivery_updated_at = now(),
            updated_at = now()
        WHERE commitment_id = $1 AND delivery_seq < $3
    `, id, d.Canonical(), int64(d.Seq), sig)
	if err != nil {
		return false, 0, err
	}
	if tag.RowsAffected() == 1 {
		return true, int64(d.Seq), nil
	}
	err = s.pool.QueryRow(ctx,
		`SELECT delivery_seq FROM commitments WHERE commitment_id = $1`, id).Scan(&currentSeq)
	return false, currentSeq, err
}
