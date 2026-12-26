//go:build fakechain

// Test builds only: the chain record comes from the environment.
package main

import (
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/arthneura/arthneura-market/internal/chain"
)

func readChain(_, id string, _ time.Duration) (chain.Commitment, error) {
	var c chain.Commitment
	idb, err1 := hex.DecodeString(id)
	root, err2 := hex.DecodeString(os.Getenv("FAKE_CHAIN_ROOT"))
	total, err3 := strconv.ParseUint(os.Getenv("FAKE_CHAIN_TOTAL"), 10, 64)
	if err1 != nil || err2 != nil || err3 != nil || len(idb) != 32 || len(root) != 32 {
		return c, fmt.Errorf("fake chain: bad id, FAKE_CHAIN_ROOT or FAKE_CHAIN_TOTAL")
	}
	copy(c.ID[:], idb)
	copy(c.MerkleRoot[:], root)
	c.TotalChunks = total
	return c, nil
}

func readPlainRoot(_, _ string, _ time.Duration) ([32]byte, bool, error) {
	return [32]byte{}, false, nil
}
