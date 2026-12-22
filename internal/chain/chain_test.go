package chain

import (
	"encoding/hex"
	"strings"
	"testing"
)

func TestDecodeAndCheck(t *testing.T) {
	id, root := strings.Repeat("11", 32), strings.Repeat("44", 32)
	b, err := hex.DecodeString(id + strings.Repeat("22", 32) + strings.Repeat("33", 32) + root + "0400000000000000")
	if err != nil {
		t.Fatal(err)
	}
	c, err := Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Check(id, root, 4); err != nil {
		t.Fatal(err)
	}
	if c.Check(id, strings.Repeat("55", 32), 4) == nil {
		t.Fatal("wrong root accepted")
	}
	if c.Check(id, root, 3) == nil {
		t.Fatal("wrong chunk count accepted")
	}
	if c.Check(strings.Repeat("66", 32), root, 4) == nil {
		t.Fatal("wrong id accepted")
	}
	if _, err := Decode(b[:135]); err == nil {
		t.Fatal("short record accepted")
	}
}
