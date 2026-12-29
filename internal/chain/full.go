package chain

import "encoding/binary"
import "fmt"
import "math/big"

// decodeFull also reads status and price. The record must end exactly after
// price, so a changed layout is an error and never a wrong price.
func decodeFull(b []byte) (Commitment, error) {
	c, err := Decode(b)
	if err != nil {
		return c, err
	}
	bad := fmt.Errorf("unexpected commitment layout (%d bytes)", len(b))
	i := 136
	if i >= len(b) {
		return c, bad
	}
	var n int
	switch b[i] & 3 {
	case 0:
		n, i = int(b[i]>>2), i+1
	case 1:
		if i+1 >= len(b) {
			return c, bad
		}
		n, i = (int(b[i])|int(b[i+1])<<8)>>2, i+2
	default:
		return c, bad
	}
	i += n
	// status u8, created_at u32, expires_at u32, acknowledged_at Option<u32>
	if i+10 > len(b) {
		return c, bad
	}
	c.Metadata = string(b[i-n : i])
	c.Status = b[i]
	c.ExpiresAt = binary.LittleEndian.Uint32(b[i+5 : i+9])
	i += 9
	switch b[i] {
	case 0:
		i++
	case 1:
		if i+5 > len(b) {
			return c, bad
		}
		c.LockedAt = binary.LittleEndian.Uint32(b[i+1 : i+5])
		i += 5
	default:
		return c, bad
	}
	if len(b) != i+16 {
		return c, bad
	}
	le := make([]byte, 16)
	for k := 0; k < 16; k++ {
		le[15-k] = b[i+k]
	}
	c.Price = new(big.Int).SetBytes(le)
	return c, nil
}
