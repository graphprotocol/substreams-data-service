package horizoncontracts

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/stretchr/testify/require"
)

var (
	testDataService = common.HexToAddress("0x3333333333333333333333333333333333333333")
	testProvider    = common.HexToAddress("0x2222222222222222222222222222222222222222")
)

func servicePaymentCollectedLog(t *testing.T, ds *DataService, emitter, provider common.Address, feeType uint8, tokens *big.Int) *types.Log {
	t.Helper()

	event := ds.abi.Events["ServicePaymentCollected"]
	data, err := event.Inputs.NonIndexed().Pack(tokens)
	require.NoError(t, err)

	return &types.Log{
		Address: emitter,
		Topics: []common.Hash{
			event.ID,
			common.BytesToHash(provider.Bytes()),
			common.BigToHash(big.NewInt(int64(feeType))),
		},
		Data: data,
	}
}

func TestQueryFeeCollectedFromLogs_Match(t *testing.T) {
	ds := MustNewDataService()
	tokens, _ := new(big.Int).SetString("2000000000000000000", 10)
	logs := []*types.Log{servicePaymentCollectedLog(t, ds, testDataService, testProvider, PaymentTypeQueryFee, tokens)}

	got, err := ds.QueryFeeCollectedFromLogs(logs, testDataService, testProvider)
	require.NoError(t, err)
	require.Equal(t, 0, tokens.Cmp(got))
}

func TestQueryFeeCollectedFromLogs_IgnoresNonMatching(t *testing.T) {
	ds := MustNewDataService()
	tests := map[string]func(l *types.Log){
		"other address": func(l *types.Log) { l.Address = common.HexToAddress("0x4444444444444444444444444444444444444444") },
		"other provider": func(l *types.Log) {
			l.Topics[1] = common.BytesToHash(common.HexToAddress("0x5555555555555555555555555555555555555555").Bytes())
		},
		"other event":    func(l *types.Log) { l.Topics[0] = common.HexToHash("0x01") },
		"missing topics": func(l *types.Log) { l.Topics = l.Topics[:1] },
		"other fee type": func(l *types.Log) { l.Topics[2] = common.BigToHash(big.NewInt(1)) },
	}

	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			log := servicePaymentCollectedLog(t, ds, testDataService, testProvider, PaymentTypeQueryFee, big.NewInt(5))
			mutate(log)

			got, err := ds.QueryFeeCollectedFromLogs([]*types.Log{log}, testDataService, testProvider)
			require.NoError(t, err)
			require.Nil(t, got)
		})
	}
}

func TestQueryFeeCollectedFromLogs_DecodeError(t *testing.T) {
	ds := MustNewDataService()
	log := servicePaymentCollectedLog(t, ds, testDataService, testProvider, PaymentTypeQueryFee, big.NewInt(5))
	log.Data = log.Data[:10]

	_, err := ds.QueryFeeCollectedFromLogs([]*types.Log{log}, testDataService, testProvider)
	require.Error(t, err)
}
