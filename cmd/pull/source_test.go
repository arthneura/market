package main

import (
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/arthneura/arthneura-market/internal/announce"
	"github.com/arthneura/arthneura-market/internal/delivery"
)

var pickNow = time.Unix(1_796_600_000, 0)

const pickID = "0102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f20"

func pickOpts() delivery.Options { return delivery.Options{Now: pickNow} }

func pickSeed() [32]byte {
	var s [32]byte
	copy(s[:], []byte("arthneura-pull-test-seed-32byte!!"))
	return s
}

func pickDescriptor() delivery.Descriptor {
	return delivery.Descriptor{
		V:         1,
		Method:    "https",
		BaseURL:   "https://provider.example.com:8443",
		Seq:       4,
		ExpiresAt: pickNow.Unix() + 3600,
	}
}

func pickID32(t *testing.T) [32]byte {
	t.Helper()
	var id [32]byte
	b, err := hex.DecodeString(pickID)
	if err != nil || len(b) != 32 {
		t.Fatal("bad test id")
	}
	copy(id[:], b)
	return id
}

// announcedFor signs d the way a provider would and returns the announcement
// together with the controller public key.
func announcedFor(t *testing.T, d delivery.Descriptor) (*announced, [32]byte) {
	t.Helper()
	sig, pub, err := announce.SignDescriptor(pickSeed(), pickID32(t), d)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return &announced{Descriptor: raw, Signature: hex.EncodeToString(sig[:])}, pub
}

func TestPickSourceUsesTheDescriptorOverTheLegacyURL(t *testing.T) {
	a, _ := announcedFor(t, pickDescriptor())
	c := commitment{Delivery: a, DeliverURL: "http://legacy.example.com:8090"}
	src, err := pickSource(c, pickID, nil, pickOpts(), false)
	if err != nil {
		t.Fatal(err)
	}
	if src.base != "https://provider.example.com:8443" || src.legacy || src.verified {
		t.Fatalf("unexpected source: %+v", src)
	}
}

func TestPickSourceVerifiesTheSignatureWhenAControllerIsGiven(t *testing.T) {
	a, pub := announcedFor(t, pickDescriptor())
	src, err := pickSource(commitment{Delivery: a}, pickID, &pub, pickOpts(), false)
	if err != nil {
		t.Fatal(err)
	}
	if !src.verified {
		t.Fatal("the source must be marked verified")
	}
}

func TestPickSourceRejectsTheWrongController(t *testing.T) {
	a, _ := announcedFor(t, pickDescriptor())
	var other [32]byte
	other[0] = 1
	if _, err := pickSource(commitment{Delivery: a}, pickID, &other, pickOpts(), false); err == nil {
		t.Fatal("a signature checked against the wrong key must be refused")
	}
}

func TestPickSourceRejectsATamperedDescriptor(t *testing.T) {
	a, pub := announcedFor(t, pickDescriptor())
	evil := pickDescriptor()
	evil.BaseURL = "https://evil.example.com"
	raw, _ := json.Marshal(evil)
	a.Descriptor = raw // signature still belongs to the original descriptor
	if _, err := pickSource(commitment{Delivery: a}, pickID, &pub, pickOpts(), false); err == nil {
		t.Fatal("a descriptor that does not match its signature must be refused")
	}
}

func TestPickSourceRejectsAnAnnouncementForAnotherCommitment(t *testing.T) {
	a, pub := announcedFor(t, pickDescriptor())
	other := strings.Repeat("ab", 32)
	if _, err := pickSource(commitment{Delivery: a}, other, &pub, pickOpts(), false); err == nil {
		t.Fatal("a signature made for another commitment must be refused")
	}
}

// A bad descriptor must not silently fall back to the legacy URL.
func TestPickSourceDoesNotFallBackFromABadDescriptor(t *testing.T) {
	bad := pickDescriptor()
	bad.BaseURL = "https://127.0.0.1:8443"
	a, _ := announcedFor(t, bad)
	c := commitment{Delivery: a, DeliverURL: "http://legacy.example.com:8090"}
	if _, err := pickSource(c, pickID, nil, pickOpts(), false); err == nil {
		t.Fatal("a local descriptor must be refused, not replaced by the legacy URL")
	}
}

