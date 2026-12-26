package api

import (
	"testing"

	"github.com/arthneura/arthneura-market/internal/store"
)

func TestNextActionSealedStatuses(t *testing.T) {
	got := nextAction(store.Commitment{Status: "revealed"}, 0)
	if got["action"] != "settle_sealed" || got["caller"] != "consumer" || got["ready"] != true {
		t.Fatalf("revealed: %v", got)
	}
	got = nextAction(store.Commitment{Status: "fraud_proven"}, 0)
	if got["action"] != "" || got["ready"] != false || got["reason"] != "commitment already finished" {
		t.Fatalf("fraud_proven: %v", got)
	}
}
