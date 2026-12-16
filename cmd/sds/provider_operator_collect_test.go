package main

import (
	"encoding/json"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	chainclient "github.com/graphprotocol/substreams-data-service/contracts/chain"
	horizoncontracts "github.com/graphprotocol/substreams-data-service/contracts/horizon"
	"github.com/stretchr/testify/require"
)

var (
	collectTestDataService = common.HexToAddress("0x3333333333333333333333333333333333333333")
	collectTestProvider    = common.HexToAddress("0x2222222222222222222222222222222222222222")
	servicePaymentTopic    = crypto.Keccak256Hash([]byte("ServicePaymentCollected(address,uint8,uint256)"))
)

func collectTestLog(tokens int64) *types.Log {
	return &types.Log{
		Address: collectTestDataService,
		Topics: []common.Hash{
			servicePaymentTopic,
			common.BytesToHash(collectTestProvider.Bytes()),
			common.BigToHash(big.NewInt(int64(horizoncontracts.PaymentTypeQueryFee))),
		},
		Data: common.LeftPadBytes(big.NewInt(tokens).Bytes(), 32),
	}
}

func TestCollectedAmountFromResult(t *testing.T) {
	truncated := collectTestLog(5)
	truncated.Data = truncated.Data[:10]

	tests := []struct {
		name        string
		result      *chainclient.TxResult
		wantAmount  int64
		wantWarning string
	}{
		{"nil result", nil, 0, "collected amount not recorded: no receipt available"},
		{"nil receipt", &chainclient.TxResult{}, 0, "collected amount not recorded: no receipt available"},
		{"no matching logs", &chainclient.TxResult{Receipt: &types.Receipt{Logs: []*types.Log{}}}, 0, "collected amount not recorded: no ServicePaymentCollected event in receipt"},
		{"one match", &chainclient.TxResult{Receipt: &types.Receipt{Logs: []*types.Log{collectTestLog(5)}}}, 5, ""},
		{"two matches", &chainclient.TxResult{Receipt: &types.Receipt{Logs: []*types.Log{collectTestLog(5), collectTestLog(7)}}}, 5, "multiple ServicePaymentCollected events in receipt; recorded the first"},
		{"decode error", &chainclient.TxResult{Receipt: &types.Receipt{Logs: []*types.Log{truncated}}}, 0, "collected amount not recorded: "},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			amount, warning := collectedAmountFromResult(horizoncontracts.MustNewDataService(), tt.result, collectTestDataService, collectTestProvider)
			if tt.wantAmount == 0 {
				require.Nil(t, amount)
			} else {
				require.Equal(t, tt.wantAmount, amount.Int64())
			}
			if tt.name == "decode error" {
				require.Contains(t, warning, tt.wantWarning)
				require.Contains(t, warning, "decoding ServicePaymentCollected log")
			} else {
				require.Equal(t, tt.wantWarning, warning)
			}
		})
	}
}

func TestProviderCollectOutputCollectedAmountJSON(t *testing.T) {
	keys := func(o *providerCollectOutput) map[string]any {
		raw, err := json.Marshal(o)
		require.NoError(t, err)
		var m map[string]any
		require.NoError(t, json.Unmarshal(raw, &m))
		return m
	}

	unknown := keys(&providerCollectOutput{})
	require.NotContains(t, unknown, "collected_amount")
	require.NotContains(t, unknown, "collected_amount_raw")

	known := keys(&providerCollectOutput{CollectedAmount: "5 GRT", CollectedAmountRaw: "5"})
	require.Contains(t, known, "collected_amount")
	require.Contains(t, known, "collected_amount_raw")
}
