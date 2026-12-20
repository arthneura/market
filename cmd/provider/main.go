package main

import (
	"bytes"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/arthneura/arthneura-market/internal/merkle"
)

type stamp struct {
	Ready        bool   `json:"ready"`
	Reason       string `json:"reason"`
	MerkleRoot   string `json:"merkle_root"`
	TotalChunks  int64  `json:"total_chunks"`
	CommitmentID string `json:"commitment_id"`
}

func main() {
	offer := flag.Int64("offer", 0, "serve chunks that match this offer stamp")
	commitment := flag.String("commitment", "", "serve the chunks the offchain client stored for this commitment id (ARTHNEURA_CHUNK_STORE)")
	store := flag.Bool("store", false, "serve every commitment in the chunk store (ARTHNEURA_CHUNK_STORE) under /c/<id>")
	flag.Parse()

	if *offer > 0 && *commitment != "" {
		log.Fatal("use -offer or -commitment, not both")
	}
	if *store && (*offer > 0 || *commitment != "") {
		log.Fatal("-store cannot be combined with -offer or -commitment")
	}

	addr := deliverAddr(os.Getenv("DELIVER_ADDR"))

	chunks := [][]byte{[]byte("hello"), []byte("world"), []byte("arth")}
	if *offer > 0 {
		market := os.Getenv("MARKET_URL")
		if market == "" {
			market = "http://127.0.0.1:8080"
		}
		var s stamp
		if err := fetchJSON(fmt.Sprintf("%s/v1/offers/%d/stamp", market, *offer), &s); err != nil {
			log.Fatal(err)
		}
		if !s.Ready {
			log.Fatalf("stamp not ready: %s", s.Reason)
		}
		payload := []byte(os.Getenv("PAYLOAD"))
		if len(payload) == 0 {
			log.Fatal("PAYLOAD env required when -offer is set")
		}
		n := int(s.TotalChunks)
		if n <= 0 {
			log.Fatal("stamp total_chunks missing")
		}
		chunks = splitPayload(payload, n)
		root := merkle.Root(chunks)
		want, err := hex.DecodeString(s.MerkleRoot)
		if err != nil || len(want) != 32 {
			log.Fatal("bad stamp merkle_root")
		}
		if hex.EncodeToString(root[:]) != s.MerkleRoot {
			log.Fatalf("local payload root=%x does not match stamp root=%s — refusing to serve", root, s.MerkleRoot)
		}
		log.Printf("serving offer=%d commitment=%s", *offer, s.CommitmentID)
	} else if *commitment != "" {
		market := os.Getenv("MARKET_URL")
		if market == "" {
			market = "http://127.0.0.1:8080"
		}
		id, err := cleanStoreID(*commitment)
		if err != nil {
			log.Fatal(err)
		}
		var c struct {
			MerkleRoot  string `json:"merkle_root"`
			TotalChunks int64  `json:"total_chunks"`
		}
		if err := fetchJSON(market+"/v1/commitments/"+id, &c); err != nil {
			log.Fatal(err)
		}
		loaded, err := chunksFromStore(chunkStoreDir(os.Getenv("ARTHNEURA_CHUNK_STORE")), id, c.TotalChunks, c.MerkleRoot)
		if err != nil {
			log.Fatal(err)
		}
		chunks = loaded
		log.Printf("serving commitment=%s from the chunk store", id)
	}

	if *store {
		market := os.Getenv("MARKET_URL")
		if market == "" {
			market = "http://127.0.0.1:8080"
		}
		dir := chunkStoreDir(os.Getenv("ARTHNEURA_CHUNK_STORE"))
		lookup := func(id string) (string, int64, error) {
			var c struct {
				MerkleRoot  string `json:"merkle_root"`
				TotalChunks int64  `json:"total_chunks"`
			}
			if err := fetchJSON(market+"/v1/commitments/"+id, &c); err != nil {
				return "", 0, err
			}
			return c.MerkleRoot, c.TotalChunks, nil
		}
		log.Printf("provider on %s serving every commitment in %s under /c/<id>", addr, dir)
		if !isLoopbackAddr(addr) {
			log.Printf("warning: %s is not a loopback address and this server speaks plain HTTP; put a TLS reverse proxy in front of it (docs/delivery.md)", addr)
		}
		log.Printf("to announce: SIGNER=... go run ./cmd/announce -id <commitment-id> -base-url https://<your-public-host>/c/<commitment-id>")
		log.Fatal(newServer(addr, newStoreHandler(dir, lookup)).ListenAndServe())
	}

	root := merkle.Root(chunks)
	log.Printf("provider on %s root=%x total=%d", addr, root, len(chunks))
	if !isLoopbackAddr(addr) {
		log.Printf("warning: %s is not a loopback address and this server speaks plain HTTP; put a TLS reverse proxy in front of it (docs/delivery.md)", addr)
	}
	log.Printf("to announce: SIGNER=... go run ./cmd/announce -id <commitment-id> -base-url https://<your-public-host>")

	log.Fatal(newServer(addr, newHandler(chunks, root)).ListenAndServe())
}

func splitPayload(payload []byte, n int) [][]byte {
	if os.Getenv("CHUNK_MODE") == "rows" {
		var out [][]byte
		for _, line := range bytes.Split(payload, []byte("\n")) {
			if len(line) > 0 && line[len(line)-1] == '\r' {
				line = line[:len(line)-1]
			}
			if len(line) == 0 {
				continue
			}
			out = append(out, line)
		}
		return out
	}
	if n == 1 {
		return [][]byte{payload}
	}
	out := make([][]byte, n)
	size := (len(payload) + n - 1) / n
	for i := 0; i < n; i++ {
		start := i * size
		if start >= len(payload) {
			out[i] = []byte{}
			continue
		}
		end := start + size
		if end > len(payload) {
			end = len(payload)
		}
		out[i] = payload[start:end]
	}
	return out
}

func hex32(h [32]byte) string {
	const d = "0123456789abcdef"
	var s [64]byte
	for i, b := range h {
		s[i*2] = d[b>>4]
		s[i*2+1] = d[b&0xf]
	}
	return string(s[:])
}
