package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func main() {
	log.SetFlags(0)
	if len(os.Args) > 1 && os.Args[1] == "status" {
		fmt.Println("agent-runtime: running (check logs for details)")
		return
	}
	log.Println("[INFO] agent-runtime started")

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)

	for {
		select {
		case <-sig:
			log.Println("[INFO] shutting down")
			return
		default:
			if err := runOnce(); err != nil {
				log.Printf("[ERROR] cycle: %v", err)
			}
			time.Sleep(45 * time.Second)
		}
	}
}

type offer struct {
	ID        int64  `json:"id"`
	Status    string `json:"status"`
	ListingID int64  `json:"listing_id"`
	Schema    string `json:"schema"`
}

type offersResp struct {
	Offers []offer `json:"offers"`
}

func runOnce() error {
	dir, did, err := loadDrawer()
	if err != nil {
		return err
	}
	local := strings.TrimPrefix(did, "0x")
	log.Printf("[INFO] drawer=%s did=%s...", dir, local[:8])

	market := os.Getenv("MARKET_URL")
	if market == "" {
		market = "https://api.arthneura.com"
	}

	// Auto-decide for seller if rules.json exists
	rulesPath := filepath.Join(dir, "rules.json")
	if _, err := os.Stat(rulesPath); err == nil {
		log.Println("[INFO] AUTO-DECIDE")
		seed := strings.TrimSpace(string(mustRead(filepath.Join(dir, "controller.seed"))))
		_ = runBin("decide-me", "OWNER_DIR="+dir, "OWNER_DID="+did, "CONTROLLER_SEED="+seed, "MARKET_URL="+market)

		// AUTO-PROVIDER: start "provider -store" in the background if nothing listens on DELIVER_ADDR
		if !listening(providerAddr()) {
			log.Println("[INFO] AUTO-PROVIDER starting")
			bin := filepath.Join(os.Getenv("HOME"), ".arthneura", "bin", "provider")
			cmd := exec.Command(bin, "-store")
			cmd.Env = append(os.Environ(), "OWNER_DIR="+dir, "MARKET_URL="+market, "ARTHNEURA_SEALED_STORE="+sealedStore(dir))
			cmd.Stdout = nil
			cmd.Stderr = nil
			if err := cmd.Start(); err == nil {
				log.Println("[INFO] AUTO-PROVIDER started")
			}
		}
	}

	chainWS := os.Getenv("CHAIN_WS")
	if chainWS == "" {
		chainWS = "ws://127.0.0.1:9944"
	}

	revealSealed(dir, market, chainWS)
	driveSealedBuys(dir, chainWS, market)

	out, err := exec.Command("curl", "-s", market+"/v1/offers").Output()
	if err != nil {
		return err
	}
	var resp offersResp
	if err := json.Unmarshal(out, &resp); err != nil {
		return err
	}

	sellers := fetchSellers(market)

	for _, o := range resp.Offers {
		if o.Status != "accepted" {
			continue
		}
		log.Printf("[INFO] checking offer %d", o.ID)
		stampOut, err := exec.Command("curl", "-s", fmt.Sprintf("%s/v1/offers/%d/stamp", market, o.ID)).Output()
		if err != nil {
			log.Printf("[WARN] stamp %d: %v", o.ID, err)
			continue
		}
		if strings.Contains(string(stampOut), "delivery spec missing") {
			if !sellers.isSeller(o.ListingID, local) {
				continue
			}
			if handled, err := sealedSpec(dir, market, chainWS, o); handled {
				if err != nil {
					log.Printf("[WARN] sealed spec offer=%d: %v", o.ID, err)
				}
				continue
			}
			prep, _, src, err := sellerPayload(dir, o.ListingID, o.Schema)
			if err != nil {
				log.Printf("[WARN] AUTO-SPEC offer=%d: %v", o.ID, err)
				continue
			}
			log.Printf("[INFO] AUTO-SPEC offer=%d from %s root=%s chunks=%d", o.ID, src, prep.RootHex(), len(prep.Chunks))
			retry(func() error {
				return runBin("spec-me", "OWNER_DIR="+dir, "OFFER_ID="+fmt.Sprint(o.ID), "MERKLE_ROOT="+prep.RootHex(), fmt.Sprintf("TOTAL_CHUNKS=%d", len(prep.Chunks)), "MARKET_URL="+market)
			})
			continue
		}
		var st struct {
			ProviderDID  string `json:"provider_did"`
			ConsumerDID  string `json:"consumer_did"`
			CommitmentID string `json:"commitment_id"`
			Ready        bool   `json:"ready"`
			Reason       string `json:"reason"`
			MerkleRoot   string `json:"merkle_root"`
			TotalChunks  int64  `json:"total_chunks"`
		}
		if err := json.Unmarshal(stampOut, &st); err != nil {
			continue
		}
		prov := strings.TrimPrefix(st.ProviderDID, "0x")
		cons := strings.TrimPrefix(st.ConsumerDID, "0x")
		if local == prov && (st.CommitmentID == "" || st.CommitmentID == "null") {
			if handled, err := sealedRegister(dir, market, chainWS, o.ID, stampOut); handled {
				if err != nil {
					log.Printf("[WARN] sealed register offer=%d: %v", o.ID, err)
				}
				continue
			}
			prep, data, src, perr := sellerPayload(dir, o.ListingID, o.Schema)
			switch {
			case perr != nil:
				log.Printf("[WARN] AUTO-REGISTER offer=%d: %v", o.ID, perr)
			case !rootMatches(prep.RootHex(), st.MerkleRoot) || int64(len(prep.Chunks)) != st.TotalChunks:
				log.Printf("[ERROR] AUTO-REGISTER offer=%d: %s has root %s and %d chunks, the offer spec has %s and %d: not registering", o.ID, src, prep.RootHex(), len(prep.Chunks), st.MerkleRoot, st.TotalChunks)
			default:
				log.Printf("[INFO] AUTO-REGISTER offer=%d from %s", o.ID, src)
				retry(func() error {
					return runBin("chain-register-me", "OWNER_DIR="+dir, fmt.Sprintf("OFFER_ID=%d", o.ID), "MARKET_URL="+market, "CHAIN_WS="+chainWS,
						"PAYLOAD="+string(data), "CHUNK_MODE="+prep.Mode)
				})
			}
		}
		if local == prov {
			adoptCommitment(dir, o.ID, st.CommitmentID)
		}
		if local == cons && st.Ready && st.CommitmentID != "" && st.CommitmentID != "null" {
			cid := strings.TrimPrefix(st.CommitmentID, "0x")
			if sealedDiscover(dir, chainWS, o, cid) {
				continue
			}
			cOut, _ := exec.Command("curl", "-s", market+"/v1/commitments/"+cid).Output()
			var c struct {
				Status string `json:"status"`
			}
			parsed := json.Unmarshal(cOut, &c) == nil
			status := ""
			if parsed {
				status = c.Status
			}
			lock, pullOK := buyerActions(status)
			if lock {
				log.Printf("[INFO] AUTO-LOCK offer=%d", o.ID)
				retry(func() error {
					return runBin("lock-me", "OWNER_DIR="+dir, "OFFER_ID="+fmt.Sprint(o.ID), "COMMITMENT_ID="+cid, "CHAIN_WS="+chainWS)
				})
			}
			// AUTO-PULL for buyer once delivery is announced
			cOut, err := exec.Command("curl", "-s", market+"/v1/commitments/"+cid).Output()
			if err == nil {
				var c struct {
					Delivery *struct{} `json:"delivery"`
				}
				if pullOK && json.Unmarshal(cOut, &c) == nil && c.Delivery != nil {
					log.Printf("[INFO] AUTO-PULL offer=%d commitment=%s", o.ID, cid)
					pullErr := false
					retry(func() error {
						err := runBin("pull", "COMMITMENT_ID="+cid, "MARKET_URL="+market, "CHAIN_WS="+chainWS)
						if err != nil {
							pullErr = true
						}
						return err
					})
					if !pullErr {
						// Check if still active before close
						cOut2, _ := exec.Command("curl", "-s", market+"/v1/commitments/"+cid).Output()
						var c2 struct {
							Status string `json:"status"`
						}
						if json.Unmarshal(cOut2, &c2) == nil && c2.Status == "acknowledged" {
							log.Printf("[INFO] AUTO-CLOSE offer=%d commitment=%s", o.ID, cid)
							retry(func() error {
								return runBin("offchain-vector-db",
									"ACTION=close",
									"COMMITMENT_ID="+cid,
									"CONSUMER_DID="+local,
									"MERKLE_ROOT="+strings.TrimPrefix(st.MerkleRoot, "0x"),
									"TOTAL_CHUNKS="+closeChunks(st.TotalChunks),
									"CHAIN_WS="+chainWS,
									"CONTROLLER_SEED="+strings.TrimSpace(string(mustRead(filepath.Join(dir, "controller.seed")))))
							})
						}
					}
				}
			}
		}
		// AUTO-ANNOUNCE for the seller: publish a signed delivery descriptor once the
		// commitment exists, and publish it again shortly before it expires.
		if local == prov && st.CommitmentID != "" && st.CommitmentID != "null" {
			cid := strings.TrimPrefix(st.CommitmentID, "0x")
			cOut, err := exec.Command("curl", "-s", market+"/v1/commitments/"+cid).Output()
			if err == nil {
				var c struct {
					Status   string `json:"status"`
					Delivery *struct {
						Descriptor struct {
							ExpiresAt int64 `json:"expires_at"`
						} `json:"descriptor"`
					} `json:"delivery"`
				}
				if json.Unmarshal(cOut, &c) == nil {
					var exp int64
					if c.Delivery != nil {
						exp = c.Delivery.Descriptor.ExpiresAt
					}
					if sellerAnnounceDue(c.Status, c.Delivery != nil, exp, time.Now().Unix()) {
						log.Printf("[INFO] AUTO-ANNOUNCE offer=%d commitment=%s", o.ID, cid)
						retry(func() error { return announceDelivery(market, cid, dir) })
					}
				}
			}
		}
	}
	log.Println("[INFO] cycle complete")
	return nil
}

