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

	got, matches, err := ds.QueryFeeCollectedFromLogs(logs, testDataService, testProvider)
	require.NoError(t, err)
	require.Equal(t, 1, matches)
	require.Equal(t, 0, tokens.Cmp(got))
}

func TestQueryFeeCollectedFromLogs_IgnoresOtherAddress(t *testing.T) {
	ds := MustNewDataService()
	other := common.HexToAddress("0x4444444444444444444444444444444444444444")
	logs := []*types.Log{servicePaymentCollectedLog(t, ds, other, testProvider, PaymentTypeQueryFee, big.NewInt(5))}

	got, matches, err := ds.QueryFeeCollectedFromLogs(logs, testDataService, testProvider)
	require.NoError(t, err)
	require.Nil(t, got)
	require.Equal(t, 0, matches)
}

func TestQueryFeeCollectedFromLogs_IgnoresOtherProvider(t *testing.T) {
	ds := MustNewDataService()
	other := common.HexToAddress("0x5555555555555555555555555555555555555555")
	logs := []*types.Log{servicePaymentCollectedLog(t, ds, testDataService, other, PaymentTypeQueryFee, big.NewInt(5))}

	got, matches, err := ds.QueryFeeCollectedFromLogs(logs, testDataService, testProvider)
	require.NoError(t, err)
	require.Nil(t, got)
	require.Equal(t, 0, matches)
}

func TestQueryFeeCollectedFromLogs_IgnoresOtherFeeType(t *testing.T) {
	ds := MustNewDataService()
	logs := []*types.Log{servicePaymentCollectedLog(t, ds, testDataService, testProvider, 1, big.NewInt(5))}

	got, matches, err := ds.QueryFeeCollectedFromLogs(logs, testDataService, testProvider)
	require.NoError(t, err)
	require.Nil(t, got)
	require.Equal(t, 0, matches)
}

func TestQueryFeeCollectedFromLogs_IgnoresOtherEvents(t *testing.T) {
	ds := MustNewDataService()
	log := servicePaymentCollectedLog(t, ds, testDataService, testProvider, PaymentTypeQueryFee, big.NewInt(5))
	log.Topics[0] = common.HexToHash("0x01")
	short := &types.Log{Address: testDataService, Topics: []common.Hash{ds.abi.Events["ServicePaymentCollected"].ID}}

	got, matches, err := ds.QueryFeeCollectedFromLogs([]*types.Log{log, short}, testDataService, testProvider)
	require.NoError(t, err)
	require.Nil(t, got)
	require.Equal(t, 0, matches)
}

func TestQueryFeeCollectedFromLogs_MultipleMatches(t *testing.T) {
	ds := MustNewDataService()
	logs := []*types.Log{
		servicePaymentCollectedLog(t, ds, testDataService, testProvider, PaymentTypeQueryFee, big.NewInt(5)),
		servicePaymentCollectedLog(t, ds, testDataService, testProvider, PaymentTypeQueryFee, big.NewInt(7)),
	}

	got, matches, err := ds.QueryFeeCollectedFromLogs(logs, testDataService, testProvider)
	require.NoError(t, err)
	require.Equal(t, 2, matches)
	require.Equal(t, int64(5), got.Int64())
}

func TestQueryFeeCollectedFromLogs_DecodeError(t *testing.T) {
	ds := MustNewDataService()
	log := servicePaymentCollectedLog(t, ds, testDataService, testProvider, PaymentTypeQueryFee, big.NewInt(5))
	log.Data = log.Data[:10]

	_, _, err := ds.QueryFeeCollectedFromLogs([]*types.Log{log}, testDataService, testProvider)
	require.Error(t, err)
}
