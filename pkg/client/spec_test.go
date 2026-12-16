package client

import (
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/arthneura/arthneura-market/internal/announce"
	"github.com/arthneura/arthneura-market/internal/offersign"
)

var specNow = time.Unix(1_796_600_000, 0)

func specSeed() [32]byte {
	var s [32]byte
	copy(s[:], []byte("arthneura-spec-client-test-seed!"))
	return s
}

func TestBuildOfferSpecRequestVerifiesWithTheServerCode(t *testing.T) {
	did := strings.Repeat("a1", 32)
	root := strings.Repeat("b2", 32)
	req, err := BuildOfferSpecRequest(7, did, "0x"+root, 3, 1000, specSeed(), specNow)
	if err != nil {
		t.Fatal(err)
	}
	if req.Did != did || req.MerkleRoot != root {
		t.Fatalf("hex must be normalised: %+v", req)
	}
	if req.ExpiresAt != specNow.Add(SpecSignatureTTL).Unix() {
		t.Fatalf("unexpected expiry %d", req.ExpiresAt)
	}

	var did32, root32 [32]byte
	d, _ := hex.DecodeString(req.Did)
	r, _ := hex.DecodeString(req.MerkleRoot)
	copy(did32[:], d)
	copy(root32[:], r)
	sigb, _ := hex.DecodeString(req.Signature)
	var sig [64]byte
	copy(sig[:], sigb)
	_, pub, err := announce.SignMarket(specSeed(), []byte("probe"))
	if err != nil {
		t.Fatal(err)
	}
	msg := offersign.SpecMessage(7, did32, root32, 3, 1000, req.ExpiresAt)
	if err := announce.VerifyMarket(pub, sig, msg, req.ExpiresAt, 24*time.Hour, specNow); err != nil {
		t.Fatalf("the server would reject this request: %v", err)
	}
}

func TestBuildOfferSpecRequestRejectsBadInput(t *testing.T) {
	good := strings.Repeat("ab", 32)
	cases := []struct {
		name           string
		offerID        int64
		did, root      string
		chunks, blocks int64
	}{
		{"offer id zero", 0, good, good, 3, 1000},
		{"short did", 1, "abcd", good, 3, 1000},
		{"did not hex", 1, strings.Repeat("zz", 32), good, 3, 1000},
		{"short root", 1, good, "abcd", 3, 1000},
		{"zero chunks", 1, good, good, 0, 1000},
		{"zero blocks", 1, good, good, 3, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := BuildOfferSpecRequest(c.offerID, c.did, c.root, c.chunks, c.blocks, specSeed(), specNow); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestUnsignedOfferSpecRequestHasNoSignedFields(t *testing.T) {
	raw, err := json.Marshal(UnsignedOfferSpecRequest("0x"+strings.Repeat("ab", 32), 3, 1000))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if len(m) != 3 || m["merkle_root"] != strings.Repeat("ab", 32) {
		t.Fatalf("the old form must carry exactly the three old fields: %s", raw)
	}
}