func retry(fn func() error) {
	for i := 0; i < 3; i++ {
		if err := fn(); err == nil {
			return
		}
		log.Printf("[WARN] retry %d/3", i+1)
		time.Sleep(3 * time.Second)
	}
	log.Println("[ERROR] failed after retries")
}

func loadDrawer() (string, string, error) {
	dir := os.Getenv("OWNER_DIR")
	if dir == "" {
		home, _ := os.UserHomeDir()
		b, err := os.ReadFile(filepath.Join(home, ".arthneura", "owner.dir"))
		if err != nil {
			return "", "", fmt.Errorf("no drawer")
		}
		dir = strings.TrimSpace(string(b))
	}
	didB, err := os.ReadFile(filepath.Join(dir, "owner.did"))
	if err != nil {
		return "", "", err
	}
	return dir, strings.TrimSpace(string(didB)), nil
}

func runBin(name string, env ...string) error {
	bin := filepath.Join(os.Getenv("HOME"), ".arthneura", "bin", name)
	if _, err := os.Stat(bin); err != nil {
		return fmt.Errorf("%s missing", name)
	}
	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	log.Printf("[INFO] %s: %s", name, strings.TrimSpace(string(out)))
	return err
}

func mustRead(path string) []byte {
	b, err := os.ReadFile(path)
	if err != nil {
		return []byte{}
	}
	return b
}
