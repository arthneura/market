// Package approval keeps the buyer's own record of what it agreed to pay.
package approval

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"math/big"
	"os"
	"path/filepath"
	"strings"

	"github.com/arthneura/arthneura-market/internal/chain"
)

type Approval struct {
	Price      int64  `json:"price"`
	Seller     string `json:"seller"`
	Commitment string `json:"commitment,omitempty"`
}

// Dir is OWNER_DIR, or the directory named in ~/.arthneura/owner.dir.
func Dir() string {
	if d := os.Getenv("OWNER_DIR"); d != "" {
		return d
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(home, ".arthneura", "owner.dir"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func path(dir string, offer int64) string {
	return filepath.Join(dir, "approved", fmt.Sprintf("%d.json", offer))
}

// Save writes a new record and never replaces an existing one.
func Save(dir string, offer int64, a Approval) error {
	p := path(dir, offer)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	return json.NewEncoder(f).Encode(a)
}

// Record is called after the buyer signs an offer.
func Record(offer, price int64, seller string) {
	dir := Dir()
	if dir == "" {
		log.Printf("warning: no drawer (OWNER_DIR), approval not recorded: lock-me will refuse offer %d", offer)
		return
	}
	if err := Save(dir, offer, Approval{Price: price, Seller: seller}); err != nil {
		log.Printf("warning: approval not recorded, lock-me will refuse offer %d: %v", offer, err)
	}
}

// Reserve checks the chain record against the approval and ties the approval
// to this commitment, so one approval can never pay twice.
func Reserve(dir string, offer int64, consumer string, c chain.Commitment) error {
	p := path(dir, offer)
	raw, err := os.ReadFile(p)
	if err != nil {
		return fmt.Errorf("no approval for offer %d: %w", offer, err)
	}
	var a Approval
	if err := json.Unmarshal(raw, &a); err != nil {
		return err
	}
	id := hex.EncodeToString(c.ID[:])
	switch {
	case hex.EncodeToString(c.Consumer[:]) != consumer:
		return fmt.Errorf("the chain commitment names another consumer")
	case hex.EncodeToString(c.Provider[:]) != strings.TrimPrefix(a.Seller, "0x"):
		return fmt.Errorf("the chain commitment names another seller")
	case c.Status != 0:
		return fmt.Errorf("the commitment is not pending")
	case c.Price == nil || c.Price.Cmp(big.NewInt(a.Price)) > 0:
		return fmt.Errorf("chain price %s is above the approved price %d", c.Price, a.Price)
	case a.Commitment != "" && a.Commitment != id:
		return fmt.Errorf("this approval is already used by commitment %s", a.Commitment)
	}
	a.Commitment = id
	out, err := json.Marshal(a)
	if err != nil {
		return err
	}
	if err := os.WriteFile(p+".tmp", out, 0o600); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}
