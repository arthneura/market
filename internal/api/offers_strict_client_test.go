package api

import (
	"encoding/hex"
	"net/http"
	"testing"
	"time"

	"github.com/arthneura/arthneura-market/pkg/client"
)

// These tests send what the real client code builds, so the client and the
// server cannot drift apart on the message layout.

func TestStrictOffersSpecBuiltByTheClientLibrary(t *testing.T) {
	f := newOfferFixture(t, true)
	id := f.offer(true)
	root := hex.EncodeToString(randBytes(t, 32))

	req, err := client.BuildOfferSpecRequest(id, f.seller.hex, root, 3, 1000, f.seller.seed, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	status, resp := f.post(specPath(id), req)
	mustStatus(t, status, http.StatusOK, resp)
	if resp["merkle_root"] != root {
		t.Fatalf("the spec was not stored: %v", resp)
	}
}

func TestStrictOffersRefusesTheOldUnsignedClientRequest(t *testing.T) {
	f := newOfferFixture(t, true)
	id := f.offer(true)
	status, resp := f.post(specPath(id), client.UnsignedOfferSpecRequest(hex.EncodeToString(randBytes(t, 32)), 3, 1000))
	mustStatus(t, status, http.StatusBadRequest, resp)
}

func TestStrictOffersRefusesAClientRequestSignedByTheWrongKey(t *testing.T) {
	f := newOfferFixture(t, true)
	id := f.offer(true)
	req, err := client.BuildOfferSpecRequest(id, f.seller.hex, hex.EncodeToString(randBytes(t, 32)), 3, 1000, f.consumer.seed, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	status, resp := f.post(specPath(id), req)
	mustStatus(t, status, http.StatusForbidden, resp)
}

// A signed request also works against a market that has not turned strict
// offers on: the old route ignores the extra fields.
func TestSignedClientRequestAlsoWorksOnTheOldRoute(t *testing.T) {
	f := newOfferFixture(t, false)
	id := f.offer(true)
	root := hex.EncodeToString(randBytes(t, 32))
	req, err := client.BuildOfferSpecRequest(id, f.seller.hex, root, 3, 1000, f.seller.seed, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	status, resp := f.post(specPath(id), req)
	mustStatus(t, status, http.StatusOK, resp)
	if resp["merkle_root"] != root {
		t.Fatalf("the spec was not stored: %v", resp)
	}
}
