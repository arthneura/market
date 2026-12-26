package chain

import (
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	gsrpc "github.com/centrifuge/go-substrate-rpc-client/v4"
	"github.com/centrifuge/go-substrate-rpc-client/v4/types"
)

// IsSealed reports whether a commitment is a pay-on-key-reveal deal, that is,
// whether VectorDb.SealedTerms has an entry for it. Any read error is returned,
// so callers can refuse to act.
func IsSealed(ws, cid string, timeout time.Duration) (bool, error) {
	id, err := hex.DecodeString(strings.TrimPrefix(strings.TrimSpace(cid), "0x"))
	if err != nil || len(id) != 32 {
		return false, fmt.Errorf("commitment id must be 32-byte hex")
	}
	type result struct {
		sealed bool
		err    error
	}
	done := make(chan result, 1)
	go func() {
		sealed, err := readSealed(ws, id)
		done <- result{sealed, err}
	}()
	select {
	case r := <-done:
		return r.sealed, r.err
	case <-time.After(timeout):
		return false, fmt.Errorf("sealed check timed out")
	}
}

func readSealed(ws string, id []byte) (bool, error) {
	api, err := gsrpc.NewSubstrateAPI(ws)
	if err != nil {
		return false, err
	}
	meta, err := api.RPC.State.GetMetadataLatest()
	if err != nil {
		return false, err
	}
	key, err := types.CreateStorageKey(meta, "VectorDb", "SealedTerms", id)
	if err != nil {
		return false, err
	}
	raw, err := api.RPC.State.GetStorageRawLatest(key)
	if err != nil {
		return false, err
	}
	return raw != nil && len(*raw) > 0, nil
}
