package chain

import (
	"encoding/binary"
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
	defer api.Client.Close()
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

// Finalized returns a commitment and the number of the finalized block it was
// read at.
func Finalized(ws, cid string, timeout time.Duration) (Commitment, uint32, error) {
	v, err := FinalizedSealed(ws, cid, timeout)
	return v.Commitment, v.Block, err
}

// SealedView is a commitment, its sealed check deadline and the block number,
// all from the same finalized head.
type SealedView struct {
	Commitment
	Block         uint32
	CheckDeadline uint32 // 0 until the key is revealed, and for plain deals
}

// FinalizedSealed reads a SealedView.
func FinalizedSealed(ws, cid string, timeout time.Duration) (SealedView, error) {
	type result struct {
		v   SealedView
		err error
	}
	done := make(chan result, 1)
	go func() {
		v, err := finalizedSealed(ws, cid)
		done <- result{v, err}
	}()
	select {
	case r := <-done:
		return r.v, r.err
	case <-time.After(timeout):
		return SealedView{}, fmt.Errorf("chain read timed out after %s", timeout)
	}
}

func finalizedSealed(ws, cid string) (SealedView, error) {
	var v SealedView
	id, err := hex.DecodeString(strings.TrimPrefix(strings.TrimSpace(cid), "0x"))
	if err != nil || len(id) != 32 {
		return v, fmt.Errorf("commitment id must be 32-byte hex")
	}
	api, err := gsrpc.NewSubstrateAPI(ws)
	if err != nil {
		return v, fmt.Errorf("connect %s: %w", ws, err)
	}
	defer api.Client.Close()
	meta, err := api.RPC.State.GetMetadataLatest()
	if err != nil {
		return v, err
	}
	head, err := api.RPC.Chain.GetFinalizedHead()
	if err != nil {
		return v, err
	}
	read := func(item string) ([]byte, error) {
		key, err := types.CreateStorageKey(meta, "VectorDb", item, id)
		if err != nil {
			return nil, err
		}
		raw, err := api.RPC.State.GetStorageRaw(key, head)
		if err != nil || raw == nil {
			return nil, err
		}
		return *raw, nil
	}
	raw, err := read("VectorCommitments")
	if err != nil {
		return v, err
	}
	if len(raw) == 0 {
		return v, fmt.Errorf("commitment not found on chain")
	}
	if v.Commitment, err = decodeFull(raw); err != nil {
		return v, err
	}
	terms, err := read("SealedTerms")
	if err != nil {
		return v, err
	}
	if len(terms) > 0 {
		if v.CheckDeadline, err = decodeCheckDeadline(terms); err != nil {
			return v, err
		}
	}
	header, err := api.RPC.Chain.GetHeader(head)
	if err != nil {
		return v, err
	}
	v.Block = uint32(header.Number)
	return v, nil
}

// decodeCheckDeadline reads check_deadline from a SealedRecord: plain_root,
// key_hash, Option<key>, Option<u32>.
func decodeCheckDeadline(b []byte) (uint32, error) {
	bad := fmt.Errorf("bad sealed record")
	if len(b) < 66 {
		return 0, bad
	}
	i := 65
	switch b[64] {
	case 0:
	case 1:
		i += 32
	default:
		return 0, bad
	}
	switch {
	case len(b) == i+1 && b[i] == 0:
		return 0, nil
	case len(b) == i+5 && b[i] == 1:
		return binary.LittleEndian.Uint32(b[i+1:]), nil
	}
	return 0, bad
}
