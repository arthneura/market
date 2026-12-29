package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/arthneura/arthneura-market/internal/chain"
)

// Seller side of pay-on-key-reveal. ARTHNEURA_SEALED=1 starts new sealed
// deals; a deal that has a state file is always carried through.

type sealedState struct {
	KeyHash      string `json:"key_hash"`
	EncRoot      string `json:"enc_root"`
	TotalChunks  int    `json:"total_chunks"`
	CommitmentID string `json:"commitment_id,omitempty"`
	Done         string `json:"done,omitempty"`
}

var marketHTTP = &http.Client{Timeout: 15 * time.Second}

func sealedStore(dir string) string { return filepath.Join(dir, "sealed-store") }

func sealedPath(dir string, offer int64) string {
	return filepath.Join(dir, "sealed", strconv.FormatInt(offer, 10)+".json")
}

// loadSealed reports ok=false only when there is no file. A broken file is an
// error, so it is never treated as a plain deal.
func loadSealed(path string) (s sealedState, ok bool, err error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return s, false, nil
	}
	if err != nil {
		return s, true, err
	}
	if err := json.Unmarshal(b, &s); err != nil || s.KeyHash == "" || s.EncRoot == "" {
		return s, true, fmt.Errorf("bad sealed state file %s", path)
	}
	return s, true, nil
}

// saveSealed writes a temp file and renames it, so no partial file is left.
func saveSealed(path string, s sealedState) error { return writeJSON(path, s) }

// writeJSON replaces path atomically.
func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func outputValue(out, name string) string {
	for _, line := range strings.Split(out, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), name+"="); ok {
			return v
		}
	}
	return ""
}

// sealedTxTimeout bounds reveal and settle, so one stuck client cannot stop
// the other deals. register_sealed has no limit: killing it can leave a
// commitment on chain whose id was never saved.
var sealedTxTimeout = 3 * time.Minute

// runSealed runs the core client with the drawer's key and sealed store.
func runSealed(dir, ws, action string, env ...string) (string, error) {
	seed := strings.TrimSpace(string(mustRead(filepath.Join(dir, "controller.seed"))))
	if seed == "" {
		return "", fmt.Errorf("no controller.seed: refusing to use a default key")
	}
	ctx := context.Background()
	if action == "reveal" || action == "settle" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, sealedTxTimeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, filepath.Join(os.Getenv("HOME"), ".arthneura", "bin", "offchain-vector-db"))
	cmd.WaitDelay = 5 * time.Second
	cmd.Env = append(os.Environ(), "ACTION="+action, "CHAIN_WS="+ws,
		"CONTROLLER_SEED="+seed, "ARTHNEURA_CHUNK_STORE="+sealedStore(dir))
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	log.Printf("[INFO] sealed %s: %s", action, strings.TrimSpace(string(out)))
	if ctx.Err() != nil {
		err = fmt.Errorf("%s timed out after %s", action, sealedTxTimeout)
	}
	return string(out), err
}

// sealedSpec sets the offer spec to the encrypted root. handled=false means
// the offer takes the plain path.
func sealedSpec(dir, market, ws string, o offer) (handled bool, err error) {
	path := sealedPath(dir, o.ID)
	s, ok, err := loadSealed(path)
	if err != nil {
		return true, err
	}
	if !ok {
		if os.Getenv("ARTHNEURA_SEALED") != "1" {
			return false, nil
		}
		prep, _, src, err := sellerPayload(dir, o.ListingID, o.Schema)
		if err != nil {
			return true, err
		}
		if src != payloadPath(dir, o.ListingID) {
			return true, fmt.Errorf("a sealed sale needs a payload file")
		}
		out, err := runSealed(dir, ws, "prepare", "PAYLOAD_FILE="+src, "SCHEMA="+o.Schema)
		if err != nil {
			return true, err
		}
		s = sealedState{
			KeyHash:     outputValue(out, "KEY_HASH"),
			EncRoot:     outputValue(out, "ENC_ROOT"),
			TotalChunks: len(prep.Chunks),
		}
		if s.KeyHash == "" || s.EncRoot == "" || outputValue(out, "TOTAL_CHUNKS") != strconv.Itoa(len(prep.Chunks)) {
			return true, fmt.Errorf("unexpected prepare output")
		}
		// Saved before the spec is sent: the same root is used from now on.
		if err := saveSealed(path, s); err != nil {
			return true, err
		}
	}
	return true, runBin("spec-me", "OWNER_DIR="+dir, "OFFER_ID="+fmt.Sprint(o.ID),
		"MERKLE_ROOT="+s.EncRoot, fmt.Sprintf("TOTAL_CHUNKS=%d", s.TotalChunks), "MARKET_URL="+market)
}

