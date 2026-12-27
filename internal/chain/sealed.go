package chain

import (
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	gsrpc "github.com/centrifuge/go-substrate-rpc-client/v4"
	"github.com/centrifuge/go-substrate-rpc-client/v4/types"
)

// IsSealed reports whether a commitment is a pay-on-key-reveal deal. Any read
// error is returned, so callers can refuse to act.
func IsSealed(ws, cid string, timeout time.Duration) (bool, error) {
	_, sealed, err := SealedPlainRoot(ws, cid, timeout)
	return sealed, err
}

// SealedPlainRoot returns plain_root from VectorDb.SealedTerms. sealed is false
// when the commitment has no entry there.
func SealedPlainRoot(ws, cid string, timeout time.Duration) (root [32]byte, sealed bool, err error) {
	id, err := hex.DecodeString(strings.TrimPrefix(strings.TrimSpace(cid), "0x"))
	if err != nil || len(id) != 32 {
		return root, false, fmt.Errorf("commitment id must be 32-byte hex")
	}
	type result struct {
		raw []byte
		err error
	}
	done := make(chan result, 1)
	go func() {
		raw, err := readSealed(ws, id)
		done <- result{raw, err}
	}()
	select {
	case r := <-done:
		if r.err != nil || len(r.raw) == 0 {
			return root, false, r.err
		}
		if len(r.raw) < 32 {
			return root, false, fmt.Errorf("sealed record too short")
		}
		copy(root[:], r.raw)
		return root, true, nil
	case <-time.After(timeout):
		return root, false, fmt.Errorf("sealed check timed out")
	}
}

func readSealed(ws string, id []byte) ([]byte, error) {
	api, err := gsrpc.NewSubstrateAPI(ws)
	if err != nil {
		return nil, err
	}
	meta, err := api.RPC.State.GetMetadataLatest()
	if err != nil {
		return nil, err
	}
	key, err := types.CreateStorageKey(meta, "VectorDb", "SealedTerms", id)
	if err != nil {
		return nil, err
	}
	raw, err := api.RPC.State.GetStorageRawLatest(key)
	if err != nil || raw == nil {
		return nil, err
	}
	return *raw, nil
}

// Finalized returns a commitment and a finalized block number.
func Finalized(ws, cid string, timeout time.Duration) (Commitment, uint32, error) {
	c, err := Read(ws, cid, timeout)
	if err != nil {
		return c, 0, err
	}
	api, err := gsrpc.NewSubstrateAPI(ws)
	if err != nil {
		return c, 0, err
	}
	head, err := api.RPC.Chain.GetFinalizedHead()
	if err != nil {
		return c, 0, err
	}
	header, err := api.RPC.Chain.GetHeader(head)
	if err != nil {
		return c, 0, err
	}
	return c, uint32(header.Number), nil
}
