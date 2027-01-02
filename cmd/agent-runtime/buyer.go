package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/arthneura/arthneura-market/internal/approval"
	"github.com/arthneura/arthneura-market/internal/chain"
	"github.com/arthneura/arthneura-market/internal/payload"
)

// Buyer side of pay-on-key-reveal. Every step is decided from the finalized
// chain, so a restart continues where it left off.

const revealWindow = 600 // REVEAL_WINDOW in pallet_vector_db

type buyState struct {
	Offer      int64  `json:"offer"`
	Commitment string `json:"commitment_id"`
	Schema     string `json:"schema"`
	Done       string `json:"done,omitempty"`
}

func buyDir(dir string) string { return filepath.Join(dir, "sealed-buy") }

// buyStep returns the next action ("lock", "refund", "check" or "") or the
// terminal state.
func buyStep(status byte, block, lockedAt, expiresAt uint32, enabled bool) (action, done string) {
	switch status {
	case 0: // Pending
		if block >= expiresAt {
			return "", "lock_expired"
		}
		if enabled {
			return "lock", ""
		}
	case 1: // Active
		if lockedAt > 0 && block >= lockedAt+revealWindow {
			return "refund", ""
		}
	case 6: // Revealed
		return "check", ""
	case 2: // Settled
		return "", "paid"
	case 4: // DisputeResolved
		return "", "refunded_fraud"
	case 5: // Expired
		return "", "refunded_no_reveal"
	}
	return "", ""
}

// dataOK applies the schema rules to the opened data. Only csv.v1 has them.
func dataOK(schema string, data []byte, total uint64) error {
	if schema != "csv.v1" {
		return nil
	}
	p, err := payload.Prepare(schema, data)
	if err != nil {
		return err
	}
	if uint64(len(p.Chunks)) != total {
		return fmt.Errorf("rows %d, chunks %d", len(p.Chunks), total)
	}
	return nil
}

// sealedDiscover records a new sealed purchase. true means the offer must not
// take the plain path.
func sealedDiscover(dir, ws string, o offer, cid string) bool {
	sealed, err := chain.IsSealed(ws, cid, 30*time.Second)
	if err != nil {
		log.Printf("[WARN] sealed check offer=%d: %v", o.ID, err)
		return true
	}
	if !sealed {
		return false
	}
	path := filepath.Join(buyDir(dir), fmt.Sprintf("%d.json", o.ID))
	if _, err := os.Stat(path); !os.IsNotExist(err) || os.Getenv("ARTHNEURA_SEALED") != "1" {
		return true
	}
	c, _, err := chain.Finalized(ws, cid, 30*time.Second)
	if err != nil || c.Status != 0 {
		return true
	}
	s := buyState{Offer: o.ID, Commitment: strings.ToLower(cid), Schema: o.Schema}
	if err := writeJSON(path, s); err != nil {
		log.Printf("[ERROR] sealed buy state: %v", err)
	}
	return true
}

func driveSealedBuys(dir, ws, market string) {
	files, _ := filepath.Glob(filepath.Join(buyDir(dir), "*.json"))
	for _, path := range files {
		var s buyState
		b, err := os.ReadFile(path)
		if err == nil {
			err = json.Unmarshal(b, &s)
		}
		if err != nil || s.Commitment == "" {
			log.Printf("[ERROR] bad sealed buy state %s", path)
			continue
		}
		if s.Done != "" {
			continue
		}
		done, err := buyOnce(dir, ws, market, s)
		if err != nil {
			log.Printf("[WARN] sealed buy commitment=%s: %v", s.Commitment, err)
		}
		if done != "" {
			s.Done = done
			log.Printf("[INFO] sealed buy commitment=%s finished: %s", s.Commitment, done)
			if err := writeJSON(path, s); err != nil {
				log.Printf("[ERROR] sealed buy state: %v", err)
			}
		}
	}
}

func buyOnce(dir, ws, market string, s buyState) (string, error) {
	c, block, err := chain.Finalized(ws, s.Commitment, 30*time.Second)
	if err != nil {
		if strings.Contains(err.Error(), "not found on chain") {
			return "gone", nil
		}
		return "", err
	}
	action, done := buyStep(c.Status, block, c.LockedAt, c.ExpiresAt, os.Getenv("ARTHNEURA_SEALED") == "1")
	if done != "" || action == "" {
		return done, nil
	}
	store := "ARTHNEURA_CHUNK_STORE=" + buyDir(dir)
	files := filepath.Join(buyDir(dir), s.Commitment)
	id := "COMMITMENT_ID=" + s.Commitment
	if action == "refund" {
		out, err := runSealed(dir, ws, "settle", id, store)
		if err == nil && strings.Contains(out, "paid_seller=false") {
			return "refunded_no_reveal", nil
		}
		return "", err
	}
	if _, err := os.Stat(filepath.Join(files, "leaves.bin")); err != nil {
		if err := runBin("pull", id, "EVIDENCE_DIR="+files, "MARKET_URL="+market, "CHAIN_WS="+ws); err != nil {
			return "", err
		}
	}
	if action == "lock" {
		return "", runBin("lock-me", "OWNER_DIR="+dir, fmt.Sprintf("OFFER_ID=%d", s.Offer), id, store, "CHAIN_WS="+ws)
	}
	plain := filepath.Join(files, "received")
	out, err := runSealed(dir, ws, "check", id, store, "OUT="+plain)
	switch {
	case refundedByProof(out):
		return "refunded_fraud", nil
	case strings.Contains(out, "CheckWindowClosed"):
		return "fraud_too_late", nil
	case err != nil || !strings.Contains(out, "CHECK=OK"):
		return "", err
	}
	data, err := os.ReadFile(plain)
	if err != nil {
		return "", err
	}
	// The approval is the buyer's own record. The state file's schema came from
	// the market and is used only for purchases approved without one.
	schemaID := s.Schema
	if a, err := approval.Load(dir, s.Offer); err == nil && a.Schema != "" {
		schemaID = a.Schema
	}
	if err := dataOK(schemaID, data, c.TotalChunks); err != nil {
		log.Printf("[WARN] NOT PAYING: data fails %s (%v). The seller can still be paid after the check window. File: %s", schemaID, err, plain)
		return "held_schema", nil
	}
	out, err = runSealed(dir, ws, "settle", id, store)
	if err == nil && strings.Contains(out, "paid_seller=true") {
		return "paid", nil
	}
	return "", err
}

// refundedByProof reports whether check refunded the buyer: with a fraud proof,
// or with a proof that a row breaks the schema.
func refundedByProof(out string) bool {
	return strings.Contains(out, "CHECK=FRAUD") || strings.Contains(out, "CHECK=SCHEMA")
}
