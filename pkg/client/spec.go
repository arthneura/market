package client

import (
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/arthneura/arthneura-market/internal/announce"
	"github.com/arthneura/arthneura-market/internal/offersign"
)

// SpecSignatureTTL is how long a signed delivery spec stays valid.
const SpecSignatureTTL = 10 * time.Minute

// OfferSpecRequest is the body of POST /v1/offers/{id}/spec. A market running
// with strict offers needs the signed fields (did, expires_at, signature); an
// older market only reads the first three and ignores the rest.
type OfferSpecRequest struct {
	Did             string `json:"did,omitempty"`
	MerkleRoot      string `json:"merkle_root"`
	TotalChunks     int64  `json:"total_chunks"`
	ExpiresInBlocks int64  `json:"expires_in_blocks"`
	ExpiresAt       int64  `json:"expires_at,omitempty"`
	Signature       string `json:"signature,omitempty"`
}

// UnsignedOfferSpecRequest is the old, unsigned form. A strict market refuses it.
func UnsignedOfferSpecRequest(merkleRoot string, totalChunks, expiresInBlocks int64) OfferSpecRequest {
	return OfferSpecRequest{
		MerkleRoot:      strings.TrimPrefix(strings.TrimSpace(merkleRoot), "0x"),
		TotalChunks:     totalChunks,
		ExpiresInBlocks: expiresInBlocks,
	}
}

func specHex32(name, s string) ([32]byte, error) {
	var out [32]byte
	b, err := hex.DecodeString(strings.TrimPrefix(strings.TrimSpace(s), "0x"))
	if err != nil || len(b) != 32 {
		return out, fmt.Errorf("%s must be 32-byte hex", name)
	}
	copy(out[:], b)
	return out, nil
}

// BuildOfferSpecRequest builds a signed delivery spec for an offer. did is the
// seller's agent DID and seed is the seller's controller seed.
func BuildOfferSpecRequest(offerID int64, did, merkleRoot string, totalChunks, expiresInBlocks int64, seed [32]byte, now time.Time) (OfferSpecRequest, error) {
	if offerID <= 0 {
		return OfferSpecRequest{}, fmt.Errorf("offer id must be positive")
	}
	if totalChunks <= 0 || expiresInBlocks <= 0 {
		return OfferSpecRequest{}, fmt.Errorf("total chunks and expires-in-blocks must be positive")
	}
	did32, err := specHex32("did", did)
	if err != nil {
		return OfferSpecRequest{}, err
	}
	root32, err := specHex32("merkle_root", merkleRoot)
	if err != nil {
		return OfferSpecRequest{}, err
	}
	exp := now.Add(SpecSignatureTTL).Unix()
	sig, _, err := announce.SignMarket(seed, offersign.SpecMessage(offerID, did32, root32, totalChunks, expiresInBlocks, exp))
	if err != nil {
		return OfferSpecRequest{}, err
	}
	return OfferSpecRequest{
		Did:             hex.EncodeToString(did32[:]),
		MerkleRoot:      hex.EncodeToString(root32[:]),
		TotalChunks:     totalChunks,
		ExpiresInBlocks: expiresInBlocks,
		ExpiresAt:       exp,
		Signature:       hex.EncodeToString(sig[:]),
	}, nil
}
