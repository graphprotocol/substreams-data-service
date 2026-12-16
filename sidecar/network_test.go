package sidecar

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizeNetwork(t *testing.T) {
	tests := map[string]string{
		"mainnet":            "mainnet",
		"eth-mainnet":        "mainnet",
		" Ethereum_Mainnet ": "mainnet",
		"arb":                "arbitrum-one",
		"bsc":                "bsc",
		"":                   "",
		"   ":                "",
	}
	for raw, want := range tests {
		got, err := NormalizeNetwork(raw)
		require.NoError(t, err, "%q", raw)
		require.Equal(t, want, got, "%q", raw)
	}
}
