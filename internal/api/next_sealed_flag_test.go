package api

import (
	"testing"

	"github.com/arthneura/arthneura-market/internal/store"
)

func TestNextActionAcknowledged(t *testing.T) {
	got := nextAction(store.Commitment{Status: "acknowledged", Sealed: true}, 0)
	if got["action"] != "reveal_key" || got["caller"] != "provider" {
		t.Fatalf("sealed: %v", got)
	}
	got = nextAction(store.Commitment{Status: "acknowledged"}, 0)
	if got["action"] != "close_commitment" || got["caller"] != "consumer" {
		t.Fatalf("plain: %v", got)
	}
}
