package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/arthneura/arthneura-market/pkg/client"
)

// specBlocks is the delivery window, in blocks, that spec-me asks for.
const specBlocks = 1000

func main() {
	log.SetFlags(0)
	offerID, err := strconv.ParseInt(strings.TrimSpace(os.Getenv("OFFER_ID")), 10, 64)
	if err != nil || offerID <= 0 {
		log.Fatal("OFFER_ID must be a positive integer")
	}
	merkle := strings.TrimPrefix(strings.TrimSpace(os.Getenv("MERKLE_ROOT")), "0x")
	chunksStr := strings.TrimSpace(os.Getenv("TOTAL_CHUNKS"))
	if merkle == "" || chunksStr == "" {
		log.Fatal("MERKLE_ROOT and TOTAL_CHUNKS required")
	}
	chunks, err := strconv.ParseInt(chunksStr, 10, 64)
	if err != nil {
		log.Fatal("TOTAL_CHUNKS must be integer")
	}

	u := strings.TrimRight(os.Getenv("MARKET_URL"), "/")
	if u == "" {
		u = "https://api.arthneura.com"
	}

	home, _ := os.UserHomeDir()
	id, err := loadIdentity(os.Getenv, os.ReadFile, home)
	if err != nil {
		log.Fatal(err)
	}

	var req client.OfferSpecRequest
	if id == nil {
		fmt.Fprintln(os.Stderr, "warning: no seller identity found (OWNER_DIR, OWNER_DID, CONTROLLER_SEED or SIGNER); sending an unsigned spec, which a market with strict offers refuses")
		req = client.UnsignedOfferSpecRequest(merkle, chunks, specBlocks)
	} else {
		req, err = client.BuildOfferSpecRequest(offerID, id.DID, merkle, chunks, specBlocks, id.Seed, time.Now())
		if err != nil {
			log.Fatal(err)
		}
	}
	payload, err := json.Marshal(req)
	if err != nil {
		log.Fatal(err)
	}

	hc := &http.Client{Timeout: 15 * time.Second}
	resp, err := hc.Post(u+"/v1/offers/"+strconv.FormatInt(offerID, 10)+"/spec", "application/json", bytes.NewReader(payload))
	if err != nil {
		log.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	fmt.Print(string(body))
	if resp.StatusCode != http.StatusOK {
		log.Fatalf("spec failed: %d", resp.StatusCode)
	}
	fmt.Println("SPEC done")
}
