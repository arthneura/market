// Package chain reads commitments directly from the node.
package chain

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
	"time"

	gsrpc "github.com/centrifuge/go-substrate-rpc-client/v4"
	"github.com/centrifuge/go-substrate-rpc-client/v4/types"
)

// Commitment holds the leading fixed-size fields of VectorDb.VectorCommitments.
type Commitment struct {
	ID, Provider, Consumer, MerkleRoot [32]byte
	Status                             byte
	ExpiresAt, LockedAt                uint32
	Price                              *big.Int
	TotalChunks                        uint64
	Metadata                           string // the schema id the provider registered
}

// Decode reads the SCALE bytes of a VectorCommitment.
func Decode(b []byte) (Commitment, error) {
	var c Commitment
	if len(b) < 136 {
		return c, fmt.Errorf("commitment record too short: %d bytes", len(b))
	}
	copy(c.ID[:], b[0:32])
	copy(c.Provider[:], b[32:64])
	copy(c.Consumer[:], b[64:96])
	copy(c.MerkleRoot[:], b[96:128])
	c.TotalChunks = binary.LittleEndian.Uint64(b[128:136])
	return c, nil
}

// Check compares what the market said with the chain record.
func (c Commitment) Check(idHex, rootHex string, total int64) error {
	if got := hex.EncodeToString(c.ID[:]); got != strings.TrimPrefix(idHex, "0x") {
		return fmt.Errorf("commitment id: chain has %s", got)
	}
	if got := hex.EncodeToString(c.MerkleRoot[:]); got != strings.ToLower(strings.TrimPrefix(rootHex, "0x")) {
		return fmt.Errorf("merkle root: market says %s, chain has %s", rootHex, got)
	}
	if total <= 0 || c.TotalChunks != uint64(total) {
		return fmt.Errorf("chunk count: market says %d, chain has %d", total, c.TotalChunks)
	}
	return nil
}

// Read fetches a commitment from the finalized head.
func Read(ws, idHex string, timeout time.Duration) (Commitment, error) {
	type result struct {
		c   Commitment
		err error
	}
	done := make(chan result, 1)
	go func() {
		c, err := read(ws, idHex)
		done <- result{c, err}
	}()
	select {
	case r := <-done:
		return r.c, r.err
	case <-time.After(timeout):
		return Commitment{}, fmt.Errorf("chain read timed out after %s", timeout)
	}
}

func read(ws, idHex string) (Commitment, error) {
	var none Commitment
	id, err := hex.DecodeString(strings.TrimPrefix(idHex, "0x"))
	if err != nil || len(id) != 32 {
		return none, fmt.Errorf("commitment id must be 32-byte hex")
	}
	api, err := gsrpc.NewSubstrateAPI(ws)
	if err != nil {
		return none, fmt.Errorf("connect %s: %w", ws, err)
	}
	defer api.Client.Close()
	meta, err := api.RPC.State.GetMetadataLatest()
	if err != nil {
		return none, err
	}
	key, err := types.CreateStorageKey(meta, "VectorDb", "VectorCommitments", id)
	if err != nil {
		return none, err
	}
	head, err := api.RPC.Chain.GetFinalizedHead()
	if err != nil {
		return none, err
	}
	raw, err := api.RPC.State.GetStorageRaw(key, head)
	if err != nil {
		return none, err
	}
	if raw == nil || len(*raw) == 0 {
		return none, fmt.Errorf("commitment not found on chain")
	}
	return decodeFull(*raw)
}
