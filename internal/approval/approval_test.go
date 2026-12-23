package approval

import (
	"math/big"
	"strings"
	"testing"

	"github.com/arthneura/arthneura-market/internal/chain"
)

func TestReserve(t *testing.T) {
	dir := t.TempDir()
	var c chain.Commitment
	c.ID[0], c.Provider[0], c.Consumer[0] = 1, 2, 3
	c.Price = big.NewInt(1000)
	seller := "02" + strings.Repeat("00", 31)
	buyer := "03" + strings.Repeat("00", 31)
	if Reserve(dir, 1, buyer, c) == nil {
		t.Fatal("locked without approval")
	}
	if err := Save(dir, 1, Approval{Price: 1000, Seller: seller}); err != nil {
		t.Fatal(err)
	}
	high := c
	high.Price = big.NewInt(1001)
	if Reserve(dir, 1, buyer, high) == nil {
		t.Fatal("higher price accepted")
	}
	if Reserve(dir, 1, seller, c) == nil {
		t.Fatal("wrong consumer accepted")
	}
	for i := 0; i < 2; i++ {
		if err := Reserve(dir, 1, buyer, c); err != nil {
			t.Fatal(err)
		}
	}
	second := c
	second.ID[0] = 9
	if Reserve(dir, 1, buyer, second) == nil {
		t.Fatal("approval used twice")
	}
}
