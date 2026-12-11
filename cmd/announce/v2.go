package main

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/arthneura/arthneura-market/internal/announce"
	"github.com/arthneura/arthneura-market/internal/delivery"
)

// devSeeds are the public Substrate development seeds for //Alice and //Bob.
// Everyone knows them, so a signature made with them proves nothing: use them
// for local demos only. A test checks they match the //Alice and //Bob keys.
var devSeeds = map[string]string{
	"alice": "e5be9a5092b81bca64be81d212e7f2f9eba183bb7a90954f7b76361f6edb5c0a",
	"bob":   "398f0c28f98885e046333d4a41c19cee4c37368a9832c6502f6cfd182e2aef89",
}

// loadSeed returns the controller seed: a dev key when SIGNER is alice or bob,
// otherwise the 32-byte hex in ANNOUNCE_SEED.
func loadSeed() ([32]byte, error) {
	var seed [32]byte
	if h, ok := devSeeds[os.Getenv("SIGNER")]; ok {
		b, err := hex.DecodeString(h)
		if err != nil || len(b) != 32 {
			return seed, errSeed{}
		}
		copy(seed[:], b)
		return seed, nil
	}
	b, err := hex.DecodeString(strings.TrimPrefix(os.Getenv("ANNOUNCE_SEED"), "0x"))
	if err != nil || len(b) != 32 {
		return seed, errSeed{}
	}
	copy(seed[:], b)
	return seed, nil
}

func parseCommitmentID(s string) ([32]byte, error) {
	var id [32]byte
	b, err := hex.DecodeString(strings.TrimPrefix(strings.TrimSpace(s), "0x"))
	if err != nil || len(b) != 32 {
		return id, fmt.Errorf("-id must be a 32-byte hex commitment id")
	}
	copy(id[:], b)
	return id, nil
}

// announceV2 builds the request body for POST /v1/commitments/{id}/delivery:
// the descriptor and the controller's signature over it. The descriptor is
// validated first with the same rules the market applies.
func announceV2(idHex, baseURL string, seq uint64, ttl time.Duration, seed [32]byte, now time.Time, allowLocal bool) ([]byte, [32]byte, error) {
	var pub [32]byte
	id, err := parseCommitmentID(idHex)
	if err != nil {
		return nil, pub, err
	}
	method := delivery.MethodHTTPS
	if strings.HasPrefix(baseURL, "http://") {
		method = "http"
	}
	d := delivery.Descriptor{
		V:         delivery.Version,
		Method:    method,
		BaseURL:   baseURL,
		Seq:       seq,
		ExpiresAt: now.Add(ttl).Unix(),
	}
	if err := d.Validate(delivery.Options{AllowLocal: allowLocal, Now: now}); err != nil {
		return nil, pub, err
	}
	sig, pub, err := announce.SignDescriptor(seed, id, d)
	if err != nil {
		return nil, pub, err
	}
	body, err := json.Marshal(struct {
		Descriptor delivery.Descriptor `json:"descriptor"`
		Signature  string              `json:"signature"`
	}{d, hex.EncodeToString(sig[:])})
	if err != nil {
		return nil, pub, err
	}
	return body, pub, nil
}

// runV2 prints the request body on stdout (ready to pipe into curl) and the
// controller key and seq on stderr.
func runV2(idHex, baseURL string, seq uint64, ttl time.Duration) {
	seed, err := loadSeed()
	if err != nil {
		log.Fatal(err)
	}
	now := time.Now()
	if seq == 0 {
		seq = uint64(now.Unix())
	}
	allowLocal := os.Getenv("ARTHNEURA_ALLOW_LOCAL_DELIVERY") == "1"
	body, pub, err := announceV2(idHex, baseURL, seq, ttl, seed, now, allowLocal)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Fprintf(os.Stderr, "controller public key: %s\nseq: %d\n", hex.EncodeToString(pub[:]), seq)
	fmt.Println(string(body))
}
