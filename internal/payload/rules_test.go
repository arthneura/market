package payload

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strconv"
	"strings"
	"testing"
)

// The same hash is pinned in arthneura-core's primitives/csv-rules.
const casesSHA256 = "99cf60b412232f87aeeed837f821ccce28d8398e69469f18df76d19bf1a247b7"

func TestSharedCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/cases.tsv")
	if err != nil {
		t.Fatal(err)
	}
	if sum := sha256.Sum256(raw); hex.EncodeToString(sum[:]) != casesSHA256 {
		t.Fatalf("cases.tsv differs from the core copy: %x", sum)
	}
	for _, line := range strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 4 {
			t.Fatalf("bad line: %q", line)
		}
		index, err := strconv.Atoi(f[1])
		if err != nil {
			t.Fatal(err)
		}
		chunk, err := hex.DecodeString(f[2])
		if err != nil {
			t.Fatal(err)
		}
		got := string(CheckChunk(index, chunk))
		if got == "" {
			got = "ok"
		}
		if got != f[3] {
			t.Errorf("%s: got %s, want %s", f[0], got, f[3])
		}
	}
}

// A file at the limit with no final newline is one byte over for the buyer.
func TestCSVSizeCountsEveryNewline(t *testing.T) {
	head, base := "company,domain,email\n", "acme,acme.example,a@acme.example,"
	row := base + strings.Repeat("x", 99-len(base)) + "\n" // 100 bytes
	data := head + strings.Repeat(row, (MaxBytes-len(head)-len(base))/len(row))
	over := data + base + strings.Repeat("x", MaxBytes-len(data)-len(base))
	if len(over) != MaxBytes {
		t.Fatalf("bad test data: %d bytes", len(over))
	}
	if _, err := Prepare("csv.v1", []byte(over)); err == nil {
		t.Fatal("accepted a file the buyer would refuse")
	}
	if _, err := Prepare("csv.v1", []byte(over[:len(over)-1])); err != nil {
		t.Fatalf("one byte smaller must pass: %v", err)
	}
}
