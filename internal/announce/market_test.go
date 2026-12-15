package announce

import (
	"testing"
	"time"
)

var marketNow = time.Unix(1_796_600_000, 0)

func TestMarketSignVerify(t *testing.T) {
	msg := []byte("some market message")
	sig, pub, err := SignMarket(v2Seed(), msg)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyMarket(pub, sig, msg, marketNow.Unix()+3600, 24*time.Hour, marketNow); err != nil {
		t.Fatalf("valid signature rejected: %v", err)
	}
}

func TestMarketRejectsATamperedMessage(t *testing.T) {
	sig, pub, err := SignMarket(v2Seed(), []byte("original"))
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyMarket(pub, sig, []byte("changed"), marketNow.Unix()+3600, 24*time.Hour, marketNow); err == nil {
		t.Fatal("a changed message must be rejected")
	}
}

func TestMarketRejectsAWrongKey(t *testing.T) {
	msg := []byte("message")
	sig, _, err := SignMarket(v2Seed(), msg)
	if err != nil {
		t.Fatal(err)
	}
	_, otherPub, err := SignMarket(v2OtherSeed(), msg)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyMarket(otherPub, sig, msg, marketNow.Unix()+3600, 24*time.Hour, marketNow); err == nil {
		t.Fatal("a signature from another key must be rejected")
	}
}

func TestMarketEnforcesTheExpiryWindow(t *testing.T) {
	msg := []byte("message")
	sig, pub, err := SignMarket(v2Seed(), msg)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]int64{
		"already expired":   marketNow.Unix() - 1,
		"expires right now": marketNow.Unix(),
		"too far ahead":     marketNow.Add(25 * time.Hour).Unix(),
	}
	for name, exp := range cases {
		t.Run(name, func(t *testing.T) {
			if err := VerifyMarket(pub, sig, msg, exp, 24*time.Hour, marketNow); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
	if err := VerifyMarket(pub, sig, msg, marketNow.Add(24*time.Hour).Unix(), 24*time.Hour, marketNow); err != nil {
		t.Fatalf("exactly the maximum lifetime must be accepted: %v", err)
	}
}

func TestMarketSignatureIsNotASubstrateSignature(t *testing.T) {
	msg := []byte("message")
	sig, pub, err := Sign(v2Seed(), msg)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyMarket(pub, sig, msg, marketNow.Unix()+3600, 24*time.Hour, marketNow); err == nil {
		t.Fatal("a signature under the substrate context must be rejected")
	}
}

func TestMarketUsesTheControllerKey(t *testing.T) {
	_, pubMarket, err := SignMarket(v2Seed(), []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	_, pubV1, err := Sign(v2Seed(), []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	if pubMarket != pubV1 {
		t.Fatal("market and v1 signing must use the same controller key")
	}
}
