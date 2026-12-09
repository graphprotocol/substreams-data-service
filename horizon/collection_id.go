package horizon

import (
	"errors"

	"github.com/streamingfast/eth-go"
)

// CollectionIDFromSessionID derives a session's collection ID as the keccak256
// of the session ID's UTF-8 bytes, the same value Solidity computes with
// keccak256(bytes(sessionId)). The mapping is one-way.
func CollectionIDFromSessionID(sessionID string) (CollectionID, error) {
	var c CollectionID
	if sessionID == "" {
		return c, errors.New("invalid session id: empty")
	}

	copy(c[:], eth.Keccak256([]byte(sessionID)))
	return c, nil
}
