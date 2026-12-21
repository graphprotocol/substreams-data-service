package horizon

import (
	"github.com/streamingfast/eth-go"
)

// CollectionIDFromSessionID derives a session's collection ID as the keccak256
// of the session ID's UTF-8 bytes, the same value Solidity computes with
// keccak256(bytes(sessionId)). The mapping is one-way.
func CollectionIDFromSessionID(sessionID string) CollectionID {
	var c CollectionID
	copy(c[:], eth.Keccak256([]byte(sessionID)))
	return c
}
