package main

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/arthneura/arthneura-market/internal/delivery"
)

func TestBuyerActions(t *testing.T) {
	cases := []struct {
		status     string
		lock, pull bool
	}{
		{"registered", true, true},
		{"acknowledged", false, true},
		{"settled", false, false},
		{"finalized", false, false},
		{"expired", false, false},
		{"disputed", false, false},
		{"", false, false},
		{"something new", false, false},
	}
	for _, c := range cases {
		lock, pull := buyerActions(c.status)
		if lock != c.lock || pull != c.pull {
			t.Fatalf("buyerActions(%q) = %v, %v; want %v, %v", c.status, lock, pull, c.lock, c.pull)
		}
	}
}

func TestSellerAnnounceDue(t *testing.T) {
	const now = 1_000_000
	cases := []struct {
		name      string
		status    string
		announced bool
		expiresAt int64
		want      bool
	}{
		{"registered, nothing announced", "registered", false, 0, true},
		{"acknowledged, plenty of time left", "acknowledged", true, now + 3600, false},
		{"acknowledged, about to expire", "acknowledged", true, now + 30, true},
		{"settled, nothing announced", "settled", false, 0, false},
		{"settled, about to expire", "settled", true, now + 30, false},
		{"expired", "expired", false, 0, false},
		{"disputed", "disputed", false, 0, false},
		{"unknown status", "", false, 0, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := sellerAnnounceDue(c.status, c.announced, c.expiresAt, now); got != c.want {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestCloseChunks(t *testing.T) {
	for in, want := range map[int64]string{3: "3", 1: "1", 0: "1", -2: "1"} {
		if got := closeChunks(in); got != want {
			t.Fatalf("closeChunks(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestSellers(t *testing.T) {
	s := parseSellers([]byte(`{"listings":[{"id":10,"seller_did":"AAbb"},{"id":11,"seller_did":"0xcc"}]}`))
	if !s.isSeller(10, "aabb") || !s.isSeller(10, "0xAABB") || !s.isSeller(11, "cc") {
		t.Fatal("the seller of a listing must be recognised, ignoring case and 0x")
	}
	if s.isSeller(10, "cc") || s.isSeller(99, "aabb") {
		t.Fatal("a stranger, or an unknown listing, is not the seller")
	}
	if len(parseSellers([]byte("not json"))) != 0 {
		t.Fatal("bad json must give no sellers")
	}
}

func TestDeliveryURL(t *testing.T) {
	cid := strings.Repeat("ab", 32)
	for in, want := range map[string]string{
		"http://127.0.0.1:8090":          "http://127.0.0.1:8090/c/" + cid,
		"https://provider.example.com/":  "https://provider.example.com/c/" + cid,
		" https://provider.example.com ": "https://provider.example.com/c/" + cid,
	} {
		if got := deliveryURL(in, cid); got != want {
			t.Fatalf("deliveryURL(%q) = %q, want %q", in, got, want)
		}
	}
	if got := deliveryURL("https://p.example.com", "0x"+strings.ToUpper(cid)); got != "https://p.example.com/c/"+cid {
		t.Fatalf("the id must be lowercase without 0x: %q", got)
	}
}

// The announced base_url has to pass the market's own descriptor rules.
func TestDeliveryURLIsAValidBaseURL(t *testing.T) {
	now := time.Unix(1_796_600_000, 0)
	d := delivery.Descriptor{
		V:         1,
		Method:    "https",
		BaseURL:   deliveryURL("https://provider.example.com:8443", strings.Repeat("ab", 32)),
		Seq:       1,
		ExpiresAt: now.Unix() + 3600,
	}
	if err := d.Validate(delivery.Options{Now: now}); err != nil {
		t.Fatalf("the market would refuse this base_url: %v", err)
	}
}

func TestListening(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	if !listening(addr) {
		t.Fatal("an open port must count as listening")
	}
	_ = l.Close()
	if listening(addr) {
		t.Fatal("a closed port must not count as listening")
	}
}
