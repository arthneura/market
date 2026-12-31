package indexer

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/centrifuge/go-substrate-rpc-client/v4/types"
	"github.com/centrifuge/go-substrate-rpc-client/v4/types/codec"
)

func b32(v byte) (out [32]byte) {
	copy(out[:], bytes.Repeat([]byte{v}, 32))
	return out
}

// wire builds phase=Finalization, the event fields, then empty topics.
func wire(fields ...[]byte) []byte {
	out := []byte{1}
	for _, f := range fields {
		out = append(out, f...)
	}
	return append(out, 0)
}

func TestSealedEventDecode(t *testing.T) {
	id, a, b := b32(1), b32(2), b32(3)

	var reg EventVectorDbSealedRegistered
	if err := codec.Decode(wire(id[:], a[:], b[:]), &reg); err != nil {
		t.Fatal(err)
	}
	if reg.CommitmentID != id || reg.PlainRoot != a || reg.KeyHash != b {
		t.Fatalf("SealedRegistered: %+v", reg)
	}

	var rev EventVectorDbKeyRevealed
	if err := codec.Decode(wire(id[:], a[:], []byte{4, 3, 2, 1}), &rev); err != nil {
		t.Fatal(err)
	}
	if rev.CommitmentID != id || rev.Key != a || rev.CheckDeadline != types.U32(0x01020304) {
		t.Fatalf("KeyRevealed: %+v", rev)
	}

	var fraud EventVectorDbFraudProven
	if err := codec.Decode(wire(id[:], []byte{5, 0, 0, 0, 0, 0, 0, 0}), &fraud); err != nil {
		t.Fatal(err)
	}
	if fraud.CommitmentID != id || fraud.ChunkIndex != 5 {
		t.Fatalf("FraudProven: %+v", fraud)
	}

	var bad EventVectorDbSchemaViolationProven
	if err := codec.Decode(wire(id[:], []byte{6, 0, 0, 0, 0, 0, 0, 0}), &bad); err != nil {
		t.Fatal(err)
	}
	if bad.CommitmentID != id || bad.ChunkIndex != 6 {
		t.Fatalf("SchemaViolationProven: %+v", bad)
	}

	var set EventVectorDbSealedSettled
	if err := codec.Decode(wire(id[:], []byte{1}), &set); err != nil {
		t.Fatal(err)
	}
	if set.CommitmentID != id || !set.PaidSeller {
		t.Fatalf("SealedSettled: %+v", set)
	}
}

func TestHandleSealedStatuses(t *testing.T) {
	events := EventRecords{
		VectorDb_SealedRegistered:      []EventVectorDbSealedRegistered{{CommitmentID: b32(1)}},
		VectorDb_KeyRevealed:           []EventVectorDbKeyRevealed{{CommitmentID: b32(2)}},
		VectorDb_FraudProven:           []EventVectorDbFraudProven{{CommitmentID: b32(3)}},
		VectorDb_SchemaViolationProven: []EventVectorDbSchemaViolationProven{{CommitmentID: b32(5)}},
		VectorDb_SealedSettled: []EventVectorDbSealedSettled{
			{CommitmentID: b32(2), PaidSeller: true},
			{CommitmentID: b32(4), PaidSeller: false},
		},
	}
	var got []string
	handleSealed(&events, func(id [32]byte, status string) {
		got = append(got, string('0'+rune(id[0]))+":"+status)
	})
	want := []string{"2:revealed", "3:fraud_proven", "5:fraud_proven", "2:settled", "4:expired"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
