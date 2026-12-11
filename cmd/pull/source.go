package main

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/arthneura/arthneura-market/internal/announce"
	"github.com/arthneura/arthneura-market/internal/delivery"
)

// announced is the delivery announcement the market relays: the provider's
// descriptor and its signature over it.
type announced struct {
	Descriptor json.RawMessage `json:"descriptor"`
	Signature  string          `json:"signature"`
}

// source says where to fetch a commitment's data from.
type source struct {
	base     string // base URL without a trailing slash
	label    string
	legacy   bool // came from the old deliver_url, not from a descriptor
	verified bool // the descriptor signature was checked against a trusted key
}

// controllerFromEnv reads PROVIDER_CONTROLLER, the provider's controller public
// key (32-byte hex). It must come from somewhere other than the market, for
// example the consumer's own chain node, or checking the signature proves
// nothing. It returns nil when the variable is not set.
func controllerFromEnv() (*[32]byte, error) {
	v := strings.TrimPrefix(strings.TrimSpace(os.Getenv("PROVIDER_CONTROLLER")), "0x")
	if v == "" {
		return nil, nil
	}
	b, err := hex.DecodeString(v)
	if err != nil || len(b) != 32 {
		return nil, fmt.Errorf("PROVIDER_CONTROLLER must be a 32-byte hex public key")
	}
	var k [32]byte
	copy(k[:], b)
	return &k, nil
}

// pickSource decides where the data comes from.
//
//   - A commitment with a delivery descriptor uses it. If the descriptor is
//     invalid, expired or badly signed that is an error: there is no silent
//     fallback to deliver_url, which would let a bad descriptor downgrade us.
//   - Otherwise the old deliver_url is used, unless requireDescriptor is set.
//
// With a controller key the descriptor signature is verified; without one only
// the descriptor's own rules (public host, expiry window, seq) are checked.
func pickSource(c commitment, idHex string, controller *[32]byte, opt delivery.Options, requireDescriptor bool) (source, error) {
	if c.Delivery != nil {
		d, err := delivery.Parse(c.Delivery.Descriptor)
		if err != nil {
			return source{}, err
		}
		verified := false
		if controller != nil {
			idb, err := hex.DecodeString(strings.TrimPrefix(idHex, "0x"))
			if err != nil || len(idb) != 32 {
				return source{}, fmt.Errorf("commitment id must be 32-byte hex")
			}
			sigb, err := hex.DecodeString(strings.TrimPrefix(strings.TrimSpace(c.Delivery.Signature), "0x"))
			if err != nil || len(sigb) != 64 {
				return source{}, fmt.Errorf("the announced signature must be 64-byte hex")
			}
			var id [32]byte
			var sig [64]byte
			copy(id[:], idb)
			copy(sig[:], sigb)
			if err := announce.VerifyDescriptor(*controller, sig, id, d, opt); err != nil {
				return source{}, fmt.Errorf("descriptor signature check failed: %w", err)
			}
			verified = true
		} else if err := d.Validate(opt); err != nil {
			return source{}, err
		}
		return source{
			base:     d.BaseURL,
			label:    fmt.Sprintf("descriptor seq=%d", d.Seq),
			verified: verified,
		}, nil
	}

	if requireDescriptor {
		return source{}, fmt.Errorf("the provider has not announced a delivery descriptor (PULL_REQUIRE_DESCRIPTOR=1)")
	}
	if strings.TrimSpace(c.DeliverURL) == "" {
		return source{}, fmt.Errorf("the provider has not announced where to fetch the data")
	}
	base, err := checkDeliverURL(c.DeliverURL)
	if err != nil {
		return source{}, err
	}
	return source{base: base, label: "legacy deliver_url", legacy: true}, nil
}
