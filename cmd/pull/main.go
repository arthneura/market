package main

import (
	"bytes"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/arthneura/arthneura-market/internal/delivery"
	"github.com/arthneura/arthneura-market/internal/merkle"
)

const marketMaxBytes = 1 << 20 // max size of a market API response

type stamp struct {
	OfferID      int64  `json:"offer_id"`
	Ready        bool   `json:"ready"`
	Reason       string `json:"reason"`
	MerkleRoot   string `json:"merkle_root"`
	TotalChunks  int64  `json:"total_chunks"`
	CommitmentID string `json:"commitment_id"`
}

type commitment struct {
	CommitmentID string     `json:"commitment_id"`
	MerkleRoot   string     `json:"merkle_root"`
	TotalChunks  int64      `json:"total_chunks"`
	Delivery     *announced `json:"delivery"`
	Status       string     `json:"status"`
}

func envInt(name string, def int) int {
	v := strings.TrimSpace(os.Getenv(name))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		log.Fatalf("%s must be a positive integer", name)
	}
	return n
}

func loadLimits() limits {
	return limits{
		MaxChunks:     envInt("PULL_MAX_CHUNKS", 10000),
		MaxChunkBytes: envInt("PULL_MAX_CHUNK_BYTES", 1<<20),
		MaxTotalBytes: envInt("PULL_MAX_TOTAL_BYTES", 256<<20),
	}
}

// cleanCommitmentID accepts 32-byte hex (optional 0x) and returns lowercase hex.
// It is used in a file path, so it must never contain anything else.
func cleanCommitmentID(s string) (string, error) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "0x")
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != 32 {
		return "", fmt.Errorf("commitment id must be 32-byte hex")
	}
	return hex.EncodeToString(b), nil
}

