package announce

import "encoding/hex"

// devSeedsHex are the public Substrate development seeds for //Alice and
// //Bob. Everyone knows them, so a signature made with them proves nothing:
// use them for local demos only. A test checks them against the //Alice and
// //Bob keys.
var devSeedsHex = map[string]string{
	"alice": "e5be9a5092b81bca64be81d212e7f2f9eba183bb7a90954f7b76361f6edb5c0a",
	"bob":   "398f0c28f98885e046333d4a41c19cee4c37368a9832c6502f6cfd182e2aef89",
}

// DevSeed returns the public development seed for "alice" or "bob".
func DevSeed(name string) ([32]byte, bool) {
	var seed [32]byte
	h, ok := devSeedsHex[name]
	if !ok {
		return seed, false
	}
	b, err := hex.DecodeString(h)
	if err != nil || len(b) != 32 {
		return seed, false
	}
	copy(seed[:], b)
	return seed, true
}
