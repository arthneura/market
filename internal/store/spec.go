package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

var (
	// ErrOfferNotFound means there is no offer with that id.
	ErrOfferNotFound = errors.New("offer not found")
	// ErrOfferState means the offer is in a state that does not allow this change.
	ErrOfferState = errors.New("offer is not in a state that allows this")
	// ErrSpecAlreadySet means a different delivery spec is already stored.
	ErrSpecAlreadySet = errors.New("a different delivery spec is already set for this offer")
	// ErrCommitmentAlreadyLinked means the offer is linked to another commitment.
	ErrCommitmentAlreadyLinked = errors.New("this offer is already linked to a different commitment")
)

// SetOfferSpecOnce stores an offer's delivery spec. The first spec wins: the
// same spec again is accepted (idempotent), a different one is refused with
// ErrSpecAlreadySet. That also makes replaying an older signed spec useless.
// The indexer copies the root and chunk count onto an offer it links to a
// commitment but not the window, so a matching spec may still fill the window.
func (s *Store) SetOfferSpecOnce(ctx context.Context, id int64, root []byte, chunks, blocks int64) error {
	tag, err := s.pool.Exec(ctx, `
        UPDATE offers
        SET merkle_root = $2, total_chunks = $3, expires_in_blocks = $4
        WHERE id = $1 AND status IN ('open','accepted')
          AND (merkle_root IS NULL
               OR (merkle_root = $2 AND total_chunks = $3
                   AND (expires_in_blocks IS NULL OR expires_in_blocks = $4)))
    `, id, root, chunks, blocks)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 1 {
		return nil
	}
	off, err := s.GetOffer(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrOfferNotFound
	}
	if err != nil {
		return err
	}
	if off.Status != "open" && off.Status != "accepted" {
		return ErrOfferState
	}
	return ErrSpecAlreadySet
}

// LinkOfferCommitment links an accepted offer to a commitment. Linking the same
// commitment again is accepted; a different one is refused.
func (s *Store) LinkOfferCommitment(ctx context.Context, offerID int64, commitmentID []byte) error {
	tag, err := s.pool.Exec(ctx, `
        UPDATE offers SET commitment_id = $2
        WHERE id = $1 AND status = 'accepted'
          AND (commitment_id IS NULL OR commitment_id = $2)
    `, offerID, commitmentID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 1 {
		return nil
	}
	off, err := s.GetOffer(ctx, offerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrOfferNotFound
	}
	if err != nil {
		return err
	}
	if off.Status != "accepted" {
		return ErrOfferState
	}
	return ErrCommitmentAlreadyLinked
}
