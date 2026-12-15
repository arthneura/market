package announce

import (
	"fmt"
	"time"

	sr25519 "github.com/ChainSafe/go-schnorrkel"
)

// SignMarket signs an arbitrary market message (a delivery spec, for example)
// with the controller seed, under the same dedicated signing context as
// delivery announcements. A chain transaction signature, made under the
// "substrate" context, can therefore never verify as a market message.
func SignMarket(seed [32]byte, msg []byte) ([64]byte, [32]byte, error) {
	var sigOut [64]byte
	var pubOut [32]byte

	msk, err := sr25519.NewMiniSecretKeyFromRaw(seed)
	if err != nil {
		return sigOut, pubOut, err
	}
	kp := msk.ExpandEd25519()
	sig, err := kp.Sign(sr25519.NewSigningContext([]byte(signingContextV2), msg))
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

// VerifyMarket checks a SignMarket signature. expiresAt (unix seconds) must be
// in the future and at most maxLifetime ahead of now, so a leaked signature
// stops being usable after that window. maxLifetime <= 0 removes the upper
// limit.
func VerifyMarket(controllerPub [32]byte, sigBytes [64]byte, msg []byte, expiresAt int64, maxLifetime time.Duration, now time.Time) error {
	if expiresAt <= now.Unix() {
		return fmt.Errorf("signature has expired")
	}
	if maxLifetime > 0 && expiresAt > now.Add(maxLifetime).Unix() {
		return fmt.Errorf("signature expiry is too far in the future (max %s)", maxLifetime)
	}
	pub, err := sr25519.NewPublicKey(controllerPub)
	if err != nil {
		return err
	}
	var s sr25519.Signature
	if err := s.Decode(sigBytes); err != nil {
		return fmt.Errorf("bad signature")
	}
	ok, err := pub.Verify(&s, sr25519.NewSigningContext([]byte(signingContextV2), msg))
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("bad signature")
	}
	return nil
}
