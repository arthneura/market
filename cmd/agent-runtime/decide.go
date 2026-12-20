package main

import (
	"encoding/json"
	"log"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// buyerActions says what the buyer's runtime may do for a commitment in the
// given market status. Statuses come from the indexer (internal/indexer).
// Locking needs a registered commitment; pulling is fine while the commitment
// is registered or acknowledged; a finished or disputed one is left alone.
func buyerActions(status string) (lock, pull bool) {
	switch status {
	case "registered":
		return true, true
	case "acknowledged":
		return false, true
	}
	return false, false
}

// sellerAnnounceDue is announceDue for the seller, but only while the
// commitment is still open (registered or acknowledged). The market accepts an
// announcement for any status, so the runtime must not keep renewing the
// descriptor of a commitment that is already finished.
func sellerAnnounceDue(status string, announced bool, expiresAt, now int64) bool {
	if status != "registered" && status != "acknowledged" {
		return false
	}
	return announceDue(announced, expiresAt, now)
}

// closeChunks is the chunk count passed to close_commitment: the stamp's
// total_chunks, or 1 when the stamp did not carry one.
func closeChunks(n int64) string {
	if n <= 0 {
		n = 1
	}
	return strconv.FormatInt(n, 10)
}

// sellerMap maps a listing id to the DID (hex) of its seller.
type sellerMap map[int64]string

func (s sellerMap) isSeller(listingID int64, local string) bool {
	did, ok := s[listingID]
	if !ok {
		return false
	}
	return strings.EqualFold(strings.TrimPrefix(did, "0x"), strings.TrimPrefix(local, "0x"))
}

func parseSellers(b []byte) sellerMap {
	out := sellerMap{}
	var wrap struct {
		Listings []struct {
			ID        int64  `json:"id"`
			SellerDID string `json:"seller_did"`
		} `json:"listings"`
	}
	if err := json.Unmarshal(b, &wrap); err != nil {
		return out
	}
	for _, l := range wrap.Listings {
		out[l.ID] = l.SellerDID
	}
	return out
}

// fetchSellers reads the market's listings. If that fails the result is empty,
// so nobody counts as a seller and no spec is set this cycle.
func fetchSellers(market string) sellerMap {
	b, err := exec.Command("curl", "-s", market+"/v1/listings").Output()
	if err != nil {
		log.Printf("[WARN] listings: %v", err)
		return sellerMap{}
	}
	return parseSellers(b)
}

// providerAddr is where the seller's provider listens: DELIVER_ADDR, or the
// provider's own default.
func providerAddr() string {
	if a := strings.TrimSpace(os.Getenv("DELIVER_ADDR")); a != "" {
		return a
	}
	return "127.0.0.1:8090"
}

// listening reports whether something accepts TCP connections on addr. The
// runtime uses it, not a process search, to learn whether a provider is up:
// "pgrep -f provider" also matches system processes such as fileproviderd.
func listening(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// deliveryURL is the base_url announced for a commitment: the provider's
// address plus /c/<commitment id>, where "provider -store" serves it.
func deliveryURL(base, cid string) string {
	return strings.TrimRight(strings.TrimSpace(base), "/") + "/c/" + strings.TrimPrefix(strings.ToLower(strings.TrimSpace(cid)), "0x")
}
