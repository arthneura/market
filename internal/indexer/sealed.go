package indexer

import (
	"encoding/hex"
	"log"

	"github.com/centrifuge/go-substrate-rpc-client/v4/types"
)

// Sealed (pay-on-key-reveal) path of pallet-vector-db. register_sealed emits
// CommitmentRegistered first, so the row already exists as "registered".
// Then: revealed -> settled, or fraud_proven (also used for a proven schema
// violation, which ends the same way); no key in time -> expired.
// The revealed key is deliberately neither stored nor logged.
// Field order must match the pallet's Event enum.

type EventVectorDbSealedRegistered struct {
	Phase        types.Phase
	CommitmentID [32]byte
	PlainRoot    [32]byte
	KeyHash      [32]byte
	Topics       []types.Hash
}

type EventVectorDbKeyRevealed struct {
	Phase         types.Phase
	CommitmentID  [32]byte
	Key           [32]byte
	CheckDeadline types.U32
	Topics        []types.Hash
}

type EventVectorDbFraudProven struct {
	Phase        types.Phase
	CommitmentID [32]byte
	ChunkIndex   types.U64
	Topics       []types.Hash
}

type EventVectorDbSchemaViolationProven struct {
	Phase        types.Phase
	CommitmentID [32]byte
	ChunkIndex   types.U64
	Topics       []types.Hash
}

type EventVectorDbSealedSettled struct {
	Phase        types.Phase
	CommitmentID [32]byte
	PaidSeller   bool
	Topics       []types.Hash
}

// handleSealed reports status changes in lifecycle order, so that a reveal and
// a settle in the same block end as the later status.
func handleSealed(events *EventRecords, set func(id [32]byte, status string)) {
	for _, e := range events.VectorDb_SealedRegistered {
		log.Printf("SEALED registered id=%s", hex.EncodeToString(e.CommitmentID[:]))
	}
	for _, e := range events.VectorDb_KeyRevealed {
		log.Printf("SEALED key revealed id=%s", hex.EncodeToString(e.CommitmentID[:]))
		set(e.CommitmentID, "revealed")
	}
	for _, e := range events.VectorDb_FraudProven {
		log.Printf("SEALED fraud proven id=%s chunk=%d", hex.EncodeToString(e.CommitmentID[:]), uint64(e.ChunkIndex))
		set(e.CommitmentID, "fraud_proven")
	}
	for _, e := range events.VectorDb_SchemaViolationProven {
		log.Printf("SEALED schema violation id=%s chunk=%d", hex.EncodeToString(e.CommitmentID[:]), uint64(e.ChunkIndex))
		set(e.CommitmentID, "fraud_proven")
	}
	for _, e := range events.VectorDb_SealedSettled {
		status := "expired"
		if e.PaidSeller {
			status = "settled"
		}
		log.Printf("SEALED settled id=%s status=%s", hex.EncodeToString(e.CommitmentID[:]), status)
		set(e.CommitmentID, status)
	}
}
