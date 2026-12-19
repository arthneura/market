package main

import "testing"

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
