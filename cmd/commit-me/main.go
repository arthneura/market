package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	// A market with strict offers links a commitment only after its indexer has
	// seen it on the chain, and says so with 409 and retry:true.
	commitAttempts = 10
	commitWait     = 3 * time.Second
)

// isRetry reports whether a 409 body tells the caller to try again.
func isRetry(body []byte) bool {
	var v struct {
		Retry bool `json:"retry"`
	}
	return json.Unmarshal(body, &v) == nil && v.Retry
}

// postCommitment posts payload, retrying while the market answers 409 with
// retry:true, up to attempts tries in total.
func postCommitment(hc *http.Client, url string, payload []byte, attempts int, wait time.Duration, onRetry func(attempt int)) (int, []byte, error) {
	for i := 1; ; i++ {
		resp, err := hc.Post(url, "application/json", bytes.NewReader(payload))
		if err != nil {
			return 0, nil, err
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if resp.StatusCode == http.StatusConflict && isRetry(body) && i < attempts {
			if onRetry != nil {
				onRetry(i)
			}
			time.Sleep(wait)
			continue
		}
		return resp.StatusCode, body, nil
	}
}

func main() {
	log.SetFlags(0)
	offerID := strings.TrimSpace(os.Getenv("OFFER_ID"))
	cid := strings.TrimPrefix(strings.TrimSpace(os.Getenv("COMMITMENT_ID")), "0x")
	if offerID == "" || cid == "" {
		log.Fatal("OFFER_ID and COMMITMENT_ID required")
	}

	u := strings.TrimRight(os.Getenv("MARKET_URL"), "/")
	if u == "" {
		u = "https://api.arthneura.com"
	}

	payload, _ := json.Marshal(map[string]any{"commitment_id": cid})
	hc := &http.Client{Timeout: 15 * time.Second}
	status, body, err := postCommitment(hc, u+"/v1/offers/"+offerID+"/commitment", payload, commitAttempts, commitWait, func(i int) {
		fmt.Fprintf(os.Stderr, "the market has not indexed the commitment yet; trying again (%d/%d)\n", i, commitAttempts)
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Print(string(body))
	if status != http.StatusOK {
		log.Fatalf("commit failed: %d", status)
	}
	fmt.Println("COMMIT done")
}
