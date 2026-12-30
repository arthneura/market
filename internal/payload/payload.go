// Package payload turns the file a seller wants to sell into the chunks, the
// Merkle root and the chunking mode that the chain, the market and the
// provider all have to agree on. It follows offchain-vector-db in
// arthneura-core, which splits the bytes the same way before it registers a
// commitment.
package payload

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/arthneura/arthneura-market/internal/merkle"
	"github.com/arthneura/arthneura-market/internal/schema"
)

const (
	// MaxBytes is the largest payload the runtime hands to the offchain client.
	// The client reads the payload from an environment variable, which the
	// operating system bounds, so the limit stays far below it.
	MaxBytes = 256 << 10
	// MaxChunks is the pull default (PULL_MAX_CHUNKS): a seller must not sell
	// what an ordinary buyer refuses to download.
	MaxChunks = 10000
	// MaxChunkBytes is the chain's MAX_CHUNK_LEN.
	MaxChunkBytes = 1024
)

const (
	ModeRows  = "rows"
	ModeBytes = "bytes"
)

// Prepared is a payload ready to be committed.
type Prepared struct {
	Mode   string
	Chunks [][]byte
	Root   [32]byte
}

// RootHex is the Merkle root in lowercase hex, without a 0x prefix.
func (p Prepared) RootHex() string { return hex.EncodeToString(p.Root[:]) }

// ModeFor says how a schema is split: csv.v1 is one leaf per row, every other
// schema is fixed-size pieces of the raw bytes.
func ModeFor(schemaID string) (string, error) {
	id, err := schema.Canonical(schemaID)
	if err != nil {
		return "", err
	}
	if id == schema.CSVv1 {
		return ModeRows, nil
	}
	return ModeBytes, nil
}

// Prepare checks the payload for the schema and splits it. Anything the
// offchain client could not carry exactly is refused here, so that nothing is
// registered for bytes other than the seller's.
func Prepare(schemaID string, data []byte) (Prepared, error) {
	mode, err := ModeFor(schemaID)
	if err != nil {
		return Prepared{}, err
	}
	if len(data) == 0 {
		return Prepared{}, fmt.Errorf("payload is empty")
	}
	if len(data) > MaxBytes {
		return Prepared{}, fmt.Errorf("payload is %d bytes, the limit is %d", len(data), MaxBytes)
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return Prepared{}, fmt.Errorf("payload contains a NUL byte")
	}
	if !utf8.Valid(data) {
		return Prepared{}, fmt.Errorf("payload is not valid UTF-8")
	}

	var chunks [][]byte
	if mode == ModeRows {
		chunks, err = rowChunks(data)
		if err != nil {
			return Prepared{}, err
		}
		if err := checkCSV(chunks); err != nil {
			return Prepared{}, err
		}
	} else {
		chunks = byteChunks(data)
	}
	if len(chunks) == 0 {
		return Prepared{}, fmt.Errorf("payload has no chunks")
	}
	if len(chunks) > MaxChunks {
		return Prepared{}, fmt.Errorf("payload has %d chunks, the limit is %d", len(chunks), MaxChunks)
	}
	return Prepared{Mode: mode, Chunks: chunks, Root: merkle.Root(chunks)}, nil
}

// rowChunks splits like the offchain client in rows mode: on \n, a trailing \r
// dropped, empty lines skipped, no line longer than a chunk.
func rowChunks(data []byte) ([][]byte, error) {
	var out [][]byte
	for _, line := range bytes.Split(data, []byte("\n")) {
		if len(line) > 0 && line[len(line)-1] == '\r' {
			line = line[:len(line)-1]
		}
		if len(line) == 0 {
			continue
		}
		if len(line) > MaxChunkBytes {
			return nil, fmt.Errorf("row %d is %d bytes, the limit is %d", len(out), len(line), MaxChunkBytes)
		}
		out = append(out, append([]byte(nil), line...))
	}
	return out, nil
}

// byteChunks splits like the offchain client in bytes mode: pieces of
// MaxChunkBytes, the last one shorter.
func byteChunks(data []byte) [][]byte {
	var out [][]byte
	for len(data) > 0 {
		n := MaxChunkBytes
		if len(data) < n {
			n = len(data)
		}
		out = append(out, append([]byte(nil), data[:n]...))
		data = data[n:]
	}
	return out
}

// checkCSV applies the csv.v1 rules (docs/schemas/csv.v1.md) to the rows: the
// header, then at least one row. The rows are checked as split above, so what
// is checked is what is committed. The size limit counts a newline for every
// row, because that is the file the buyer rebuilds and checks again.
func checkCSV(rows [][]byte) error {
	if len(rows) < 2 {
		return fmt.Errorf("csv.v1 needs a header and at least one row")
	}
	size := 0
	for i, r := range rows {
		size += len(r) + 1
		if v := CheckChunk(i, r); v != "" {
			return csvError(i, v)
		}
	}
	if size > MaxBytes {
		return fmt.Errorf("csv.v1 file is %d bytes with a newline on every row, the limit is %d", size, MaxBytes)
	}
	return nil
}

func csvError(row int, v Violation) error {
	switch v {
	case VHeader:
		return fmt.Errorf("csv.v1 header must be company,domain,email")
	case VColumns:
		return fmt.Errorf("csv.v1 row %d is missing columns", row)
	case VCompany:
		return fmt.Errorf("csv.v1 row %d has an empty company", row)
	case VDomain:
		return fmt.Errorf("csv.v1 row %d has a bad domain", row)
	case VEmail:
		return fmt.Errorf("csv.v1 row %d has a bad email", row)
	}
	return fmt.Errorf("csv.v1 row %d is not valid: %s", row, v)
}

func splitFields(row []byte) []string {
	parts := strings.Split(string(row), ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}
