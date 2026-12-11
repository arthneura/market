package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/arthneura/arthneura-market/internal/announce"
	"github.com/arthneura/arthneura-market/internal/delivery"
	"github.com/vedhavyas/go-subkey/v2"
	"github.com/vedhavyas/go-subkey/v2/sr25519"
)

var testNow = time.Unix(1_796_600_000, 0)

const testID = "0102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f20"

func TestDevSeedsMatchTheSubstrateDevKeys(t *testing.T) {
	for who, uri := range map[string]string{"alice": "//Alice", "bob": "//Bob"} {
		t.Run(who, func(t *testing.T) {
			t.Setenv("SIGNER", who)
			seed, err := loadSeed()
			if err != nil {
				t.Fatal(err)
			}
			_, pub, err := announce.Sign(seed, []byte("x"))
			if err != nil {
				t.Fatal(err)
			}
			kp, err := subkey.DeriveKeyPair(sr25519.Scheme{}, uri)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(pub[:], kp.Public()) {
				t.Fatalf("seed for %s does not give the %s key", who, uri)
			}
		})
	}
}

func TestLoadSeed(t *testing.T) {
	t.Setenv("SIGNER", "")
	t.Setenv("ANNOUNCE_SEED", "")
	if _, err := loadSeed(); err == nil {
		t.Fatal("no signer configured must be an error")
	}

	t.Setenv("ANNOUNCE_SEED", "zz")
	if _, err := loadSeed(); err == nil {
		t.Fatal("a bad hex seed must be an error")
	}

	t.Setenv("ANNOUNCE_SEED", strings.Repeat("ab", 31))
	if _, err := loadSeed(); err == nil {
		t.Fatal("a seed of the wrong length must be an error")
	}

	t.Setenv("ANNOUNCE_SEED", "0x"+strings.Repeat("ab", 32))
	seed, err := loadSeed()
	if err != nil {
		t.Fatal(err)
	}
	if seed[0] != 0xab || seed[31] != 0xab {
		t.Fatal("seed was not read correctly")
	}
}

func testSeed() [32]byte {
	var seed [32]byte
	copy(seed[:], []byte("arthneura-announce-test-seed-32b!"))
	return seed
}

func TestAnnounceV2BodyIsAcceptedByVerify(t *testing.T) {
	body, pub, err := announceV2(testID, "https://provider.example.com:8443", 7, time.Hour, testSeed(), testNow, false)
	if err != nil {
		t.Fatal(err)
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatal(err)
	}
	if len(raw) != 2 || raw["descriptor"] == nil || raw["signature"] == nil {
		t.Fatalf("body must have exactly descriptor and signature: %s", body)
	}

	d, err := delivery.Parse(raw["descriptor"])
	if err != nil {
		t.Fatal(err)
	}
	if d.Seq != 7 || d.BaseURL != "https://provider.example.com:8443" || d.Method != "https" {
		t.Fatalf("unexpected descriptor: %+v", d)
	}
	if d.ExpiresAt != testNow.Add(time.Hour).Unix() {
		t.Fatalf("unexpected expiry: %d", d.ExpiresAt)
	}

	var sigHex string
	if err := json.Unmarshal(raw["signature"], &sigHex); err != nil {
		t.Fatal(err)
	}
	sigBytes, err := hex.DecodeString(sigHex)
	if err != nil || len(sigBytes) != 64 {
		t.Fatalf("signature must be 64 bytes of hex: %q", sigHex)
	}
	var sig [64]byte
	copy(sig[:], sigBytes)

	id, err := parseCommitmentID(testID)
	if err != nil {
		t.Fatal(err)
	}
	if err := announce.VerifyDescriptor(pub, sig, id, d, delivery.Options{Now: testNow}); err != nil {
		t.Fatalf("the market would reject this announcement: %v", err)
	}
}

func TestAnnounceV2AcceptsA0xPrefixedID(t *testing.T) {
	if _, _, err := announceV2("0x"+testID, "https://provider.example.com", 1, time.Hour, testSeed(), testNow, false); err != nil {
		t.Fatal(err)
	}
}

func TestAnnounceV2RejectsBadInput(t *testing.T) {
	cases := []struct {
		name    string
		id      string
		baseURL string
		seq     uint64
		ttl     time.Duration
	}{
		{"short id", "abcd", "https://provider.example.com", 1, time.Hour},
		{"id not hex", strings.Repeat("zz", 32), "https://provider.example.com", 1, time.Hour},
		{"empty base url", testID, "", 1, time.Hour},
		{"localhost", testID, "https://localhost:8443", 1, time.Hour},
		{"loopback address", testID, "https://127.0.0.1:8443", 1, time.Hour},
		{"private address", testID, "https://10.0.0.5", 1, time.Hour},
		{"plain http", testID, "http://provider.example.com", 1, time.Hour},
		{"credentials", testID, "https://user:pw@provider.example.com", 1, time.Hour},
		{"ttl too long", testID, "https://provider.example.com", 1, 25 * time.Hour},
		{"zero ttl", testID, "https://provider.example.com", 1, 0},
		{"negative ttl", testID, "https://provider.example.com", 1, -time.Minute},
		{"zero seq", testID, "https://provider.example.com", 0, time.Hour},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, _, err := announceV2(c.id, c.baseURL, c.seq, c.ttl, testSeed(), testNow, false); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestAnnounceV2DevFlagAllowsLocalHttp(t *testing.T) {
	body, pub, err := announceV2(testID, "http://127.0.0.1:8090", 1, time.Hour, testSeed(), testNow, true)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Descriptor json.RawMessage `json:"descriptor"`
		Signature  string          `json:"signature"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	d, err := delivery.Parse(out.Descriptor)
	if err != nil {
		t.Fatal(err)
	}
	if d.Method != "http" {
		t.Fatalf("method should be http, got %q", d.Method)
	}
	sigBytes, _ := hex.DecodeString(out.Signature)
	var sig [64]byte
	copy(sig[:], sigBytes)
	id, _ := parseCommitmentID(testID)
	if err := announce.VerifyDescriptor(pub, sig, id, d, delivery.Options{Now: testNow, AllowLocal: true}); err != nil {
		t.Fatalf("local announcement should verify with the dev flag: %v", err)
	}
}
