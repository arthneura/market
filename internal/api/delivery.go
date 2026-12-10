package api

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/arthneura/arthneura-market/internal/announce"
	"github.com/arthneura/arthneura-market/internal/delivery"
	"github.com/arthneura/arthneura-market/internal/store"
)

// maxDeliveryBody caps the request body of a delivery announcement.
const maxDeliveryBody = 8 << 10

func decodeHex32(s string) ([32]byte, bool) {
	var out [32]byte
	b, err := hex.DecodeString(strings.TrimPrefix(strings.TrimSpace(s), "0x"))
	if err != nil || len(b) != 32 {
		return out, false
	}
	copy(out[:], b)
	return out, true
}

// mountDelivery registers POST /v1/commitments/{id}/delivery, which accepts a
// provider-signed delivery descriptor. The market stores and relays it; it
// never fetches the data and never holds keys.
//
// ARTHNEURA_ALLOW_LOCAL_DELIVERY=1 (read once, when the mux is built) lets a
// development setup announce http and localhost/private addresses.
func mountDelivery(mux *http.ServeMux, db *store.Store) {
	opt := delivery.Options{AllowLocal: os.Getenv("ARTHNEURA_ALLOW_LOCAL_DELIVERY") == "1"}

	mux.HandleFunc("POST /v1/commitments/{id}/delivery", func(w http.ResponseWriter, r *http.Request) {
		id, ok := decodeHex32(r.PathValue("id"))
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad commitment id"})
			return
		}
		idHex := hex.EncodeToString(id[:])

		r.Body = http.MaxBytesReader(w, r.Body, maxDeliveryBody)
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		var body struct {
			Descriptor json.RawMessage `json:"descriptor"`
			Signature  string          `json:"signature"`
		}
		if err := dec.Decode(&body); err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "body too large"})
				return
			}
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad json"})
			return
		}
		if dec.More() {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unexpected data after the json body"})
			return
		}

		d, err := delivery.Parse(body.Descriptor)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		sigb, err := hex.DecodeString(strings.TrimPrefix(strings.TrimSpace(body.Signature), "0x"))
		if err != nil || len(sigb) != 64 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "signature must be 64-byte hex"})
			return
		}

		item, err := db.GetCommitment(r.Context(), idHex)
		if errors.Is(err, pgx.ErrNoRows) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "commitment not found"})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not read the commitment"})
			return
		}
		agent, err := db.GetAgent(r.Context(), item.Provider)
		if errors.Is(err, pgx.ErrNoRows) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "provider agent not indexed"})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not read the provider agent"})
			return
		}
		if agent.Status != "" && agent.Status != "active" {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "provider not active"})
			return
		}
		ctrl, err := hex.DecodeString(agent.Controller)
		if err != nil || len(ctrl) != 32 {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "provider controller key is invalid"})
			return
		}
		var pub [32]byte
		var sig [64]byte
		copy(pub[:], ctrl)
		copy(sig[:], sigb)

		if err := announce.VerifyDescriptor(pub, sig, id, d, opt); err != nil {
			if errors.Is(err, delivery.ErrInvalid) {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
			return
		}

		applied, current, err := db.SetDeliveryDescriptor(r.Context(), id[:], d, sigb)
		if errors.Is(err, pgx.ErrNoRows) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "commitment not found"})
			return
		}
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not save the descriptor"})
			return
		}
		if !applied {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":       "seq must be greater than the current seq",
				"current_seq": current,
			})
			return
		}

		saved, err := db.GetCommitment(r.Context(), idHex)
		if err != nil {
			writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
			return
		}
		writeJSON(w, http.StatusOK, saved)
	})
}
