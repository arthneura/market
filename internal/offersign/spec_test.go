package offersign

import (
	"bytes"
	"testing"
)

func specInputs() (int64, [32]byte, [32]byte, int64, int64, int64) {
	var did, root [32]byte
	for i := range did {
		did[i] = byte(i + 1)
		root[i] = byte(0xa0 + i)
	}
	return 7, did, root, 3, 1000, 1_796_603_600
}

func TestSpecMessageLayout(t *testing.T) {
	id, did, root, chunks, blocks, exp := specInputs()
	msg := SpecMessage(id, did, root, chunks, blocks, exp)

	if len(msg) != len(SpecDomain)+1+8+32+32+8+8+8 {
		t.Fatalf("unexpected length %d", len(msg))
	}
	if !bytes.HasPrefix(msg, []byte(SpecDomain)) || msg[len(SpecDomain)] != 0 {
		t.Fatal("message must start with the domain and a zero byte")
	}
	off := len(SpecDomain) + 1
	if msg[off+7] != 7 {
		t.Fatalf("offer id must be big-endian: %v", msg[off:off+8])
	}
	off += 8
	if !bytes.Equal(msg[off:off+32], did[:]) {
		t.Fatal("provider did must follow the offer id")
	}
	off += 32
	if !bytes.Equal(msg[off:off+32], root[:]) {
		t.Fatal("merkle root must follow the did")
	}
	if !bytes.Equal(msg, SpecMessage(id, did, root, chunks, blocks, exp)) {
		t.Fatal("message must be deterministic")
	}
}

func TestSpecMessageChangesWithEveryField(t *testing.T) {
	id, did, root, chunks, blocks, exp := specInputs()
	base := SpecMessage(id, did, root, chunks, blocks, exp)

	otherDid, otherRoot := did, root
	otherDid[0] ^= 1
	otherRoot[31] ^= 1

	variants := map[string][]byte{
		"offer id":          SpecMessage(id+1, did, root, chunks, blocks, exp),
		"provider did":      SpecMessage(id, otherDid, root, chunks, blocks, exp),
		"merkle root":       SpecMessage(id, did, otherRoot, chunks, blocks, exp),
		"total chunks":      SpecMessage(id, did, root, chunks+1, blocks, exp),
		"expires in blocks": SpecMessage(id, did, root, chunks, blocks+1, exp),
		"expires at":        SpecMessage(id, did, root, chunks, blocks, exp+1),
	}
	for name, msg := range variants {
		if bytes.Equal(msg, base) {
			t.Errorf("changing %s did not change the message", name)
		}
	}
}
