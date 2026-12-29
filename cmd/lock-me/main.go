package main

import (
	"encoding/hex"
	"strconv"
	"time"

	"fmt"
	"github.com/arthneura/arthneura-market/internal/approval"
	"github.com/arthneura/arthneura-market/internal/chain"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func main() {
	log.SetFlags(0)
	cid := os.Getenv("COMMITMENT_ID")
	if cid == "" {
		log.Fatal("COMMITMENT_ID required")
	}

	dir := os.Getenv("OWNER_DIR")
	if dir == "" {
		home, _ := os.UserHomeDir()
		b, err := os.ReadFile(filepath.Join(home, ".arthneura", "owner.dir"))
		if err != nil {
			log.Fatal("no OWNER_DIR and no ~/.arthneura/owner.dir")
		}
		dir = strings.TrimSpace(string(b))
	}
	seedB, err := os.ReadFile(filepath.Join(dir, "controller.seed"))
	if err != nil {
		log.Fatal(err)
	}
	seed := strings.TrimSpace(string(seedB))
	didB, err := os.ReadFile(filepath.Join(dir, "owner.did"))
	if err != nil {
		log.Fatal(err)
	}
	did := strings.TrimPrefix(strings.TrimSpace(string(didB)), "0x")

	bin := os.Getenv("CHAIN_BIN")
	if bin == "" {
		bin = filepath.Join(os.Getenv("HOME"), ".arthneura", "bin", "offchain-vector-db")
	}

	ws := os.Getenv("CHAIN_WS")
	if ws == "" {
		ws = "ws://127.0.0.1:9944"
	}

	offer, err := strconv.ParseInt(os.Getenv("OFFER_ID"), 10, 64)
	if err != nil || offer <= 0 {
		log.Fatal("OFFER_ID required")
	}
	onchain, err := chain.Read(ws, cid, 30*time.Second)
	if err != nil {
		log.Fatalf("cannot verify against the chain, not locking: %v", err)
	}
	if got := hex.EncodeToString(onchain.ID[:]); got != strings.TrimPrefix(cid, "0x") {
		log.Fatalf("chain returned commitment %s, not locking", got)
	}
	sealed, err := chain.IsSealed(ws, cid, 30*time.Second)
	if err != nil {
		log.Fatalf("cannot check for a sealed deal, not locking: %v", err)
	}
	action := "acknowledge"
	if sealed {
		if os.Getenv("ARTHNEURA_SEALED") != "1" {
			log.Fatal("not locking: sealed commitment and ARTHNEURA_SEALED is not 1")
		}
		// "lock" also checks the downloaded files against both chain roots.
		action = "lock"
		if err := approval.CheckSchema(dir, offer, onchain.Metadata); err != nil {
			log.Fatalf("not locking: %v", err)
		}
	}
	if err := approval.Reserve(dir, offer, did, onchain); err != nil {
		log.Fatalf("not locking: %v", err)
	}

	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(),
		"ACTION="+action,
		"PRICE="+onchain.Price.String(),
		"CONTROLLER_SEED="+seed,
		"COMMITMENT_ID="+cid,
		"CONSUMER_DID="+did,
		"CHAIN_WS="+ws,
	)
	out, err := cmd.CombinedOutput()
	fmt.Print(string(out))
	if err != nil {
		log.Fatalf("acknowledge failed: %v", err)
	}
	fmt.Println("LOCK done")
}
