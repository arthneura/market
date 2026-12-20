package main

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/arthneura/arthneura-market/internal/merkle"
)

// defaultChunkStore is where the offchain client (arthneura-core,
// offchain-vector-db) keeps the chunks of a commitment it registered:
// <store>/<commitment id hex>/<index>.bin.
const defaultChunkStore = "/tmp/arthneura-offchain-store"

// maxStoreChunks bounds how many chunk files one commitment may have.
const maxStoreChunks = 10000

func chunkStoreDir(env string) string {
	if env == "" {
		return defaultChunkStore
	}
	return env
}

// cleanStoreID accepts a 32-byte hex commitment id (optional 0x) and returns
// it in lowercase. It becomes part of a file path, so nothing else may pass.
func cleanStoreID(s string) (string, error) {
	s = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(s), "0x"))
	b, err := hex.DecodeString(s)
	if err != nil || len(b) != 32 {
		return "", fmt.Errorf("commitment id must be 32-byte hex")
	}
	return s, nil
}

// chunksFromStore reads the chunks 0..total-1 of a commitment from the store
// and refuses to return them unless their Merkle root is the commitment's
// root, so the provider never serves data that does not match the chain.
func chunksFromStore(dir, id string, total int64, wantRoot string) ([][]byte, error) {
	if total <= 0 || total > maxStoreChunks {
		return nil, fmt.Errorf("total_chunks %d is out of range", total)
	}
	chunks := make([][]byte, 0, total)
	for i := int64(0); i < total; i++ {
		b, err := os.ReadFile(filepath.Join(dir, id, fmt.Sprintf("%d.bin", i)))
		if err != nil {
			return nil, fmt.Errorf("chunk store: %w", err)
		}
		chunks = append(chunks, b)
	}
	root := merkle.Root(chunks)
	want := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(wantRoot), "0x"))
	if hex.EncodeToString(root[:]) != want {
		return nil, fmt.Errorf("the stored chunks have root %x, the commitment has %s: refusing to serve", root, want)
	}
	return chunks, nil
}
