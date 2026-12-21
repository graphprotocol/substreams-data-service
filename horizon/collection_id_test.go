package horizon

import (
	"encoding/hex"
	"testing"

	gethcrypto "github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"
)

func TestCollectionIDFromSessionID_Vector(t *testing.T) {
	// Expected value from `cast keccak "AAECAwQFBgcICQoLDA0ODw"`.
	id := "AAECAwQFBgcICQoLDA0ODw"

	c := CollectionIDFromSessionID(id)
	require.Equal(t, "9a21eb78f0c6bbc8f1b4a1090ec80fcabf799a89f5c0c33d7c0cb04e066a9108", hex.EncodeToString(c[:]))
	require.Equal(t, gethcrypto.Keccak256Hash([]byte(id)).Bytes(), c[:])
}
