package delivery

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"
)

var testNow = time.Unix(1_796_600_000, 0)

func opts() Options { return Options{Now: testNow} }

func validDescriptor() Descriptor {
	return Descriptor{
		V:         1,
		Method:    "https",
		BaseURL:   "https://provider.example.com:8443",
		Seq:       7,
		ExpiresAt: testNow.Unix() + 3600,
	}
}

func TestValidateOK(t *testing.T) {
	if err := validDescriptor().Validate(opts()); err != nil {
		t.Fatal(err)
	}
}

func TestValidateExpiryBoundary(t *testing.T) {
	d := validDescriptor()
	d.ExpiresAt = testNow.Add(MaxLifetime).Unix()
	if err := d.Validate(opts()); err != nil {
		t.Fatalf("exactly MaxLifetime ahead must be accepted: %v", err)
	}
}

func TestValidateFieldErrors(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(*Descriptor)
		wantErr string
	}{
		{"wrong version", func(d *Descriptor) { d.V = 2 }, "v must be"},
		{"zero version", func(d *Descriptor) { d.V = 0 }, "v must be"},
		{"unknown method", func(d *Descriptor) { d.Method = "ipfs" }, "method must be"},
		{"http without dev flag", func(d *Descriptor) {
			d.Method = "http"
			d.BaseURL = "http://example.com"
		}, "method must be"},
		{"zero seq", func(d *Descriptor) { d.Seq = 0 }, "seq must be"},
		{"already expired", func(d *Descriptor) { d.ExpiresAt = testNow.Unix() - 1 }, "in the past"},
		{"expires right now", func(d *Descriptor) { d.ExpiresAt = testNow.Unix() }, "in the past"},
		{"unset expiry", func(d *Descriptor) { d.ExpiresAt = 0 }, "in the past"},
		{"too far ahead", func(d *Descriptor) { d.ExpiresAt = testNow.Add(MaxLifetime).Unix() + 1 }, "ahead"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := validDescriptor()
			c.mutate(&d)
			err := d.Validate(opts())
			if err == nil {
				t.Fatal("expected an error")
			}
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("error should wrap ErrInvalid: %v", err)
			}
			if !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("error %q should mention %q", err, c.wantErr)
			}
		})
	}
}

func TestValidateHTTPAllowedOnlyWithDevFlag(t *testing.T) {
	d := Descriptor{
		V:         1,
		Method:    "http",
		BaseURL:   "http://127.0.0.1:8090",
		Seq:       1,
		ExpiresAt: testNow.Unix() + 60,
	}
	if err := d.Validate(opts()); err == nil {
		t.Fatal("http to localhost must be rejected without the dev flag")
	}
	if err := d.Validate(Options{Now: testNow, AllowLocal: true}); err != nil {
		t.Fatalf("dev flag should allow it: %v", err)
	}
}

func TestExpired(t *testing.T) {
	d := validDescriptor()
	if d.Expired(testNow) {
		t.Fatal("should not be expired yet")
	}
	if !d.Expired(time.Unix(d.ExpiresAt, 0)) {
		t.Fatal("should be expired at expires_at")
	}
}

func TestParseRoundTrip(t *testing.T) {
	d := validDescriptor()
	got, err := Parse(d.Canonical())
	if err != nil {
		t.Fatal(err)
	}
	if got != d {
		t.Fatalf("round trip changed the descriptor: %+v vs %+v", got, d)
	}
}

func TestParseRejects(t *testing.T) {
	cases := map[string]string{
		"empty":         ``,
		"not json":      `hello`,
		"unknown field": `{"v":1,"method":"https","base_url":"https://a.example.com","seq":1,"expires_at":1,"token":"x"}`,
		"trailing data": `{"v":1,"method":"https","base_url":"https://a.example.com","seq":1,"expires_at":1}{}`,
		"negative seq":  `{"v":1,"method":"https","base_url":"https://a.example.com","seq":-1,"expires_at":1}`,
		"wrong type":    `{"v":"1","method":"https","base_url":"https://a.example.com","seq":1,"expires_at":1}`,
		"too large":     `{"v":1,"method":"` + strings.Repeat("a", MaxDescriptorBytes) + `"}`,
		"array":         `[1,2,3]`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(raw))
			if err == nil {
				t.Fatal("expected an error")
			}
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("error should wrap ErrInvalid: %v", err)
			}
		})
	}
}

func TestCanonicalIsStable(t *testing.T) {
	want := `{"v":1,"method":"https","base_url":"https://provider.example.com:8443","seq":7,"expires_at":1796603600}`
	if got := string(validDescriptor().Canonical()); got != want {
		t.Fatalf("canonical form changed:\n got %s\nwant %s", got, want)
	}
}

func TestHashChangesWithEveryField(t *testing.T) {
	base := validDescriptor().Hash()
	mutations := map[string]func(*Descriptor){
		"v":          func(d *Descriptor) { d.V = 2 },
		"method":     func(d *Descriptor) { d.Method = "http" },
		"base_url":   func(d *Descriptor) { d.BaseURL = "https://other.example.com" },
		"seq":        func(d *Descriptor) { d.Seq = 8 },
		"expires_at": func(d *Descriptor) { d.ExpiresAt++ },
	}
	for name, mutate := range mutations {
		d := validDescriptor()
		mutate(&d)
		if d.Hash() == base {
			t.Errorf("changing %s did not change the hash", name)
		}
	}
	if validDescriptor().Hash() != base {
		t.Error("hash must be deterministic")
	}
}

func TestValidateSeqUpperBound(t *testing.T) {
	d := validDescriptor()
	d.Seq = math.MaxInt64
	if err := d.Validate(opts()); err != nil {
		t.Fatalf("the largest storable seq must be accepted: %v", err)
	}
	d.Seq = uint64(math.MaxInt64) + 1
	err := d.Validate(opts())
	if err == nil || !errors.Is(err, ErrInvalid) {
		t.Fatalf("a seq beyond int64 must be rejected, got %v", err)
	}
}
