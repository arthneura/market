package api

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/arthneura/arthneura-market/internal/announce"
	"github.com/arthneura/arthneura-market/internal/offersign"
	"github.com/arthneura/arthneura-market/internal/store"
)

// strictOffers reports whether /spec and /commitment use the strict rules:
//
//   - /spec needs the listing seller's signature and is set once;
//   - /commitment links only a commitment the indexer has seen on the chain,
//     between the offer's parties and matching its spec.
//
// ARTHNEURA_STRICT_OFFERS=1 turns it on. It is off by default until the
// clients that call these routes (spec-me, commit-me, the demo scripts) sign
// and retry.
func strictOffers() bool { return os.Getenv("ARTHNEURA_STRICT_OFFERS") == "1" }

const (
	maxSpecBody       = 4 << 10
	maxCommitmentBody = 1 << 10
	specSigMaxAge     = 24 * time.Hour
)

func decodeStrictBody(w http.ResponseWriter, r *http.Request, limit int64, dest any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dest); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "body too large"})
			return false
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad json"})
		return false
	}
	if dec.More() {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unexpected data after the json body"})
		return false
	}
	return true
}

func offerIDFromPath(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("id")), 10, 64)
	if err != nil || id <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad id"})
		return 0, false
	}
	return id, true
}

// handleSpecSigned sets an offer's delivery spec. Only the seller of the
// offer's listing may do it, and the request is signed with the seller's
// controller key.
func handleSpecSigned(w http.ResponseWriter, r *http.Request, db *store.Store) {
	id, ok := offerIDFromPath(w, r)
	if !ok {
		return
	}
	var body struct {
		Did             string `json:"did"`
		MerkleRoot      string `json:"merkle_root"`
		TotalChunks     int64  `json:"total_chunks"`
		ExpiresInBlocks int64  `json:"expires_in_blocks"`
		ExpiresAt       int64  `json:"expires_at"`
		Signature       string `json:"signature"`
	}
	if !decodeStrictBody(w, r, maxSpecBody, &body) {
		return
	}
	did, okDid := decodeHex32(body.Did)
	root, okRoot := decodeHex32(body.MerkleRoot)
	if !okDid || !okRoot || body.TotalChunks <= 0 || body.ExpiresInBlocks <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "did and merkle_root must be 32-byte hex; total_chunks and expires_in_blocks must be > 0"})
		return
	}
	sigb, err := hex.DecodeString(strings.TrimPrefix(strings.TrimSpace(body.Signature), "0x"))
	if err != nil || len(sigb) != 64 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "signature must be 64-byte hex"})
		return
	}

	off, err := db.GetOffer(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "offer not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not read the offer"})
		return
	}
	listing, err := db.GetListing(r.Context(), off.ListingID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not read the listing"})
		return
	}

	didHex := hex.EncodeToString(did[:])
	if didHex != strings.ToLower(listing.SellerDid) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "only the seller of the listing can set the delivery spec"})
		return
	}
	if didHex != off.FromDid && didHex != off.ToDid {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "the seller is not a party to this offer"})
		return
	}

	agent, err := db.GetAgent(r.Context(), didHex)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "seller agent not indexed"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not read the seller agent"})
		return
	}
	if agent.Status != "" && agent.Status != "active" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "seller agent is not active"})
		return
	}
	ctrl, err := hex.DecodeString(agent.Controller)
	if err != nil || len(ctrl) != 32 {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "seller controller key is invalid"})
		return
	}
	var pub [32]byte
	var sig [64]byte
	copy(pub[:], ctrl)
	copy(sig[:], sigb)

	msg := offersign.SpecMessage(id, did, root, body.TotalChunks, body.ExpiresInBlocks, body.ExpiresAt)
	if err := announce.VerifyMarket(pub, sig, msg, body.ExpiresAt, specSigMaxAge, time.Now()); err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}

	err = db.SetOfferSpecOnce(r.Context(), id, root[:], body.TotalChunks, body.ExpiresInBlocks)
	switch {
	case errors.Is(err, store.ErrOfferNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	case errors.Is(err, store.ErrOfferState), errors.Is(err, store.ErrSpecAlreadySet):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not save the spec"})
		return
	}
	item, err := db.GetOffer(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	writeJSON(w, http.StatusOK, item)
}

// handleCommitmentChecked links a commitment to an accepted offer, but only if
// the chain (through the indexer) shows that commitment between the offer's
// seller and the other party, matching the offer's spec. No signature is
// needed: the evidence is the chain, not the caller.
func handleCommitmentChecked(w http.ResponseWriter, r *http.Request, db *store.Store) {
	id, ok := offerIDFromPath(w, r)
	if !ok {
		return
	}
	var body struct {
		CommitmentID string `json:"commitment_id"`
	}
	if !decodeStrictBody(w, r, maxCommitmentBody, &body) {
		return
	}
	cid, ok := decodeHex32(body.CommitmentID)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "commitment_id must be 32-byte hex"})
		return
	}

	off, err := db.GetOffer(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "offer not found"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not read the offer"})
		return
	}
	if off.Status != "accepted" {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "offer is not accepted"})
		return
	}
	listing, err := db.GetListing(r.Context(), off.ListingID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not read the listing"})
		return
	}
	seller := strings.ToLower(listing.SellerDid)
	var consumer string
	switch seller {
	case off.FromDid:
		consumer = off.ToDid
	case off.ToDid:
		consumer = off.FromDid
	default:
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "the seller is not a party to this offer"})
		return
	}

	cidHex := hex.EncodeToString(cid[:])
	c, err := db.GetCommitment(r.Context(), cidHex)
	if errors.Is(err, pgx.ErrNoRows) {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error": "commitment not indexed yet; try again in a few seconds",
			"retry": true,
		})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not read the commitment"})
		return
	}
	if c.Provider != seller || c.Consumer != consumer {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "this commitment is not between the parties of the offer"})
		return
	}
	if off.MerkleRoot != "" && (c.MerkleRoot != off.MerkleRoot || c.TotalChunks != off.TotalChunks) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "the commitment does not match the offer's delivery spec"})
		return
	}

	err = db.LinkOfferCommitment(r.Context(), id, cid[:])
	switch {
	case errors.Is(err, store.ErrOfferNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	case errors.Is(err, store.ErrOfferState), errors.Is(err, store.ErrCommitmentAlreadyLinked):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not link the commitment"})
		return
	}
	item, err := db.GetOffer(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	writeJSON(w, http.StatusOK, item)
}
