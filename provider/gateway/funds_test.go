package gateway

import (
	"context"
	"errors"
	"math/big"
	"testing"

	"github.com/graphprotocol/substreams-data-service/horizon"
	"github.com/graphprotocol/substreams-data-service/provider/repository"
	"github.com/streamingfast/eth-go"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

type fakeEscrowQuerier struct {
	balance *big.Int
}

func (q fakeEscrowQuerier) GetBalance(context.Context, eth.Address, eth.Address, eth.Address) (*big.Int, error) {
	return q.balance, nil
}

type payerOutstandingErrorRepo struct {
	repository.GlobalRepository
	err   error
	calls int
}

func (r *payerOutstandingErrorRepo) PayerOutstanding(context.Context, eth.Address, eth.Address, eth.Address, string) (*big.Int, error) {
	r.calls++
	return nil, r.err
}

var (
	fundsTestProvider    = eth.MustNewAddress("0x2222222222222222222222222222222222222222")
	fundsTestDataService = eth.MustNewAddress("0x3333333333333333333333333333333333333333")
	fundsTestPayer       = eth.MustNewAddress("0x1111111111111111111111111111111111111111")
	fundsTestOtherPayer  = eth.MustNewAddress("0x5555555555555555555555555555555555555555")
)

func newFundsTestSession(t *testing.T, repo repository.GlobalRepository, id string, payer eth.Address, rav, delta int64) *repository.Session {
	t.Helper()

	session := repository.NewSession(id, payer, fundsTestProvider, fundsTestDataService, repository.PricingConfig{})
	session.CurrentRAV = &horizon.SignedRAV{
		Message: &horizon.RAV{
			CollectionID:    mustCollectionID(t, id),
			Payer:           payer,
			ServiceProvider: fundsTestProvider,
			DataService:     fundsTestDataService,
			ValueAggregate:  big.NewInt(rav),
		},
	}
	session.TotalCost = big.NewInt(rav + delta)
	session.BaselineCost = big.NewInt(rav)
	require.NoError(t, repo.SessionCreate(context.Background(), session))
	return session
}

func newFundsTestGateway(repo repository.GlobalRepository, escrow *big.Int) *Gateway {
	g := &Gateway{
		logger:          zap.NewNop(),
		serviceProvider: fundsTestProvider,
		repo:            repo,
		runtime:         newRuntimeManager(),
	}
	if escrow != nil {
		g.escrowQuerier = fakeEscrowQuerier{balance: escrow}
	}
	return g
}

func TestAssessSessionFunds_CountsOtherSessionsOfPayer(t *testing.T) {
	repo := repository.NewInMemoryRepository()
	assessed := newFundsTestSession(t, repo, "s1", fundsTestPayer, 3, 1)
	newFundsTestSession(t, repo, "s2", fundsTestPayer, 4, 0)

	ok := newFundsTestGateway(repo, big.NewInt(10)).assessSessionFunds(context.Background(), assessed)
	require.Equal(t, fundsStatusOK, ok.status)
	require.Equal(t, "7", ok.currentOutstanding.String())
	require.Equal(t, "8", ok.projectedOutstanding.String())

	low := newFundsTestGateway(repo, big.NewInt(7)).assessSessionFunds(context.Background(), assessed)
	require.True(t, low.insufficient())
	require.Equal(t, "1", low.minimumNeeded.String())

	resp := needMoreFundsResponse(assessed, low)
	need := resp.GetNeedMoreFunds()
	require.Equal(t, "8", need.GetTotalOutstanding().ToBigInt().String())
	require.Equal(t, "1", need.GetMinimumNeeded().ToBigInt().String())
	require.Len(t, need.GetOutstandingRavs(), 1)
	require.Equal(t, "3", need.GetOutstandingRavs()[0].GetRav().GetValueAggregate().ToBigInt().String())
}

func TestAssessSessionFunds_IgnoresOtherPayers(t *testing.T) {
	repo := repository.NewInMemoryRepository()
	assessed := newFundsTestSession(t, repo, "s1", fundsTestPayer, 3, 0)
	newFundsTestSession(t, repo, "s2", fundsTestOtherPayer, 100, 0)

	a := newFundsTestGateway(repo, big.NewInt(5)).assessSessionFunds(context.Background(), assessed)
	require.Equal(t, fundsStatusOK, a.status)
	require.Equal(t, "3", a.projectedOutstanding.String())
}

func TestAssessSessionFunds_PayerOutstandingErrorIsUnknown(t *testing.T) {
	repo := &payerOutstandingErrorRepo{GlobalRepository: repository.NewInMemoryRepository(), err: errors.New("boom")}
	assessed := newFundsTestSession(t, repo, "s1", fundsTestPayer, 3, 1)

	a := newFundsTestGateway(repo, big.NewInt(1)).assessSessionFunds(context.Background(), assessed)
	require.True(t, a.unknown())
	require.False(t, a.insufficient())
	require.ErrorContains(t, a.checkErr, "querying payer outstanding")
	require.ErrorContains(t, a.checkErr, "boom")

	applyFundsAssessmentMetadata(assessed, a)
	require.Equal(t, fundsStatusUnknown, assessed.Metadata[fundsStatusKey])
	require.NotContains(t, assessed.Metadata, fundsCurrentOutstandingWeiKey)
	require.NotContains(t, assessed.Metadata, fundsProjectedOutstandingWeiKey)
	require.Contains(t, assessed.Metadata, fundsCheckErrorKey)
}

func TestAssessSessionFunds_NilEscrowBalanceIsUnknown(t *testing.T) {
	repo := &payerOutstandingErrorRepo{GlobalRepository: repository.NewInMemoryRepository(), err: errors.New("boom")}
	assessed := newFundsTestSession(t, repo, "s1", fundsTestPayer, 3, 1)

	a := newFundsTestGateway(repo, nil).assessSessionFunds(context.Background(), assessed)
	require.True(t, a.unknown())
	require.NoError(t, a.checkErr)
	require.Zero(t, repo.calls, "repository must not be queried when escrow balance is unknown")
}
