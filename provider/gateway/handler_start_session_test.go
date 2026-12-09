package gateway

import (
	"context"
	"math/big"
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

func TestStartSession_AllowsConcurrentSessionsForSamePayer(t *testing.T) {
	ctx := context.Background()
	payerKey, err := eth.NewPrivateKey("0x0000000000000000000000000000000000000000000000000000000000000046")
	require.NoError(t, err)
	payer := payerKey.PublicKey().Address()
	serviceProvider := eth.MustNewAddress("0x2222222222222222222222222222222222222222")
	dataService := eth.MustNewAddress("0x3333333333333333333333333333333333333333")
	collector := eth.MustNewAddress("0x4444444444444444444444444444444444444444")
	domain := horizon.NewDomain(1337, collector)

	repo := repository.NewInMemoryRepository()
	gateway, err := New(&Config{
		ListenAddr:        ":0",
		ServiceProvider:   serviceProvider,
		Domain:            domain,
		CollectorAddr:     collector,
		DataPlaneEndpoint: "https://data-plane.example",
		Repository:        repo,
		TransportConfig:   sidecar.ServerTransportConfig{Plaintext: true},
	}, zap.NewNop())
	require.NoError(t, err)

	start := func(timestampNs uint64) *connect.Response[providerv1.StartSessionResponse] {
		rav0, err := horizon.Sign(domain, &horizon.RAV{
			Payer:           payer,
			ServiceProvider: serviceProvider,
			DataService:     dataService,
			TimestampNs:     timestampNs,
			ValueAggregate:  big.NewInt(0),
		}, payerKey)
		require.NoError(t, err)

		resp, err := gateway.StartSession(ctx, connect.NewRequest(&providerv1.StartSessionRequest{
			EscrowAccount: &commonv1.EscrowAccount{
				Payer:       commonv1.AddressFromEth(payer),
				Receiver:    commonv1.AddressFromEth(serviceProvider),
				DataService: commonv1.AddressFromEth(dataService),
			},
			InitialRav: sidecar.HorizonSignedRAVToProto(rav0),
		}))
		require.NoError(t, err)
		require.NotNil(t, resp)
		require.True(t, resp.Msg.Accepted, resp.Msg.RejectionReason)
		require.NotEmpty(t, resp.Msg.SessionId)
		return resp
	}

	first := start(1)
	second := start(2)
	require.NotEqual(t, first.Msg.SessionId, second.Msg.SessionId, "expected each accepted start to create a distinct session")

	active := repository.SessionStatusActive
	sessions, err := repo.SessionList(ctx, repository.SessionFilter{
		Payer:  &payer,
		Status: &active,
	})
	require.NoError(t, err)
	require.Len(t, sessions, 2, "expected both same-payer sessions to remain active")

	for _, session := range sessions {
		require.Equal(t, repository.SessionStatusActive, session.Status)
		require.Nil(t, session.EndedAt)
		require.Equal(t, commonv1.EndReason_END_REASON_UNSPECIFIED, session.EndReason)
	}
}

func TestStartSession_DoesNotUseRAV0AsPaymentRAV(t *testing.T) {
	ctx := context.Background()
	payerKey, err := eth.NewPrivateKey("0x0000000000000000000000000000000000000000000000000000000000000045")
	require.NoError(t, err)
	payer := payerKey.PublicKey().Address()
	serviceProvider := eth.MustNewAddress("0x2222222222222222222222222222222222222222")
	dataService := eth.MustNewAddress("0x3333333333333333333333333333333333333333")
	collector := eth.MustNewAddress("0x4444444444444444444444444444444444444444")
	domain := horizon.NewDomain(1337, collector)

	repo := repository.NewInMemoryRepository()
	gateway, err := New(&Config{
		ListenAddr:        ":0",
		ServiceProvider:   serviceProvider,
		Domain:            domain,
		CollectorAddr:     collector,
		DataPlaneEndpoint: "https://data-plane.example",
		Repository:        repo,
		TransportConfig:   sidecar.ServerTransportConfig{Plaintext: true},
	}, zap.NewNop())
	require.NoError(t, err)

	rav0, err := horizon.Sign(domain, &horizon.RAV{
		Payer:           payer,
		ServiceProvider: serviceProvider,
		DataService:     dataService,
		TimestampNs:     1,
		ValueAggregate:  big.NewInt(0),
	}, payerKey)
	require.NoError(t, err)

	resp, err := gateway.StartSession(ctx, connect.NewRequest(&providerv1.StartSessionRequest{
		EscrowAccount: &commonv1.EscrowAccount{
			Payer:       commonv1.AddressFromEth(payer),
			Receiver:    commonv1.AddressFromEth(serviceProvider),
			DataService: commonv1.AddressFromEth(dataService),
		},
		InitialRav: sidecar.HorizonSignedRAVToProto(rav0),
	}))
	require.NoError(t, err)
	require.True(t, resp.Msg.Accepted, resp.Msg.RejectionReason)
	require.Nil(t, resp.Msg.UseRav)

	stored, err := repo.SessionGet(ctx, resp.Msg.SessionId)
	require.NoError(t, err)
	require.Nil(t, stored.CurrentRAV)
}

func TestStartSession_StoresAuthRAVDigest(t *testing.T) {
	ctx := context.Background()
	payerKey, err := eth.NewPrivateKey("0x0000000000000000000000000000000000000000000000000000000000000047")
	require.NoError(t, err)
	payer := payerKey.PublicKey().Address()
	serviceProvider := eth.MustNewAddress("0x2222222222222222222222222222222222222222")
	dataService := eth.MustNewAddress("0x3333333333333333333333333333333333333333")
	collector := eth.MustNewAddress("0x4444444444444444444444444444444444444444")
	domain := horizon.NewDomain(1337, collector)

	repo := repository.NewInMemoryRepository()
	gateway, err := New(&Config{
		ListenAddr:        ":0",
		ServiceProvider:   serviceProvider,
		Domain:            domain,
		CollectorAddr:     collector,
		DataPlaneEndpoint: "https://data-plane.example",
		Repository:        repo,
		TransportConfig:   sidecar.ServerTransportConfig{Plaintext: true},
	}, zap.NewNop())
	require.NoError(t, err)

	escrow := &commonv1.EscrowAccount{
		Payer:       commonv1.AddressFromEth(payer),
		Receiver:    commonv1.AddressFromEth(serviceProvider),
		DataService: commonv1.AddressFromEth(dataService),
	}

	rav0, err := horizon.Sign(domain, &horizon.RAV{
		Payer:           payer,
		ServiceProvider: serviceProvider,
		DataService:     dataService,
		TimestampNs:     1,
		ValueAggregate:  big.NewInt(0),
	}, payerKey)
	require.NoError(t, err)

	resp, err := gateway.StartSession(ctx, connect.NewRequest(&providerv1.StartSessionRequest{
		EscrowAccount: escrow,
		InitialRav:    sidecar.HorizonSignedRAVToProto(rav0),
	}))
	require.NoError(t, err)
	require.True(t, resp.Msg.Accepted, resp.Msg.RejectionReason)

	want, err := horizon.HashTypedData(domain, rav0.Message)
	require.NoError(t, err)
	stored, err := repo.SessionGet(ctx, resp.Msg.SessionId)
	require.NoError(t, err)
	require.Equal(t, want, stored.AuthRAVDigest)

	t.Run("rejects reused initial RAV", func(t *testing.T) {
		resp, err := gateway.StartSession(ctx, connect.NewRequest(&providerv1.StartSessionRequest{
			EscrowAccount: escrow,
			InitialRav:    sidecar.HorizonSignedRAVToProto(rav0),
		}))
		require.NoError(t, err)
		require.False(t, resp.Msg.Accepted)
		require.Contains(t, resp.Msg.RejectionReason, "initial RAV already used by another session")
	})

	t.Run("rejects start without initial RAV", func(t *testing.T) {
		resp, err := gateway.StartSession(ctx, connect.NewRequest(&providerv1.StartSessionRequest{EscrowAccount: escrow}))
		require.NoError(t, err)
		require.False(t, resp.Msg.Accepted)
		require.Contains(t, resp.Msg.RejectionReason, "initial RAV is required")
	})

	startWith := func(t *testing.T, rav *horizon.RAV) *providerv1.StartSessionResponse {
		signed, err := horizon.Sign(domain, rav, payerKey)
		require.NoError(t, err)
		resp, err := gateway.StartSession(ctx, connect.NewRequest(&providerv1.StartSessionRequest{
			EscrowAccount: escrow,
			InitialRav:    sidecar.HorizonSignedRAVToProto(signed),
		}))
		require.NoError(t, err)
		return resp.Msg
	}

	t.Run("rejects initial RAV with non-zero value", func(t *testing.T) {
		resp := startWith(t, &horizon.RAV{
			Payer:           payer,
			ServiceProvider: serviceProvider,
			DataService:     dataService,
			TimestampNs:     2,
			ValueAggregate:  big.NewInt(1),
		})
		require.False(t, resp.Accepted)
		require.Contains(t, resp.RejectionReason, "initial RAV value must be 0")
	})

	t.Run("rejects initial RAV with non-zero collection ID", func(t *testing.T) {
		resp := startWith(t, &horizon.RAV{
			CollectionID:    horizon.CollectionID{1},
			Payer:           payer,
			ServiceProvider: serviceProvider,
			DataService:     dataService,
			TimestampNs:     3,
			ValueAggregate:  big.NewInt(0),
		})
		require.False(t, resp.Accepted)
		require.Contains(t, resp.RejectionReason, "initial RAV collection ID must be zero")
	})
}
