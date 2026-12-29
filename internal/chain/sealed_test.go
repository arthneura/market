package chain

import "testing"

func TestDecodeCheckDeadline(t *testing.T) {
	head := make([]byte, 64)
	rec := func(tail ...byte) []byte { return append(append([]byte{}, head...), tail...) }
	withKey := append(append([]byte{1}, make([]byte, 32)...), 1, 0x10, 0x27, 0, 0)
	for _, c := range []struct {
		name string
		in   []byte
		want uint32
		ok   bool
	}{
		{"not revealed", rec(0, 0), 0, true},
		{"revealed", rec(withKey...), 10000, true},
		{"short", rec(0), 0, false},
		{"bad key tag", rec(2, 0), 0, false},
		{"truncated deadline", rec(0, 1, 1), 0, false},
	} {
		got, err := decodeCheckDeadline(c.in)
		if (err == nil) != c.ok || got != c.want {
			t.Errorf("%s: got %d err=%v", c.name, got, err)
		}
	}
}
