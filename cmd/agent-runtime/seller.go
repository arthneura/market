package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/arthneura/arthneura-market/internal/payload"
)

// demoPayload is the payload the runtime used to attach to every accepted
// offer. It is only used when ARTHNEURA_RUNTIME_DEMO_PAYLOAD=1, for lab runs.
const demoPayload = "arthneura stamp payload"

func demoPayloadAllowed() bool {
	return os.Getenv("ARTHNEURA_RUNTIME_DEMO_PAYLOAD") == "1"
}

// payloadPath is where the seller keeps the data of a listing:
// <drawer>/payload/<listing id>.
func payloadPath(dir string, listingID int64) string {
	return filepath.Join(dir, "payload", strconv.FormatInt(listingID, 10))
}

// sellerPayload returns the payload the seller sells for a listing. With no
// file it is the demo payload when the demo flag is set, and otherwise an
// error, so no spec is set for bytes the seller never chose. The returned
// string says where the bytes came from.
func sellerPayload(dir string, listingID int64, schemaID string) (payload.Prepared, []byte, string, error) {
	path := payloadPath(dir, listingID)
	data, err := os.ReadFile(path)
	source := path
	if err != nil {
		if !os.IsNotExist(err) {
			return payload.Prepared{}, nil, "", err
		}
		if !demoPayloadAllowed() {
			return payload.Prepared{}, nil, "", fmt.Errorf("no payload file %s (set ARTHNEURA_RUNTIME_DEMO_PAYLOAD=1 to sell the demo payload)", path)
		}
		data, source = []byte(demoPayload), "demo payload"
	}
	p, err := payload.Prepare(schemaID, data)
	if err != nil {
		return payload.Prepared{}, nil, "", fmt.Errorf("%s: %w", source, err)
	}
	return p, data, source, nil
}

// rootMatches compares a Merkle root in hex with or without 0x.
func rootMatches(a, b string) bool {
	norm := func(s string) string { return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(s), "0x")) }
	return norm(a) != "" && norm(a) == norm(b)
}
