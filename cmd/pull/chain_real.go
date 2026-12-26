//go:build !fakechain

package main

import (
	"time"

	"github.com/arthneura/arthneura-market/internal/chain"
)

func readChain(ws, id string, timeout time.Duration) (chain.Commitment, error) {
	return chain.Read(ws, id, timeout)
}

func readPlainRoot(ws, id string, timeout time.Duration) ([32]byte, bool, error) {
	return chain.SealedPlainRoot(ws, id, timeout)
}
