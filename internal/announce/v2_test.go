package announce

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/arthneura/arthneura-market/internal/delivery"
)

var v2Now = time.Unix(1_796_600_000, 0)

func v2Opts() delivery.Options { return delivery.Options{Now: v2Now} }

func v2Seed() [32]byte {
	var seed [32]byte
	copy(seed[:], []byte("arthneura-announce-test-seed-32b!"))
	return seed
}

func v2OtherSeed() [32]byte {
	var seed [32]byte
	copy(seed[:], []byte("another-test-seed-for-wrong-key!!"))
	return seed
}

func v2CommitmentID() [32]byte {
	var id [32]byte
	for i := range id {
		id[i] = byte(i + 1)
	}
	return id
}

func v2Descriptor() delivery.Descriptor {
	return delivery.Descriptor{
		V:         1,
		Method:    "https",
		BaseURL:   "https://provider.example.com:8443",
		Seq:       3,
		ExpiresAt: v2Now.Unix() + 3600,
	}
}

func TestDescriptorMessageLayout(t *testing.T) {
	id := v2CommitmentID()
	hash := v2Descriptor().Hash()
	msg := DescriptorMessage(id, hash)

	if len(msg) != len(DomainV2)+1+32+32 {
		t.Fatalf("unexpected message length %d", len(msg))
	}
	if !bytes.HasPrefix(msg, []byte(DomainV2)) {
		t.Fatal("message must start with the domain")
	}
	if msg[len(DomainV2)] != 0 {
		t.Fatal("domain must be followed by a zero byte")
	}
	if !bytes.Equal(msg[len(DomainV2)+1:len(DomainV2)+33], id[:]) {
		t.Fatal("commitment id must follow the separator")
	}
	if !bytes.Equal(msg[len(DomainV2)+33:], hash[:]) {
		t.Fatal("descriptor hash must come last")
	}
	if !bytes.Equal(msg, DescriptorMessage(id, hash)) {
		t.Fatal("message must be deterministic")
	}
}

func TestSignVerifyDescriptor(t *testing.T) {
	id := v2CommitmentID()
	d := v2Descriptor()
	sig, pub, err := SignDescriptor(v2Seed(), id, d)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyDescriptor(pub, sig, id, d, v2Opts()); err != nil {
		t.Fatalf("valid announcement rejected: %v", err)
	}
}

func TestSignDescriptorReturnsTheControllerKey(t *testing.T) {
	_, pubV2, err := SignDescriptor(v2Seed(), v2CommitmentID(), v2Descriptor())
	if err != nil {
		t.Fatal(err)
	}
	_, pubV1, err := Sign(v2Seed(), []byte("anything"))
	if err != nil {
		t.Fatal(err)
	}
	if pubV1 != pubV2 {
		t.Fatal("v1 and v2 must use the same controller key")
	}
}

func TestVerifyDescriptorRejectsTampering(t *testing.T) {
	id := v2CommitmentID()
	d := v2Descriptor()
	sig, pub, err := SignDescriptor(v2Seed(), id, d)
	if err != nil {
		t.Fatal(err)
	}

	otherID := id
	otherID[0] ^= 0xff

	cases := []struct {
		name string
		id   [32]byte
		d    delivery.Descriptor
	}{
		{"other commitment", otherID, d},
		{"other base_url", id, func() delivery.Descriptor { x := d; x.BaseURL = "https://evil.example.com"; return x }()},
		{"other seq", id, func() delivery.Descriptor { x := d; x.Seq++; return x }()},
		{"other expiry", id, func() delivery.Descriptor { x := d; x.ExpiresAt++; return x }()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := VerifyDescriptor(pub, sig, c.id, c.d, v2Opts()); err == nil {
				t.Fatal("tampered announcement must be rejected")
			}
		})
	}
}

func TestVerifyDescriptorRejectsWrongKey(t *testing.T) {
	id := v2CommitmentID()
	d := v2Descriptor()
	sig, _, err := SignDescriptor(v2Seed(), id, d)
	if err != nil {
		t.Fatal(err)
	}
	_, otherPub, err := SignDescriptor(v2OtherSeed(), id, d)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyDescriptor(otherPub, sig, id, d, v2Opts()); err == nil {
		t.Fatal("a signature from another key must be rejected")
	}
}

func TestVerifyDescriptorRejectsDamagedSignature(t *testing.T) {
	id := v2CommitmentID()
	d := v2Descriptor()
	sig, pub, err := SignDescriptor(v2Seed(), id, d)
	if err != nil {
		t.Fatal(err)
	}
	sig[10] ^= 0x01
	if err := VerifyDescriptor(pub, sig, id, d, v2Opts()); err == nil {
		t.Fatal("a damaged signature must be rejected")
	}
	var zero [64]byte
	if err := VerifyDescriptor(pub, zero, id, d, v2Opts()); err == nil {
		t.Fatal("an all-zero signature must be rejected")
	}
}

func TestVerifyDescriptorValidatesTheDescriptorFirst(t *testing.T) {
	id := v2CommitmentID()

	local := v2Descriptor()
	local.BaseURL = "https://127.0.0.1:8443"
	sig, pub, err := SignDescriptor(v2Seed(), id, local)
	if err != nil {
		t.Fatal(err)
	}
	err = VerifyDescriptor(pub, sig, id, local, v2Opts())
	if !errors.Is(err, delivery.ErrInvalid) {
		t.Fatalf("a correctly signed but local descriptor must fail validation, got %v", err)
	}

	expired := v2Descriptor()
	expired.ExpiresAt = v2Now.Unix() - 1
	sig, pub, err = SignDescriptor(v2Seed(), id, expired)
	if err != nil {
		t.Fatal(err)
	}
	err = VerifyDescriptor(pub, sig, id, expired, v2Opts())
	if !errors.Is(err, delivery.ErrInvalid) {
		t.Fatalf("a correctly signed but expired descriptor must fail validation, got %v", err)
	}
}

func TestVerifyDescriptorHonoursTheDevFlag(t *testing.T) {
	id := v2CommitmentID()
	d := delivery.Descriptor{
		V:         1,
		Method:    "http",
		BaseURL:   "http://127.0.0.1:8090",
		Seq:       1,
		ExpiresAt: v2Now.Unix() + 600,
	}
	sig, pub, err := SignDescriptor(v2Seed(), id, d)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyDescriptor(pub, sig, id, d, v2Opts()); err == nil {
		t.Fatal("a local descriptor must be rejected without the dev flag")
	}
	dev := delivery.Options{Now: v2Now, AllowLocal: true}
	if err := VerifyDescriptor(pub, sig, id, d, dev); err != nil {
		t.Fatalf("the dev flag should allow it: %v", err)
	}
}

// A signature made under the chain's "substrate" context over the very same
// message bytes must not verify as a market announcement.
func TestSubstrateContextSignatureDoesNotVerifyAsV2(t *testing.T) {
	id := v2CommitmentID()
	d := v2Descriptor()
	sig, pub, err := Sign(v2Seed(), DescriptorMessage(id, d.Hash()))
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyDescriptor(pub, sig, id, d, v2Opts()); err == nil {
		t.Fatal("a signature under the substrate context must be rejected")
	}
}

func TestV1SignatureDoesNotVerifyAsV2(t *testing.T) {
	id := v2CommitmentID()
	d := v2Descriptor()
	msg := Message("0102", d.BaseURL, d.ExpiresAt)
	sig, pub, err := Sign(v2Seed(), msg)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyDescriptor(pub, sig, id, d, v2Opts()); err == nil {
		t.Fatal("a v1 signature must be rejected as v2")
	}
}
