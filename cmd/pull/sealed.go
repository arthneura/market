package main

import (
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"

	"github.com/arthneura/arthneura-market/internal/merkle"
	"github.com/arthneura/arthneura-market/internal/payload"
)

// sealedLimits narrows the limits for a sealed deal: the chain's fraud proof
// takes at most payload.MaxChunkBytes, so a larger chunk could never be proven
// wrong. The honest splitter never makes an empty one. The environment can
// lower the limit, not raise it.
func sealedLimits(l limits) limits {
	if l.MaxChunkBytes > payload.MaxChunkBytes {
		l.MaxChunkBytes = payload.MaxChunkBytes
	}
	l.NoEmpty = true
	return l
}

// fetchLeaves downloads the plain-tree leaves of a sealed deal and saves them
// only if they hash to the plain_root on the chain.
func fetchLeaves(c *http.Client, base string, total int, plainRoot [32]byte, outDir string) error {
	var box struct {
		Leaves string `json:"leaves"`
	}
	if err := getJSON(c, base+"/leaves", &box, int64(total)*64+1024); err != nil {
		return err
	}
	raw, err := hex.DecodeString(box.Leaves)
	if err != nil || len(raw) != total*32 {
		return fmt.Errorf("leaves: want %d hashes", total)
	}
	leaves := make([][32]byte, total)
	for i := range leaves {
		copy(leaves[i][:], raw[i*32:])
	}
	if merkle.RootFromLeaves(leaves) != plainRoot {
		return fmt.Errorf("leaves do not match plain_root on the chain: do not pay")
	}
	return os.WriteFile(filepath.Join(outDir, "leaves.bin"), raw, 0o644)
}
