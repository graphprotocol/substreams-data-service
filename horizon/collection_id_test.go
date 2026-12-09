package horizon

import (
	"encoding/hex"
	"testing"

	gethcrypto "github.com/ethereum/go-ethereum/crypto"
	"github.com/graphprotocol/substreams-data-service/internal/session"
	"github.com/stretchr/testify/require"
)

func TestCollectionIDFromSessionID_Vector(t *testing.T) {
	// Expected value from `cast keccak "AAECAwQFBgcICQoLDA0ODw"`.
	id := "AAECAwQFBgcICQoLDA0ODw"

	c, err := CollectionIDFromSessionID(id)
	require.NoError(t, err)
	require.Equal(t, "9a21eb78f0c6bbc8f1b4a1090ec80fcabf799a89f5c0c33d7c0cb04e066a9108", hex.EncodeToString(c[:]))
	require.Equal(t, gethcrypto.Keccak256Hash([]byte(id)).Bytes(), c[:])
}

func TestCollectionIDFromSessionID_Deterministic(t *testing.T) {
	id := session.GenerateID()

	a, err := CollectionIDFromSessionID(id)
	require.NoError(t, err)
	b, err := CollectionIDFromSessionID(id)
	require.NoError(t, err)
	require.Equal(t, a, b)
}

func TestCollectionIDFromSessionID_DistinctSessions(t *testing.T) {
	a, err := CollectionIDFromSessionID(session.GenerateID())
	require.NoError(t, err)
	b, err := CollectionIDFromSessionID(session.GenerateID())
	require.NoError(t, err)
	require.NotEqual(t, a, b)
}

func TestCollectionIDFromSessionID_RejectsEmpty(t *testing.T) {
	_, err := CollectionIDFromSessionID("")
	require.Error(t, err)
}
