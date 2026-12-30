package chain

import "testing"

func TestDecodeFull(t *testing.T) {
	b := make([]byte, 136)
	b = append(b, 7<<2)
	b = append(b, "csv.v1x"...)
	b = append(b, make([]byte, 10)...)
	b = append(b, 0xe8, 0x03)
	b = append(b, make([]byte, 14)...)
	c, err := decodeFull(b)
	if err != nil {
		t.Fatal(err)
	}
	if c.Metadata != "csv.v1x" {
		t.Fatalf("metadata %q", c.Metadata)
	}
	if c.Price.Int64() != 1000 || c.Status != 0 {
		t.Fatalf("price %s status %d", c.Price, c.Status)
	}
	if _, err := decodeFull(append(b, 0)); err == nil {
		t.Fatal("extra byte accepted")
	}
}
