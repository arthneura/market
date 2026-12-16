package main

import (
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/arthneura/arthneura-market/internal/announce"
)

// identity is the seller on whose behalf a spec is signed.
type identity struct {
	DID  string
	Seed [32]byte
}

func parseSeed(s string) ([32]byte, error) {
	var seed [32]byte
	b, err := hex.DecodeString(strings.TrimPrefix(strings.TrimSpace(s), "0x"))
	if err != nil || len(b) != 32 {
		return seed, errors.New("controller seed must be 32-byte hex")
	}
	copy(seed[:], b)
	return seed, nil
}

// loadIdentity finds the seller's identity the way accept-me does.
//
// DID: OWNER_DID, else owner.did in the owner directory.
// Seed: CONTROLLER_SEED, else the public dev key named by SIGNER (alice or
// bob), else controller.seed in the owner directory.
// Owner directory: OWNER_DIR, else the path in ~/.arthneura/owner.dir.
//
// It returns nil, nil when nothing is configured, so the caller can fall back
// to the old unsigned request. Half of an identity is an error.
func loadIdentity(getenv func(string) string, readFile func(string) ([]byte, error), home string) (*identity, error) {
	did := strings.TrimPrefix(strings.TrimSpace(getenv("OWNER_DID")), "0x")
	var seed [32]byte
	haveSeed := false

	if h := strings.TrimSpace(getenv("CONTROLLER_SEED")); h != "" {
		s, err := parseSeed(h)
		if err != nil {
			return nil, err
		}
		seed, haveSeed = s, true
	} else if s, ok := announce.DevSeed(strings.TrimSpace(getenv("SIGNER"))); ok {
		seed, haveSeed = s, true
	}

	dir := strings.TrimSpace(getenv("OWNER_DIR"))
	if dir == "" && home != "" {
		if b, err := readFile(filepath.Join(home, ".arthneura", "owner.dir")); err == nil {
			dir = strings.TrimSpace(string(b))
		}
	}
	if dir != "" {
		if did == "" {
			if b, err := readFile(filepath.Join(dir, "owner.did")); err == nil {
				did = strings.TrimPrefix(strings.TrimSpace(string(b)), "0x")
			}
		}
		if !haveSeed {
			if b, err := readFile(filepath.Join(dir, "controller.seed")); err == nil {
				s, err := parseSeed(string(b))
				if err != nil {
					return nil, fmt.Errorf("%s: %w", filepath.Join(dir, "controller.seed"), err)
				}
				seed, haveSeed = s, true
			}
		}
	}

	switch {
	case !haveSeed && did == "":
		return nil, nil
	case !haveSeed:
		return nil, errors.New("the seller DID is known but there is no controller seed (set CONTROLLER_SEED or SIGNER, or put controller.seed in OWNER_DIR)")
	case did == "":
		return nil, errors.New("a controller seed was found but not the seller DID: set OWNER_DID or put owner.did in OWNER_DIR")
	}
	return &identity{DID: did, Seed: seed}, nil
}