func TestPickSourceRejectsAnExpiredDescriptor(t *testing.T) {
	old := pickDescriptor()
	old.ExpiresAt = pickNow.Unix() - 10
	a, _ := announcedFor(t, old)
	if _, err := pickSource(commitment{Delivery: a}, pickID, nil, pickOpts(), false); err == nil {
		t.Fatal("an expired descriptor must be refused")
	}
}

func TestPickSourceDevFlagAllowsALocalDescriptor(t *testing.T) {
	local := delivery.Descriptor{
		V:         1,
		Method:    "http",
		BaseURL:   "http://127.0.0.1:8090",
		Seq:       1,
		ExpiresAt: pickNow.Unix() + 600,
	}
	a, _ := announcedFor(t, local)
	c := commitment{Delivery: a}
	if _, err := pickSource(c, pickID, nil, pickOpts(), false); err == nil {
		t.Fatal("a local descriptor must be refused without the dev flag")
	}
	dev := delivery.Options{Now: pickNow, AllowLocal: true}
	src, err := pickSource(c, pickID, nil, dev, false)
	if err != nil {
		t.Fatal(err)
	}
	if src.base != "http://127.0.0.1:8090" {
		t.Fatalf("unexpected base %q", src.base)
	}
}

func TestPickSourceFallsBackToTheLegacyURLWhenThereIsNoDescriptor(t *testing.T) {
	src, err := pickSource(commitment{DeliverURL: "http://127.0.0.1:8090/"}, pickID, nil, pickOpts(), false)
	if err != nil {
		t.Fatal(err)
	}
	if !src.legacy || src.base != "http://127.0.0.1:8090" {
		t.Fatalf("unexpected source: %+v", src)
	}
}

func TestPickSourceCanRefuseTheLegacyURL(t *testing.T) {
	if _, err := pickSource(commitment{DeliverURL: "http://127.0.0.1:8090"}, pickID, nil, pickOpts(), true); err == nil {
		t.Fatal("PULL_REQUIRE_DESCRIPTOR must refuse the legacy URL")
	}
}

func TestPickSourceNothingAnnounced(t *testing.T) {
	if _, err := pickSource(commitment{}, pickID, nil, pickOpts(), false); err == nil {
		t.Fatal("a commitment with no announcement must be an error")
	}
}

func TestPickSourceRejectsAMalformedAnnouncement(t *testing.T) {
	cases := map[string]*announced{
		"not json":         {Descriptor: json.RawMessage(`"x"`), Signature: strings.Repeat("00", 64)},
		"unknown field":    {Descriptor: json.RawMessage(`{"v":1,"method":"https","base_url":"https://a.example.com","seq":1,"expires_at":1,"x":1}`), Signature: strings.Repeat("00", 64)},
		"empty descriptor": {Descriptor: nil, Signature: strings.Repeat("00", 64)},
	}
	for name, a := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := pickSource(commitment{Delivery: a}, pickID, nil, pickOpts(), false); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestPickSourceRejectsABadSignatureEncoding(t *testing.T) {
	a, pub := announcedFor(t, pickDescriptor())
	a.Signature = "abcd"
	if _, err := pickSource(commitment{Delivery: a}, pickID, &pub, pickOpts(), false); err == nil {
		t.Fatal("a short signature must be refused")
	}
}

func TestControllerFromEnv(t *testing.T) {
	t.Setenv("PROVIDER_CONTROLLER", "")
	k, err := controllerFromEnv()
	if err != nil || k != nil {
		t.Fatalf("unset must give nil, nil: %v %v", k, err)
	}

	t.Setenv("PROVIDER_CONTROLLER", "zz")
	if _, err := controllerFromEnv(); err == nil {
		t.Fatal("bad hex must be an error")
	}

	t.Setenv("PROVIDER_CONTROLLER", strings.Repeat("ab", 31))
	if _, err := controllerFromEnv(); err == nil {
		t.Fatal("a key of the wrong length must be an error")
	}

	t.Setenv("PROVIDER_CONTROLLER", "0x"+strings.Repeat("ab", 32))
	k, err = controllerFromEnv()
	if err != nil || k == nil || k[0] != 0xab || k[31] != 0xab {
		t.Fatalf("a valid key must be read: %v %v", k, err)
	}
}
