package payload

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/arthneura/arthneura-market/internal/merkle"
)

// Roots the chain has accepted for these bytes: the settled demo deals.
const (
	goodCSVRoot     = "471f8c2f416383e77d2ac60528d57b448131832add777af8a571697e22e46212"
	demoPayloadRoot = "9142ff269362d78a4ed27fae5a2a0a28bc9f9f278508139f45ccad8bb0ef326f"
)

func TestPrepareGoodCSVMatchesTheChainRoot(t *testing.T) {
	data, err := os.ReadFile("../../testdata/csv/good.csv")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Prepare("csv.v1", data)
	if err != nil {
		t.Fatal(err)
	}
	if p.Mode != ModeRows || len(p.Chunks) != 3 || p.RootHex() != goodCSVRoot {
		t.Fatalf("mode=%s chunks=%d root=%s", p.Mode, len(p.Chunks), p.RootHex())
	}
}

func TestPrepareDemoPayloadMatchesTheChainRoot(t *testing.T) {
	p, err := Prepare("bytes.v1", []byte("arthneura stamp payload"))
	if err != nil {
		t.Fatal(err)
	}
	if p.Mode != ModeBytes || len(p.Chunks) != 1 || p.RootHex() != demoPayloadRoot {
		t.Fatalf("mode=%s chunks=%d root=%s", p.Mode, len(p.Chunks), p.RootHex())
	}
}

func TestRowsModeIgnoresCRLFBlankLinesAndTheLastNewline(t *testing.T) {
	a := "company,domain,email\nacme,acme.example,a@acme.example\nbeta,beta.example,b@beta.example\n"
	b := "company,domain,email\r\n\r\nacme,acme.example,a@acme.example\r\nbeta,beta.example,b@beta.example"
	pa, err := Prepare("csv.v1", []byte(a))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := Prepare("csv.v1", []byte(b))
	if err != nil {
		t.Fatal(err)
	}
	if pa.Root != pb.Root || len(pa.Chunks) != 3 {
		t.Fatal("the same rows must give the same chunks and root whatever the line endings")
	}
}

func TestBytesModeSplitsIn1024ByteChunks(t *testing.T) {
	data := bytes.Repeat([]byte("a"), 2*MaxChunkBytes+1)
	p, err := Prepare("bytes.v1", data)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Chunks) != 3 || len(p.Chunks[0]) != MaxChunkBytes || len(p.Chunks[2]) != 1 {
		t.Fatalf("unexpected chunks: %d", len(p.Chunks))
	}
	if p.Root != merkle.Root(p.Chunks) {
		t.Fatal("root must be the Merkle root of the chunks")
	}
	var joined []byte
	for _, c := range p.Chunks {
		joined = append(joined, c...)
	}
	if !bytes.Equal(joined, data) {
		t.Fatal("the chunks must give the payload back exactly")
	}
}

func TestEveryNonCSVSchemaUsesBytesMode(t *testing.T) {
	for _, s := range []string{"bytes.v1", "api.v1", "job.v1", "meter.v1"} {
		if m, err := ModeFor(s); err != nil || m != ModeBytes {
			t.Fatalf("%s: %q %v", s, m, err)
		}
	}
	if m, err := ModeFor("csv.v1"); err != nil || m != ModeRows {
		t.Fatalf("csv.v1: %q %v", m, err)
	}
	if _, err := ModeFor("nope.v9"); err == nil {
		t.Fatal("an unknown schema must be refused")
	}
}

func TestPrepareRefusesWhatCannotBeCarriedExactly(t *testing.T) {
	cases := map[string]struct {
		schema string
		data   []byte
	}{
		"empty":          {"bytes.v1", nil},
		"too big":        {"bytes.v1", bytes.Repeat([]byte("a"), MaxBytes+1)},
		"nul byte":       {"bytes.v1", []byte("ab\x00cd")},
		"not utf-8":      {"bytes.v1", []byte{0xff, 0xfe, 0x41}},
		"unknown":        {"nope.v9", []byte("x")},
		"long csv row":   {"csv.v1", []byte("company,domain,email\n" + strings.Repeat("x", MaxChunkBytes+1) + "\n")},
		"csv no row":     {"csv.v1", []byte("company,domain,email\n")},
		"csv bad head":   {"csv.v1", []byte("a,b,c\nx,y,z@w\n")},
		"csv bad email":  {"csv.v1", []byte("company,domain,email\nacme,acme.example,nope\n")},
		"csv bad domain": {"csv.v1", []byte("company,domain,email\nacme,https://acme.example,a@b\n")},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Prepare(c.schema, c.data); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestPrepareRefusesMoreChunksThanAPullAllows(t *testing.T) {
	var b strings.Builder
	b.WriteString("company,domain,email\n")
	for i := 0; i < MaxChunks+1; i++ {
		b.WriteString("a,b,c@d\n")
	}
	if _, err := Prepare("csv.v1", []byte(b.String())); err == nil {
		t.Fatal("more than MaxChunks rows must be refused")
	}
}

// The rules here and in cmd/csvcheck must agree on the test files.
func TestCSVRulesAgreeWithCsvcheckOnTheTestFiles(t *testing.T) {
	for file, ok := range map[string]bool{"good.csv": true, "bad-email.csv": false, "bad-header.csv": false} {
		data, err := os.ReadFile("../../testdata/csv/" + file)
		if err != nil {
			t.Fatal(err)
		}
		_, err = Prepare("csv.v1", data)
		if (err == nil) != ok {
			t.Fatalf("%s: accepted=%v, want %v (%v)", file, err == nil, ok, err)
		}
	}
}
