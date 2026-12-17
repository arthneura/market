package main

import "testing"

func TestAnnounceDue(t *testing.T) {
	const now = 1_000_000
	cases := []struct {
		name      string
		announced bool
		expiresAt int64
		want      bool
	}{
		{"nothing announced yet", false, 0, true},
		{"announced, plenty of time left", true, now + 3600, false},
		{"announced, exactly at the renew window", true, now + announceRenewWindow, false},
		{"announced, one second inside the renew window", true, now + announceRenewWindow - 1, true},
		{"announced, about to expire", true, now + 30, true},
		{"announced, already expired", true, now - 5, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := announceDue(c.announced, c.expiresAt, now); got != c.want {
				t.Fatalf("announceDue(%v, %d) = %v, want %v", c.announced, c.expiresAt, got, c.want)
			}
		})
	}
}

func TestPullReady(t *testing.T) {
	if !pullReady(true, "") || !pullReady(false, "http://127.0.0.1:8090") || pullReady(false, " ") {
		t.Fatal("pullReady is wrong")
	}
}