func main() {
	offer := flag.Int64("offer", 0, "accepted offer id")
	id := flag.String("id", os.Getenv("COMMITMENT_ID"), "commitment id hex")
	flag.Parse()
	market := os.Getenv("MARKET_URL")
	if market == "" {
		market = "http://127.0.0.1:8080"
	}

	lim := loadLimits()
	timeout := time.Duration(envInt("PULL_TIMEOUT_SEC", 30)) * time.Second
	client := newClient(timeout)
	allowLocal := os.Getenv("ARTHNEURA_ALLOW_LOCAL_DELIVERY") == "1"
	controller, err := controllerFromEnv()
	if err != nil {
		log.Fatal(err)
	}

	var rootHex, cid, label string
	var com commitment
	var totalN int64

	if *offer > 0 {
		var s stamp
		if err := getJSON(client, fmt.Sprintf("%s/v1/offers/%d/stamp", market, *offer), &s, marketMaxBytes); err != nil {
			log.Fatal(err)
		}
		if !s.Ready {
			log.Fatalf("stamp not ready: %s", s.Reason)
		}
		if s.CommitmentID == "" {
			log.Fatal("stamp missing commitment_id")
		}
		c0, err := cleanCommitmentID(s.CommitmentID)
		if err != nil {
			log.Fatal(err)
		}
		var c commitment
		if err := getJSON(client, market+"/v1/commitments/"+c0, &c, marketMaxBytes); err != nil {
			log.Fatal(err)
		}
		com = c
		if c.MerkleRoot != s.MerkleRoot || c.TotalChunks != s.TotalChunks {
			log.Fatal("stamp root does not match indexed commitment")
		}
		rootHex = s.MerkleRoot
		totalN = s.TotalChunks
		cid = c0
		label = fmt.Sprintf("offer=%d commitment=%s", s.OfferID, c0)
	} else {
		c0, err := cleanCommitmentID(*id)
		if err != nil {
			log.Fatal("pass -offer N or -id COMMITMENT_HEX: ", err)
		}
		var c commitment
		if err := getJSON(client, market+"/v1/commitments/"+c0, &c, marketMaxBytes); err != nil {
			log.Fatal(err)
		}
		com = c
		rootHex = c.MerkleRoot
		totalN = c.TotalChunks
		cid = c0
		label = "commitment=" + c0
	}

	ws := os.Getenv("CHAIN_WS")
	if ws == "" {
		ws = "ws://127.0.0.1:9944"
	}
	onchain, err := readChain(ws, cid, timeout)
	if err != nil {
		log.Fatalf("cannot verify against the chain, not pulling: %v", err)
	}
	if err := onchain.Check(cid, rootHex, totalN); err != nil {
		log.Fatalf("market does not match the chain, not pulling: %v", err)
	}
	log.Printf("root and chunk count match the chain (%s)", ws)

	src, err := pickSource(com, cid, controller, delivery.Options{AllowLocal: allowLocal})
	if err != nil {
		log.Fatal(err)
	}
	base := src.base
	dataClient := newGuardedClient(timeout, allowLocal)
	if !src.verified {
		log.Printf("note: the descriptor signature was NOT verified; set PROVIDER_CONTROLLER to the provider's controller public key (from your own chain node)")
	}
	rootb, err := hex.DecodeString(rootHex)
	if err != nil || len(rootb) != 32 {
		log.Fatal("bad merkle_root on board")
	}
	var root [32]byte
	copy(root[:], rootb)
	if totalN <= 0 {
		log.Fatal("total_chunks missing")
	}
	if totalN > int64(lim.MaxChunks) {
		log.Fatalf("total_chunks %d exceeds limit %d (PULL_MAX_CHUNKS)", totalN, lim.MaxChunks)
	}
	total := int(totalN)
	log.Printf("%s url=%s (%s) total=%d root=%s", label, base, src.label, total, rootHex)

	outDir := os.Getenv("EVIDENCE_DIR")
	if outDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			log.Fatal(err)
		}
		outDir = filepath.Join(home, ".arthneura", "artifacts", cid)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		log.Fatal(err)
	}

	plainRoot, sealed, err := readPlainRoot(ws, cid, timeout)
	if err != nil {
		log.Fatalf("cannot check for a sealed deal: %v", err)
	}
	if sealed {
		lim = sealedLimits(lim)
	}

	var all []byte
	var lines [][]byte
	for i := 0; i < total; i++ {
		raw, err := fetchChunk(dataClient, base, i, total, root, lim)
		if err != nil {
			var vf *verifyFailError
			if errors.As(err, &vf) {
				fmt.Printf("CHUNK_HASH_%d=0x%x\n", vf.Index, vf.Hash)
			}
			log.Fatal(err)
		}
		if len(all)+len(raw) > lim.MaxTotalBytes {
			log.Fatalf("payload exceeds %d bytes (PULL_MAX_TOTAL_BYTES)", lim.MaxTotalBytes)
		}
		if err := os.WriteFile(filepath.Join(outDir, fmt.Sprintf("%d.bin", i)), raw, 0o644); err != nil {
			log.Fatal(err)
		}
		fmt.Printf("CHUNK_HASH_%d=0x%x\n", i, merkle.HashBytes(raw))
		all = append(all, raw...)
		lines = append(lines, raw)
		log.Printf("chunk %d ok", i)
	}

	if sealed {
		if err := fetchLeaves(dataClient, base, total, plainRoot, outDir); err != nil {
			log.Fatal(err)
		}
		fmt.Printf("EVIDENCE_DIR=%s\n", outDir)
		log.Printf("sealed deal: encrypted chunks and leaves match the chain")
		return
	}
	received := filepath.Join(outDir, "received.bin")
	if err := os.WriteFile(received, all, 0o644); err != nil {
		log.Fatal(err)
	}
	csvPath := filepath.Join(outDir, "received.csv")
	if err := os.WriteFile(csvPath, append(bytes.Join(lines, []byte("\n")), '\n'), 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("RECEIVED_FILE=%s\n", csvPath)
	fmt.Printf("RECEIVED_BIN=%s\n", received)
	fmt.Printf("EVIDENCE_DIR=%s\n", outDir)
	log.Printf("all chunks verified")
}