// sealedRegister registers the prepared sale once and links it to the offer.
func sealedRegister(dir, market, ws string, offerID int64, stamp []byte) (handled bool, err error) {
	path := sealedPath(dir, offerID)
	s, ok, err := loadSealed(path)
	if err != nil || !ok {
		return ok, err
	}
	if s.CommitmentID == "" {
		var st struct {
			Provider string `json:"provider_did"`
			Consumer string `json:"consumer_did"`
			Root     string `json:"merkle_root"`
			Price    int64  `json:"price"`
			Blocks   int64  `json:"expires_in_blocks"`
		}
		if err := json.Unmarshal(stamp, &st); err != nil {
			return true, err
		}
		if !rootMatches(s.EncRoot, st.Root) {
			return true, fmt.Errorf("the offer spec root is not the prepared root: not registering")
		}
		out, err := runSealed(dir, ws, "register_sealed", "PREPARED="+s.KeyHash,
			"PROVIDER_DID="+st.Provider, "CONSUMER_DID="+st.Consumer,
			fmt.Sprintf("PRICE=%d", st.Price), fmt.Sprintf("EXPIRES_IN_BLOCKS=%d", st.Blocks))
		if err != nil {
			return true, err
		}
		if s.CommitmentID = outputValue(out, "COMMITMENT_ID"); s.CommitmentID == "" {
			return true, fmt.Errorf("register_sealed gave no commitment id")
		}
		if err := saveSealed(path, s); err != nil {
			return true, err
		}
	}
	body, _ := json.Marshal(map[string]string{"commitment_id": s.CommitmentID})
	res, err := marketHTTP.Post(fmt.Sprintf("%s/v1/offers/%d/commitment", market, offerID), "application/json", bytes.NewReader(body))
	if err != nil {
		return true, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return true, fmt.Errorf("link failed (%d): %s", res.StatusCode, msg)
	}
	return true, nil
}

// adoptCommitment fills in the id if the market linked it before we saved it.
func adoptCommitment(dir string, offerID int64, cid string) {
	path := sealedPath(dir, offerID)
	s, ok, err := loadSealed(path)
	if !ok || err != nil || s.CommitmentID != "" || cid == "" || cid == "null" {
		return
	}
	s.CommitmentID = strings.TrimPrefix(cid, "0x")
	if err := saveSealed(path, s); err != nil {
		log.Printf("[WARN] sealed state: %v", err)
	}
}

// sellStep returns the next action ("reveal", "settle" or "") or the terminal
// state, from the finalized chain.
func sellStep(status byte, block, lockedAt, expiresAt, checkDeadline uint32) (action, done string) {
	switch status {
	case 0: // Pending
		if block >= expiresAt {
			return "", "lock_expired"
		}
	case 1: // Active
		if lockedAt == 0 {
			return "", ""
		}
		if block >= lockedAt+revealWindow {
			return "", "missed"
		}
		return "reveal", ""
	case 6: // Revealed
		// The pallet lets the seller settle only after the deadline.
		if checkDeadline > 0 && block > checkDeadline {
			return "settle", ""
		}
	case 2: // Settled
		return "", "paid"
	case 4: // DisputeResolved
		return "", "refunded_fraud"
	case 5: // Expired
		return "", "refunded_no_reveal"
	}
	return "", ""
}

// driveSealedSales carries every registered sealed sale to its end. It reads
// only the chain, so a missed indexer event or a restart changes nothing.
func driveSealedSales(dir, ws string) {
	files, _ := filepath.Glob(filepath.Join(dir, "sealed", "*.json"))
	for _, path := range files {
		s, ok, err := loadSealed(path)
		if err != nil {
			log.Printf("[ERROR] %v", err)
			continue
		}
		if !ok || s.CommitmentID == "" || s.Done != "" {
			continue
		}
		done, err := sellOnce(dir, ws, s.CommitmentID)
		if err != nil {
			log.Printf("[WARN] sealed sale commitment=%s: %v", s.CommitmentID, err)
		}
		if done == "" {
			continue
		}
		s.Done = done
		log.Printf("[INFO] sealed sale commitment=%s finished: %s", s.CommitmentID, done)
		if err := saveSealed(path, s); err != nil {
			log.Printf("[ERROR] sealed state: %v", err)
		}
	}
}

func sellOnce(dir, ws, cid string) (string, error) {
	v, err := chain.FinalizedSealed(ws, cid, 30*time.Second)
	if err != nil {
		if strings.Contains(err.Error(), "not found on chain") {
			return "gone", nil
		}
		return "", err
	}
	action, done := sellStep(v.Status, v.Block, v.LockedAt, v.ExpiresAt, v.CheckDeadline)
	switch action {
	case "reveal":
		if _, err := runSealed(dir, ws, "reveal", "COMMITMENT_ID="+cid); err != nil {
			log.Printf("[ERROR] REVEAL FAILED commitment=%s: the seller is penalised if this is not fixed in the reveal window: %v", cid, err)
		}
	case "settle":
		out, err := runSealed(dir, ws, "settle", "COMMITMENT_ID="+cid)
		if err != nil {
			return "", err
		}
		if strings.Contains(out, "paid_seller=true") {
			return "paid", nil
		}
	}
	return done, nil
}
