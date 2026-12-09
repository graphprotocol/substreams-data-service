package integration

import (
	"context"
	"fmt"
	"io"
	"math/big"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	sds "github.com/graphprotocol/substreams-data-service"
	consumersidecar "github.com/graphprotocol/substreams-data-service/consumer/sidecar"
	"github.com/graphprotocol/substreams-data-service/horizon"
	"github.com/graphprotocol/substreams-data-service/horizon/devenv"
	authv1 "github.com/graphprotocol/substreams-data-service/pb/graph/substreams/data_service/sds/auth/v1"
	providerauth "github.com/graphprotocol/substreams-data-service/provider/auth"
	providergateway "github.com/graphprotocol/substreams-data-service/provider/gateway"
	"github.com/graphprotocol/substreams-data-service/provider/repository"
	providerusage "github.com/graphprotocol/substreams-data-service/provider/usage"
	sidecarlib "github.com/graphprotocol/substreams-data-service/sidecar"
	pbsubstreamsrpcv2 "github.com/streamingfast/substreams/pb/sf/substreams/rpc/v2"
	pbsubstreamsrpcv3 "github.com/streamingfast/substreams/pb/sf/substreams/rpc/v3"
	pbsubstreams "github.com/streamingfast/substreams/pb/sf/substreams/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

// TestMultipleSessions_RAVsCollectedPerSession runs two concurrent sessions of
// one payer through the real consumer sidecar and provider gateway, then
// collects both sessions' RAVs on-chain.
func TestMultipleSessions_RAVsCollectedPerSession(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in short mode")
	}

	ctx := context.Background()
	env := devenv.Get()
	require.NotNil(t, env, "devenv not started")

	setup, err := env.SetupTestWithSigner(nil)
	require.NoError(t, err)

	providerAddr := reserveLocalAddress(t)
	sidecarAddr := reserveLocalAddress(t)

	var usageService *providerusage.UsageService
	repo := repository.NewInMemoryRepository()

	// Wired like the provider: the data-plane auth service shares the gateway's repository.
	authService := providerauth.NewAuthService(env.ServiceProvider.Address, env.Domain(), sidecarlib.NewCollectorQuerier(env.RPCURL, env.Collector.Address), repo)
	validateAuth := func(sessionID, ravHeader string) error {
		_, err := authService.ValidateAuth(ctx, connect.NewRequest(&authv1.ValidateAuthRequest{
			UntrustedHeaders: map[string]*authv1.HeaderValues{
				sds.HeaderSessionID: {Values: []string{sessionID}},
				sds.HeaderRAV:       {Values: []string{ravHeader}},
			},
		}))
		return err
	}

	var blocksMu sync.Mutex
	blocksBySession := make(map[string]int64, 2)
	ravHeaderBySession := make(map[string]string, 2)
	var paidCount atomic.Int32
	allPaid := make(chan struct{})

	// Each upstream stream bills StopBlockNum blocks, waits for its session to
	// accept a RAV for them, then stays open until the other session has too.
	// It runs off the test goroutine, so it uses assert and returns errors.
	upstreamEndpoint, _, shutdownUpstream := startFakeSubstreamsV3Server(t, func(req *pbsubstreamsrpcv3.Request, stream grpc.ServerStreamingServer[pbsubstreamsrpcv2.Response]) error {
		md, _ := metadata.FromIncomingContext(stream.Context())
		sessionIDs := md.Get(sds.HeaderSessionID)
		if !assert.Len(t, sessionIDs, 1) {
			return fmt.Errorf("expected one %s header", sds.HeaderSessionID)
		}
		sessionID := sessionIDs[0]
		blocks := int64(req.StopBlockNum)

		ravHeaders := md.Get(sds.HeaderRAV)
		if !assert.Len(t, ravHeaders, 1) {
			return fmt.Errorf("expected one %s header", sds.HeaderRAV)
		}
		if err := validateAuth(sessionID, ravHeaders[0]); !assert.NoError(t, err, "auth must accept session %s with its own RAV header", sessionID) {
			return err
		}

		blocksMu.Lock()
		blocksBySession[sessionID] = blocks
		ravHeaderBySession[sessionID] = ravHeaders[0]
		blocksMu.Unlock()

		if err := stream.Send(testBlockResponseAt(req.StopBlockNum-1, []byte(sessionID))); !assert.NoError(t, err) {
			return err
		}
		if err := <-reportMeteredUsageAsync(stream.Context(), usageService, env.Payer.Address, env.ServiceProvider.Address, sessionID, blocks, 0, 1, 0); !assert.NoError(t, err) {
			return err
		}
		paid := assert.Eventually(t, func() bool {
			session, err := repo.SessionGet(ctx, sessionID)
			return err == nil && session.CurrentRAV != nil && session.CurrentRAV.Message.ValueAggregate.Cmp(big.NewInt(blocks)) == 0
		}, 15*time.Second, 50*time.Millisecond, "expected session %s to accept a RAV for %d blocks", sessionID, blocks)
		if !paid {
			return fmt.Errorf("session %s did not accept a RAV for %d blocks", sessionID, blocks)
		}

		if paidCount.Add(1) == 2 {
			close(allPaid)
		}
		select {
		case <-allPaid:
			return nil
		case <-stream.Context().Done():
			return stream.Context().Err()
		case <-time.After(20 * time.Second):
			assert.Fail(t, "timed out waiting for the other session to accept a RAV")
			return fmt.Errorf("timed out waiting for the other session to accept a RAV")
		}
	})
	defer shutdownUpstream()

	providerGateway, err := providergateway.New(&providergateway.Config{
		ListenAddr:          providerAddr,
		ServiceProvider:     env.ServiceProvider.Address,
		Domain:              env.Domain(),
		CollectorAddr:       env.Collector.Address,
		EscrowAddr:          env.Escrow.Address,
		RPCEndpoint:         env.RPCURL,
		DataPlaneEndpoint:   upstreamEndpoint,
		PricingConfig:       deterministicPricingConfig(),
		RAVRequestThreshold: deterministicPricingConfig().PricePerBlock,
		TransportConfig:     sidecarlib.ServerTransportConfig{Plaintext: true},
		Repository:          repo,
	}, zlog.Named("provider"))
	require.NoError(t, err)
	usageService = providerusage.NewUsageService(repo, deterministicRepositoryPricingConfig(), providerGateway)
	go providerGateway.Run()
	defer providerGateway.Shutdown(nil)
	time.Sleep(100 * time.Millisecond)

	receiver := env.ServiceProvider.Address
	consumerSidecar := consumersidecar.New(&consumersidecar.Config{
		ListenAddr: sidecarAddr,
		SignerKey:  setup.SignerKey,
		Domain:     env.Domain(),
		IngressConfig: &consumersidecar.IngressConfig{
			Payer:                        env.Payer.Address,
			Receiver:                     &receiver,
			DataService:                  env.DataService.Address,
			ProviderControlPlaneEndpoint: httpEndpoint(providerAddr),
		},
		TransportConfig: sidecarlib.ServerTransportConfig{Plaintext: true},
	}, zlog.Named("consumer"))
	go consumerSidecar.Run()
	defer consumerSidecar.Shutdown(nil)

	require.NoError(t, waitForSidecarHealth(ctx, httpEndpoint(sidecarAddr)+"/healthz", 10*time.Second))

	conn, closeConn := dialSubstreamsGRPC(t, httpEndpoint(sidecarAddr))
	defer closeConn()

	// Bounds the waits on errs below if a stream stalls.
	streamCtx, cancelStreams := context.WithTimeout(ctx, time.Minute)
	defer cancelStreams()

	runStream := func(stopBlock uint64) error {
		stream, err := pbsubstreamsrpcv3.NewStreamClient(conn).Blocks(streamCtx, &pbsubstreamsrpcv3.Request{
			StartBlockNum: 0,
			StopBlockNum:  stopBlock,
			OutputModule:  "map_clocks",
			Package:       &pbsubstreams.Package{Network: "mainnet"},
		})
		if err != nil {
			return err
		}
		if _, err := stream.Recv(); err != nil {
			return err
		}
		if _, err := stream.Recv(); err != io.EOF {
			return err
		}
		return nil
	}

	errs := make(chan error, 2)
	for _, stopBlock := range []uint64{2, 3} {
		go func() { errs <- runStream(stopBlock) }()
	}
	require.NoError(t, <-errs)
	require.NoError(t, <-errs)

	sessions, err := repo.SessionList(ctx, repository.SessionFilter{})
	require.NoError(t, err)
	require.Len(t, sessions, 2)

	blocksMu.Lock()
	defer blocksMu.Unlock()
	collectionIDs := make([]horizon.CollectionID, 0, 2)
	for _, session := range sessions {
		rav := session.CurrentRAV
		require.NotNil(t, rav)
		require.Equal(t, 0, rav.Message.ValueAggregate.Cmp(big.NewInt(blocksBySession[session.ID])))

		want, err := horizon.CollectionIDFromSessionID(session.ID)
		require.NoError(t, err)
		require.Equal(t, want, rav.Message.CollectionID)
		require.NotEqual(t, horizon.CollectionID{}, rav.Message.CollectionID)
		collectionIDs = append(collectionIDs, rav.Message.CollectionID)
	}
	require.NotEqual(t, collectionIDs[0], collectionIDs[1])

	// A session's RAV header must not authenticate the other session.
	idA, idB := sessions[0].ID, sessions[1].ID
	require.ErrorContains(t, validateAuth(idA, ravHeaderBySession[idB]), "RAV does not match session credential")
	require.ErrorContains(t, validateAuth(idB, ravHeaderBySession[idA]), "RAV does not match session credential")

	for _, session := range sessions {
		rav := session.CurrentRAV
		collected, err := callDataServiceCollect(env, rav, uint64(100000))
		require.NoError(t, err)
		require.Equal(t, rav.Message.ValueAggregate.Uint64(), collected)

		total, err := callTokensCollected(env, env.DataService.Address, rav.Message.CollectionID, env.ServiceProvider.Address, env.Payer.Address)
		require.NoError(t, err)
		require.Equal(t, rav.Message.ValueAggregate.Uint64(), total)
	}
}
