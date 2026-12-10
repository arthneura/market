package announce

import (
	"fmt"

	sr25519 "github.com/ChainSafe/go-schnorrkel"

	"github.com/arthneura/arthneura-market/internal/delivery"
)

const (
	// DomainV2 prefixes every v2 message so it can never be confused with
	// another kind of signed message.
	DomainV2 = "arthneura-deliver-v2"

	// signingContextV2 is the schnorrkel signing context for market messages.
	// It differs from "substrate", the context chain transactions are signed
	// under, so a signature made for one can never verify as the other even
	// though the provider uses the same controller key.
	signingContextV2 = "arthneura-market"
)

// DescriptorMessage is the exact byte string a provider signs to announce a
// delivery descriptor for a commitment:
//
//	DomainV2 || 0x00 || commitment_id (32 bytes) || descriptor_hash (32 bytes)
//
// Every field has a fixed length, so two different (commitment, descriptor)
// pairs can never produce the same message. The descriptor hash covers
// base_url, seq and expires_at.
func DescriptorMessage(commitmentID, descriptorHash [32]byte) []byte {
	msg := make([]byte, 0, len(DomainV2)+1+32+32)
	msg = append(msg, DomainV2...)
	msg = append(msg, 0)
	msg = append(msg, commitmentID[:]...)
	msg = append(msg, descriptorHash[:]...)
	return msg
}

// SignDescriptor signs a descriptor announcement with the provider's
// controller seed. It returns the signature and the controller's public key.
func SignDescriptor(seed, commitmentID [32]byte, d delivery.Descriptor) ([64]byte, [32]byte, error) {
	var sigOut [64]byte
	var pubOut [32]byte

	msk, err := sr25519.NewMiniSecretKeyFromRaw(seed)
	if err != nil {
		return sigOut, pubOut, err
	}
	kp := msk.ExpandEd25519()
	t := sr25519.NewSigningContext([]byte(signingContextV2), DescriptorMessage(commitmentID, d.Hash()))
	sig, err := kp.Sign(t)
	if err != nil {
		return sigOut, pubOut, err
	}
	enc := sig.Encode()
	copy(sigOut[:], enc[:])

	pub, err := kp.Public()
	if err != nil {
		return sigOut, pubOut, err
	}
	pubOut = pub.Encode()
	return sigOut, pubOut, nil
}

// VerifyDescriptor checks an announcement: the descriptor must be valid right
// now (public host, expiry inside the allowed window, seq >= 1) and the
// signature must be the controller's over this commitment and this exact
// descriptor.
//
// It does not compare seq with earlier announcements; the store enforces that
// atomically when it saves the descriptor.
func VerifyDescriptor(controllerPub [32]byte, sigBytes [64]byte, commitmentID [32]byte, d delivery.Descriptor, opt delivery.Options) error {
	if err := d.Validate(opt); err != nil {
		return err
	}
	pub, err := sr25519.NewPublicKey(controllerPub)
	if err != nil {
		return err
	}
	var s sr25519.Signature
	if err := s.Decode(sigBytes); err != nil {
		return fmt.Errorf("bad signature")
	}
	t := sr25519.NewSigningContext([]byte(signingContextV2), DescriptorMessage(commitmentID, d.Hash()))
	ok, err := pub.Verify(&s, t)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("bad signature")
	}
	return nil
}
