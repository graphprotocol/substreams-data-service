package gateway

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/graphprotocol/substreams-data-service/horizon"
	commonv1 "github.com/graphprotocol/substreams-data-service/pb/graph/substreams/data_service/common/v1"
	providerv1 "github.com/graphprotocol/substreams-data-service/pb/graph/substreams/data_service/provider/v1"
	"github.com/graphprotocol/substreams-data-service/provider/repository"
	"github.com/graphprotocol/substreams-data-service/sidecar"
	"github.com/streamingfast/eth-go"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

var (
	networkTestPayer           = eth.MustNewAddress("0x1111111111111111111111111111111111111111")
	networkTestServiceProvider = eth.MustNewAddress("0x2222222222222222222222222222222222222222")
	networkTestDataService     = eth.MustNewAddress("0x3333333333333333333333333333333333333333")
	networkTestCollector       = eth.MustNewAddress("0x4444444444444444444444444444444444444444")
)

func newNetworkTestGateway(t *testing.T, network string) (*Gateway, error) {
	t.Helper()
	return New(&Config{
		ListenAddr:        ":0",
		ServiceProvider:   networkTestServiceProvider,
		Domain:            horizon.NewDomain(1337, networkTestCollector),
		CollectorAddr:     networkTestCollector,
		DataPlaneEndpoint: "https://data-plane.example",
		Network:           network,
		Repository:        repository.NewInMemoryRepository(),
		TransportConfig:   sidecar.ServerTransportConfig{Plaintext: true},
	}, zap.NewNop())
}

func networkTestRequest(network string) *connect.Request[providerv1.StartSessionRequest] {
	return connect.NewRequest(&providerv1.StartSessionRequest{
		EscrowAccount: &commonv1.EscrowAccount{
			Payer:       commonv1.AddressFromEth(networkTestPayer),
			Receiver:    commonv1.AddressFromEth(networkTestServiceProvider),
			DataService: commonv1.AddressFromEth(networkTestDataService),
		},
		Network: network,
	})
}

func TestNew_RequiresNetwork(t *testing.T) {
	for _, network := range []string{"", "   "} {
		_, err := newNetworkTestGateway(t, network)
		require.Error(t, err)
		require.Contains(t, err.Error(), "network")
	}
}

func TestStartSession_RejectsEmptyNetwork(t *testing.T) {
	gw, err := newNetworkTestGateway(t, "mainnet")
	require.NoError(t, err)

	for _, network := range []string{"", "   "} {
		_, err := gw.StartSession(context.Background(), networkTestRequest(network))
		require.Error(t, err)
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
		require.Contains(t, err.Error(), "<network> is required")
	}
}

func TestStartSession_RejectsMismatchedNetwork(t *testing.T) {
	gw, err := newNetworkTestGateway(t, "mainnet")
	require.NoError(t, err)

	resp, err := gw.StartSession(context.Background(), networkTestRequest("base"))
	require.NoError(t, err)
	require.False(t, resp.Msg.Accepted)
	require.Contains(t, resp.Msg.RejectionReason, "base")
	require.Contains(t, resp.Msg.RejectionReason, "mainnet")
}

func TestStartSession_AcceptsAliasOfConfiguredNetwork(t *testing.T) {
	gw, err := newNetworkTestGateway(t, "ethereum")
	require.NoError(t, err)

	resp, err := gw.StartSession(context.Background(), networkTestRequest("eth-mainnet"))
	require.NoError(t, err)
	require.True(t, resp.Msg.Accepted, resp.Msg.RejectionReason)
}
