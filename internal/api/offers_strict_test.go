package api

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/arthneura/arthneura-market/internal/announce"
	"github.com/arthneura/arthneura-market/internal/offersign"
	"github.com/arthneura/arthneura-market/internal/store"
)

// actor is an indexed agent whose controller key the test holds.
type actor struct {
	seed [32]byte
	did  []byte
	hex  string
}

func newActor(t *testing.T, db *store.Store) actor {
	t.Helper()
	a := actor{did: randBytes(t, 32)}
	copy(a.seed[:], randBytes(t, 32))
	_, pub, err := announce.Sign(a.seed, []byte("probe"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertAgent(context.Background(), a.did, pub[:], 1); err != nil {
		t.Fatal(err)
	}
	a.hex = hex.EncodeToString(a.did)
	return a
}

// legacySig signs the way listings and offers are signed (substrate context).
func legacySig(t *testing.T, a actor, msg []byte) string {
	t.Helper()
	sig, _, err := announce.Sign(a.seed, msg)
	if err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(sig[:])
}

type offerFixture struct {
	t                          *testing.T
	db                         *store.Store
	srv                        *httptest.Server
	seller, consumer, stranger actor
}

func newOfferFixture(t *testing.T, strict bool) *offerFixture {
	t.Helper()
	if strict {
		t.Setenv("ARTHNEURA_STRICT_OFFERS", "1")
	} else {
		t.Setenv("ARTHNEURA_STRICT_OFFERS", "0")
	}
	db := testDB(t)
	f := &offerFixture{t: t, db: db}
	f.seller = newActor(t, db)
	f.consumer = newActor(t, db)
	f.stranger = newActor(t, db)
	f.srv = httptest.NewServer(NewMux(db))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *offerFixture) post(path string, body any) (int, map[string]any) {
	f.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		f.t.Fatal(err)
	}
	resp, err := http.Post(f.srv.URL+path, "application/json", bytes.NewReader(raw))
	if err != nil {
		f.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

// offer creates a listing by the seller and an offer from the consumer to the
// seller, and accepts it when accept is true.
func (f *offerFixture) offer(accept bool) int64 {
	f.t.Helper()
	const price int64 = 1000
	exp := time.Now().Unix() + 3600

	status, resp := f.post("/v1/listings", map[string]any{
		"seller_did": f.seller.hex, "title": "strict test", "schema": "csv.v1",
		"price": price, "expires_at": exp,
		"signature": legacySig(f.t, f.seller, offersign.ListingMessage(f.seller.hex, "strict test", price, exp, "csv.v1")),
	})
	mustStatus(f.t, status, http.StatusOK, resp)
	listingID := int64(resp["id"].(float64))

	status, resp = f.post("/v1/offers", map[string]any{
		"listing_id": listingID, "from_did": f.consumer.hex, "to_did": f.seller.hex,
		"price": price, "expires_in_sec": 1800, "expires_at": exp,
		"signature": legacySig(f.t, f.consumer, offersign.Message("create", listingID, f.consumer.hex, price, exp)),
	})
	mustStatus(f.t, status, http.StatusOK, resp)
	offerID := int64(resp["id"].(float64))

	if accept {
		status, resp = f.post(fmt.Sprintf("/v1/offers/%d/accept", offerID), map[string]any{
			"did": f.seller.hex, "price": price, "expires_at": exp,
			"signature": legacySig(f.t, f.seller, offersign.Message("accept", offerID, f.seller.hex, price, exp)),
		})
		mustStatus(f.t, status, http.StatusOK, resp)
	}
	return offerID
}

func (f *offerFixture) specBody(offerID int64, signer actor, root []byte, chunks, blocks, exp int64) map[string]any {
	f.t.Helper()
	var did32, root32 [32]byte
	copy(did32[:], signer.did)
	copy(root32[:], root)
	sig, _, err := announce.SignMarket(signer.seed, offersign.SpecMessage(offerID, did32, root32, chunks, blocks, exp))
	if err != nil {
		f.t.Fatal(err)
	}
	return map[string]any{
		"did": signer.hex, "merkle_root": hex.EncodeToString(root),
		"total_chunks": chunks, "expires_in_blocks": blocks, "expires_at": exp,
		"signature": hex.EncodeToString(sig[:]),
	}
}

func specPath(id int64) string       { return fmt.Sprintf("/v1/offers/%d/spec", id) }
func commitmentPath(id int64) string { return fmt.Sprintf("/v1/offers/%d/commitment", id) }

func (f *offerFixture) indexCommitment(provider, consumer, root []byte) []byte {
	f.t.Helper()
	cid := randBytes(f.t, 32)
	if err := f.db.UpsertCommitment(context.Background(), cid, provider, consumer, root, 3, 1000, 1, "csv.v1"); err != nil {
		f.t.Fatal(err)
	}
	return cid
}

func soon() int64 { return time.Now().Unix() + 3600 }

// --- /spec ---

func TestStrictOffersSpecFromTheSeller(t *testing.T) {
	f := newOfferFixture(t, true)
	id := f.offer(true)
	root := randBytes(t, 32)

	status, resp := f.post(specPath(id), f.specBody(id, f.seller, root, 3, 1000, soon()))
	mustStatus(t, status, http.StatusOK, resp)
	if resp["merkle_root"] != hex.EncodeToString(root) {
		t.Fatalf("the spec was not stored: %v", resp)
	}
}

func TestStrictOffersSpecWithoutASignatureIsRefused(t *testing.T) {
	f := newOfferFixture(t, true)
	id := f.offer(true)
	status, resp := f.post(specPath(id), map[string]any{
		"merkle_root": hex.EncodeToString(randBytes(t, 32)), "total_chunks": 3, "expires_in_blocks": 1000,
	})
	mustStatus(t, status, http.StatusBadRequest, resp)
}

func TestStrictOffersSpecFromTheConsumerIsRefused(t *testing.T) {
	f := newOfferFixture(t, true)
	id := f.offer(true)
	status, resp := f.post(specPath(id), f.specBody(id, f.consumer, randBytes(t, 32), 3, 1000, soon()))
	mustStatus(t, status, http.StatusForbidden, resp)
}

func TestStrictOffersSpecFromAStrangerIsRefused(t *testing.T) {
	f := newOfferFixture(t, true)
	id := f.offer(true)
	status, resp := f.post(specPath(id), f.specBody(id, f.stranger, randBytes(t, 32), 3, 1000, soon()))
	mustStatus(t, status, http.StatusForbidden, resp)
}

func TestStrictOffersSpecWithATamperedRootIsRefused(t *testing.T) {
	f := newOfferFixture(t, true)
	id := f.offer(true)
	body := f.specBody(id, f.seller, randBytes(t, 32), 3, 1000, soon())
	body["merkle_root"] = hex.EncodeToString(randBytes(t, 32))
	status, resp := f.post(specPath(id), body)
	mustStatus(t, status, http.StatusForbidden, resp)
}

func TestStrictOffersSpecWithAnExpiredSignatureIsRefused(t *testing.T) {
	f := newOfferFixture(t, true)
	id := f.offer(true)
	status, resp := f.post(specPath(id), f.specBody(id, f.seller, randBytes(t, 32), 3, 1000, time.Now().Unix()-10))
	mustStatus(t, status, http.StatusForbidden, resp)
}

func TestStrictOffersSpecIsSetOnce(t *testing.T) {
	f := newOfferFixture(t, true)
	id := f.offer(true)
	first := randBytes(t, 32)

	status, resp := f.post(specPath(id), f.specBody(id, f.seller, first, 3, 1000, soon()))
	mustStatus(t, status, http.StatusOK, resp)

	status, resp = f.post(specPath(id), f.specBody(id, f.seller, first, 3, 1000, soon()+5))
	mustStatus(t, status, http.StatusOK, resp)

	status, resp = f.post(specPath(id), f.specBody(id, f.seller, randBytes(t, 32), 3, 1000, soon()))
	mustStatus(t, status, http.StatusConflict, resp)

	status, resp = f.post(specPath(id), f.specBody(id, f.seller, first, 4, 1000, soon()))
	mustStatus(t, status, http.StatusConflict, resp)
}

func TestStrictOffersSpecForAnUnknownOffer(t *testing.T) {
	f := newOfferFixture(t, true)
	status, resp := f.post(specPath(999999999), f.specBody(999999999, f.seller, randBytes(t, 32), 3, 1000, soon()))
	mustStatus(t, status, http.StatusNotFound, resp)
}

// --- /commitment ---

func TestStrictOffersCommitmentNotIndexedYet(t *testing.T) {
	f := newOfferFixture(t, true)
	id := f.offer(true)
	status, resp := f.post(commitmentPath(id), map[string]any{"commitment_id": hex.EncodeToString(randBytes(t, 32))})
	mustStatus(t, status, http.StatusConflict, resp)
	if resp["retry"] != true {
		t.Fatalf("the answer should say to retry: %v", resp)
	}
}

func TestStrictOffersCommitmentBetweenTheParties(t *testing.T) {
	f := newOfferFixture(t, true)
	id := f.offer(true)
	cid := f.indexCommitment(f.seller.did, f.consumer.did, randBytes(t, 32))

	status, resp := f.post(commitmentPath(id), map[string]any{"commitment_id": hex.EncodeToString(cid)})
	mustStatus(t, status, http.StatusOK, resp)
	if resp["commitment_id"] != hex.EncodeToString(cid) {
		t.Fatalf("the commitment was not linked: %v", resp)
	}

	status, resp = f.post(commitmentPath(id), map[string]any{"commitment_id": hex.EncodeToString(cid)})
	mustStatus(t, status, http.StatusOK, resp)

	other := f.indexCommitment(f.seller.did, f.consumer.did, randBytes(t, 32))
	status, resp = f.post(commitmentPath(id), map[string]any{"commitment_id": hex.EncodeToString(other)})
	mustStatus(t, status, http.StatusConflict, resp)
}

func TestStrictOffersCommitmentFromOtherPartiesIsRefused(t *testing.T) {
	f := newOfferFixture(t, true)
	id := f.offer(true)

	wrongConsumer := f.indexCommitment(f.seller.did, f.stranger.did, randBytes(t, 32))
	status, resp := f.post(commitmentPath(id), map[string]any{"commitment_id": hex.EncodeToString(wrongConsumer)})
	mustStatus(t, status, http.StatusForbidden, resp)

	wrongProvider := f.indexCommitment(f.stranger.did, f.consumer.did, randBytes(t, 32))
	status, resp = f.post(commitmentPath(id), map[string]any{"commitment_id": hex.EncodeToString(wrongProvider)})
	mustStatus(t, status, http.StatusForbidden, resp)

	swapped := f.indexCommitment(f.consumer.did, f.seller.did, randBytes(t, 32))
	status, resp = f.post(commitmentPath(id), map[string]any{"commitment_id": hex.EncodeToString(swapped)})
	mustStatus(t, status, http.StatusForbidden, resp)
}

func TestStrictOffersCommitmentMustMatchTheSpec(t *testing.T) {
	f := newOfferFixture(t, true)
	id := f.offer(true)
	root := randBytes(t, 32)
	status, resp := f.post(specPath(id), f.specBody(id, f.seller, root, 3, 1000, soon()))
	mustStatus(t, status, http.StatusOK, resp)

	wrongRoot := f.indexCommitment(f.seller.did, f.consumer.did, randBytes(t, 32))
	status, resp = f.post(commitmentPath(id), map[string]any{"commitment_id": hex.EncodeToString(wrongRoot)})
	mustStatus(t, status, http.StatusConflict, resp)

	right := f.indexCommitment(f.seller.did, f.consumer.did, root)
	status, resp = f.post(commitmentPath(id), map[string]any{"commitment_id": hex.EncodeToString(right)})
	mustStatus(t, status, http.StatusOK, resp)
}

func TestStrictOffersCommitmentOnAnOfferThatIsNotAccepted(t *testing.T) {
	f := newOfferFixture(t, true)
	id := f.offer(false)
	cid := f.indexCommitment(f.seller.did, f.consumer.did, randBytes(t, 32))
	status, resp := f.post(commitmentPath(id), map[string]any{"commitment_id": hex.EncodeToString(cid)})
	mustStatus(t, status, http.StatusConflict, resp)
}

func TestStrictOffersCommitmentRejectsBadInput(t *testing.T) {
	f := newOfferFixture(t, true)
	id := f.offer(true)

	status, resp := f.post(commitmentPath(id), map[string]any{"commitment_id": "abcd"})
	mustStatus(t, status, http.StatusBadRequest, resp)

	status, resp = f.post(commitmentPath(id), map[string]any{"commitment_id": hex.EncodeToString(randBytes(t, 32)), "extra": 1})
	mustStatus(t, status, http.StatusBadRequest, resp)

	status, resp = f.post(commitmentPath(999999999), map[string]any{"commitment_id": hex.EncodeToString(randBytes(t, 32))})
	mustStatus(t, status, http.StatusNotFound, resp)
}

// --- the flag ---

// With ARTHNEURA_STRICT_OFFERS=0 the old unsigned routes still work, for
// clients that have not been updated.
func TestStrictOffersTurnedOffKeepsTheOldRoutes(t *testing.T) {
	f := newOfferFixture(t, false)
	id := f.offer(true)
	status, resp := f.post(specPath(id), map[string]any{
		"merkle_root": hex.EncodeToString(randBytes(t, 32)), "total_chunks": 3, "expires_in_blocks": 1000,
	})
	mustStatus(t, status, http.StatusOK, resp)

	status, resp = f.post(commitmentPath(id), map[string]any{"commitment_id": hex.EncodeToString(randBytes(t, 32))})
	mustStatus(t, status, http.StatusOK, resp)
}

// The indexer links an accepted offer to a new commitment and copies the
// commitment's root and chunk count onto it, but not the delivery window. The
// seller's matching signed spec must still be accepted and fill the window.
func TestStrictOffersSpecAfterAutoLink(t *testing.T) {
	f := newOfferFixture(t, true)
	offerID := f.offer(true)
	root := randBytes(t, 32)
	cid := randBytes(t, 32)
	if err := f.db.LinkOfferByParties(context.Background(), f.seller.did, f.consumer.did, cid, root, 3); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/v1/offers/%d/spec", offerID)
	exp := time.Now().Unix() + 600

	status, resp := f.post(path, f.specBody(offerID, f.seller, root, 3, 1000, exp))
	mustStatus(t, status, http.StatusOK, resp)
	off, err := f.db.GetOffer(context.Background(), offerID)
	if err != nil {
		t.Fatal(err)
	}
	if off.ExpiresInBlocks != 1000 {
		t.Fatalf("the spec must fill the delivery window, got %d", off.ExpiresInBlocks)
	}

	status, resp = f.post(path, f.specBody(offerID, f.seller, root, 3, 1000, exp))
	mustStatus(t, status, http.StatusOK, resp)

	status, resp = f.post(path, f.specBody(offerID, f.seller, root, 3, 2000, exp))
	mustStatus(t, status, http.StatusConflict, resp)

	status, resp = f.post(path, f.specBody(offerID, f.seller, randBytes(t, 32), 3, 1000, exp))
	mustStatus(t, status, http.StatusConflict, resp)
}
