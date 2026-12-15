package offersign

import "encoding/binary"

// SpecDomain prefixes every delivery-spec message.
const SpecDomain = "arthneura-spec-v1"

// SpecMessage is the exact byte string a seller signs to set an offer's
// delivery spec:
//
//	SpecDomain || 0x00 || offer_id (8) || provider_did (32) || merkle_root (32)
//	           || total_chunks (8) || expires_in_blocks (8) || expires_at (8)
//
// Every field has a fixed length, so two different specs can never produce the
// same message. Integers are big-endian. expires_at is when the signature stops
// being valid, not part of the spec itself.
func SpecMessage(offerID int64, providerDid, merkleRoot [32]byte, totalChunks, expiresInBlocks, expiresAt int64) []byte {
	msg := make([]byte, 0, len(SpecDomain)+1+8+32+32+8+8+8)
	msg = append(msg, SpecDomain...)
	msg = append(msg, 0)
	msg = binary.BigEndian.AppendUint64(msg, uint64(offerID))
	msg = append(msg, providerDid[:]...)
	msg = append(msg, merkleRoot[:]...)
	msg = binary.BigEndian.AppendUint64(msg, uint64(totalChunks))
	msg = binary.BigEndian.AppendUint64(msg, uint64(expiresInBlocks))
	msg = binary.BigEndian.AppendUint64(msg, uint64(expiresAt))
	return msg
}
