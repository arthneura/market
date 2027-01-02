package main

import "testing"

func TestBuyStep(t *testing.T) {
	cases := []struct {
		status          byte
		block, lockedAt uint32
		enabled         bool
		action, done    string
	}{
		{0, 10, 0, true, "lock", ""},
		{0, 10, 0, false, "", ""},
		{0, 1000, 0, true, "", "lock_expired"},
		{1, 699, 100, true, "", ""},
		{1, 700, 100, true, "refund", ""},
		{1, 700, 100, false, "refund", ""},
		{6, 200, 100, false, "check", ""},
		{2, 200, 100, true, "", "paid"},
		{4, 200, 100, true, "", "refunded_fraud"},
		{5, 800, 100, true, "", "refunded_no_reveal"},
	}
	for _, c := range cases {
		action, done := buyStep(c.status, c.block, c.lockedAt, 1000, c.enabled)
		if action != c.action || done != c.done {
			t.Fatalf("%+v: got %q %q", c, action, done)
		}
	}
}

func TestDataOK(t *testing.T) {
	good := []byte("company,domain,email\nacme,acme.example,a@acme.example\n")
	if err := dataOK("csv.v1", good, 2); err != nil {
		t.Fatal(err)
	}
	if dataOK("csv.v1", []byte("junk\n"), 1) == nil || dataOK("csv.v1", good, 3) == nil {
		t.Fatal("bad data was accepted")
	}
}

func TestRefundedByProof(t *testing.T) {
	for out, want := range map[string]bool{
		"CHECK=FRAUD chunk=0 refunded\n":  true,
		"CHECK=SCHEMA chunk=1 refunded\n": true,
		"CHECK=OK\n":                      false,
		"Error: \"key not revealed yet\"": false,
	} {
		if got := refundedByProof(out); got != want {
			t.Errorf("%q: got %v", out, got)
		}
	}
}
