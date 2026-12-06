package announce

import (
	"strings"
	"testing"
	"time"
)

func signedFor(t *testing.T, exp int64) ([32]byte, [64]byte, []byte) {
	t.Helper()
	var seed [32]byte
	copy(seed[:], []byte("arthneura-announce-test-seed-32b!"))
	msg := Message("aa", "https://example.com", exp)
	sig, pub, err := Sign(seed, msg)
	if err != nil {
		t.Fatal(err)
	}
	return pub, sig, msg
}

func TestVerifyBoundedOK(t *testing.T) {
	exp := time.Now().Add(time.Hour).Unix()
	pub, sig, msg := signedFor(t, exp)
	if err := VerifyBounded(pub, sig, msg, exp, MaxLifetime); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyBoundedRejectsFarExpiry(t *testing.T) {
	exp := time.Now().Add(48 * time.Hour).Unix()
	pub, sig, msg := signedFor(t, exp)
	if err := VerifyBounded(pub, sig, msg, exp, MaxLifetime); err == nil || !strings.Contains(err.Error(), "too far") {
		t.Fatalf("expected too-far error, got %v", err)
	}
	if err := Verify(pub, sig, msg, exp); err != nil {
		t.Fatalf("plain Verify must stay unchanged: %v", err)
	}
}

func TestVerifyBoundedRejectsExpired(t *testing.T) {
	exp := time.Now().Add(-time.Minute).Unix()
	pub, sig, msg := signedFor(t, exp)
	if err := VerifyBounded(pub, sig, msg, exp, MaxLifetime); err == nil {
		t.Fatal("expected expired error")
	}
}

func TestValidateURL(t *testing.T) {
	good := []string{
		"https://example.com",
		"https://example.com/path/to?x=1",
		"http://203.0.113.5:8090",
		"http://127.0.0.1:8090",
		"HTTPS://Example.com",
	}
	for _, u := range good {
		if err := ValidateURL(u); err != nil {
			t.Errorf("%q should be valid: %v", u, err)
		}
	}
	bad := []string{
		"",
		"ftp://example.com",
		"javascript:alert(1)",
		"file:///etc/passwd",
		"http://",
		"https://user:pw@example.com",
		"http://exa mple.com",
		"https://example.com/\nx",
		"https://example.com/" + strings.Repeat("a", 3000),
	}
	for _, u := range bad {
		if err := ValidateURL(u); err == nil {
			t.Errorf("%q should be rejected", u)
		}
	}
}
