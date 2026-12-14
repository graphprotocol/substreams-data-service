package sidecar

import (
	"math/big"
	"testing"

	"github.com/graphprotocol/substreams-data-service/horizon"
	"github.com/graphprotocol/substreams-data-service/internal/session"
	commonv1 "github.com/graphprotocol/substreams-data-service/pb/graph/substreams/data_service/common/v1"
	providerv1 "github.com/graphprotocol/substreams-data-service/pb/graph/substreams/data_service/provider/v1"
	sidecarlib "github.com/graphprotocol/substreams-data-service/sidecar"
	"github.com/streamingfast/eth-go"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func newSigningTestSidecar(t *testing.T) *Sidecar {
	t.Helper()

	key, err := eth.NewRandomPrivateKey()
	require.NoError(t, err)

	return New(&Config{
		SignerKey: key,
		Domain:    horizon.NewDomain(1337, eth.MustNewAddress("0x0000000000000000000000000000000000000001")),
	}, zap.NewNop())
}

func newSigningTestSession(t *testing.T) *sidecarlib.Session {
	t.Helper()

	sess := sidecarlib.NewSession(
		eth.MustNewAddress("0x00000000000000000000000000000000000000a1"),
		eth.MustNewAddress("0x00000000000000000000000000000000000000b2"),
		eth.MustNewAddress("0x00000000000000000000000000000000000000c3"),
	)
	collectionID, err := horizon.CollectionIDFromSessionID(sess.ID)
	require.NoError(t, err)
	sess.SetCredential(collectionID, nil)
	return sess
}

func ravRequest(current *horizon.SignedRAV, cost int64) *providerv1.RAVRequest {
	return &providerv1.RAVRequest{
		CurrentRav: sidecarlib.HorizonSignedRAVToProto(current),
		Usage:      &commonv1.Usage{Cost: commonv1.GRTFromBigInt(big.NewInt(cost))},
	}
}

func TestSignRAVForRequest_FirstRequestSignsUnderSessionCollectionID(t *testing.T) {
	s := newSigningTestSidecar(t)
	sess := newSigningTestSession(t)

	signed, err := s.signRAVForRequest(sess, ravRequest(nil, 5))
	require.NoError(t, err)

	require.Equal(t, sess.CollectionID(), signed.Message.CollectionID)
	require.Equal(t, int64(5), signed.Message.ValueAggregate.Int64())
	require.Same(t, signed, sess.CurrentRAV)
}

func TestSignRAVForRequest_BuildsOnOwnRecord(t *testing.T) {
	s := newSigningTestSidecar(t)
	sess := newSigningTestSession(t)

	first, err := s.signRAVForRequest(sess, ravRequest(nil, 5))
	require.NoError(t, err)

	second, err := s.signRAVForRequest(sess, ravRequest(first, 3))
	require.NoError(t, err)

	require.Equal(t, int64(8), second.Message.ValueAggregate.Int64())
	require.Equal(t, sess.CollectionID(), second.Message.CollectionID)
	require.Same(t, second, sess.CurrentRAV)
}

func TestSignRAVForRequest_RefusesForgedCurrentRAV(t *testing.T) {
	s := newSigningTestSidecar(t)
	sess := newSigningTestSession(t)

	record, err := s.signRAVForRequest(sess, ravRequest(nil, 5))
	require.NoError(t, err)

	otherCollection, err := horizon.CollectionIDFromSessionID(session.GenerateID())
	require.NoError(t, err)
	otherID, err := s.signRAV(otherCollection, sess.Payer, sess.DataService, sess.Receiver, 1, big.NewInt(5), nil)
	require.NoError(t, err)
	rav0, err := s.signRAV(horizon.CollectionID{}, sess.Payer, sess.DataService, sess.Receiver, 1, big.NewInt(0), nil)
	require.NoError(t, err)

	unsigned := sidecarlib.HorizonSignedRAVToProto(record)
	unsigned.Rav.ValueAggregate = commonv1.GRTFromBigInt(big.NewInt(1000))
	unsigned.Signature = nil

	cases := map[string]*providerv1.RAVRequest{
		"unsigned high value":     {CurrentRav: unsigned, Usage: ravRequest(nil, 1).Usage},
		"different collection id": ravRequest(otherID, 1),
		"zero collection id RAV0": ravRequest(rav0, 1),
	}
	for name, req := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := s.signRAVForRequest(sess, req)
			require.Error(t, err)
			require.Same(t, record, sess.CurrentRAV)
		})
	}
}

func TestSignRAVForRequest_NoLocalRecordRefusesProviderBase(t *testing.T) {
	s := newSigningTestSidecar(t)
	sess := newSigningTestSession(t)

	providerBase, err := s.signRAV(sess.CollectionID(), sess.Payer, sess.DataService, sess.Receiver, 1, big.NewInt(7), nil)
	require.NoError(t, err)

	_, err = s.signRAVForRequest(sess, ravRequest(providerBase, 1))
	require.ErrorContains(t, err, "has not signed any RAV")
	require.Nil(t, sess.CurrentRAV)
}

func TestSignRAVForRequest_AcceptsOlderOwnRAVAsBase(t *testing.T) {
	s := newSigningTestSidecar(t)
	sess := newSigningTestSession(t)

	a, err := s.signRAVForRequest(sess, ravRequest(nil, 5))
	require.NoError(t, err)
	_, err = s.signRAVForRequest(sess, ravRequest(a, 3))
	require.NoError(t, err)

	next, err := s.signRAVForRequest(sess, ravRequest(a, 4))
	require.NoError(t, err)

	require.Equal(t, int64(9), next.Message.ValueAggregate.Int64())
	require.Equal(t, sess.CollectionID(), next.Message.CollectionID)
	require.Same(t, next, sess.CurrentRAV)
}

func TestSignRAVForRequest_NilCurrentRAVStartsFromZero(t *testing.T) {
	s := newSigningTestSidecar(t)
	sess := newSigningTestSession(t)

	_, err := s.signRAVForRequest(sess, ravRequest(nil, 5))
	require.NoError(t, err)

	next, err := s.signRAVForRequest(sess, ravRequest(nil, 2))
	require.NoError(t, err)

	require.Equal(t, int64(2), next.Message.ValueAggregate.Int64())
	require.Same(t, next, sess.CurrentRAV)
}

func TestSignRAVForRequest_RefusesCurrentRAVSignedByOtherKey(t *testing.T) {
	s := newSigningTestSidecar(t)
	other := newSigningTestSidecar(t)
	sess := newSigningTestSession(t)

	record, err := s.signRAVForRequest(sess, ravRequest(nil, 5))
	require.NoError(t, err)
	foreign, err := other.signRAV(sess.CollectionID(), sess.Payer, sess.DataService, sess.Receiver, 1, big.NewInt(5), nil)
	require.NoError(t, err)

	_, err = s.signRAVForRequest(sess, ravRequest(foreign, 1))
	require.ErrorContains(t, err, "not signed by this sidecar")
	require.Same(t, record, sess.CurrentRAV)
}

func TestSignRAVForRequest_RefusesCurrentRAVForOtherCollectionID(t *testing.T) {
	s := newSigningTestSidecar(t)
	sess := newSigningTestSession(t)

	record, err := s.signRAVForRequest(sess, ravRequest(nil, 5))
	require.NoError(t, err)
	otherCollection, err := horizon.CollectionIDFromSessionID(session.GenerateID())
	require.NoError(t, err)
	otherID, err := s.signRAV(otherCollection, sess.Payer, sess.DataService, sess.Receiver, 1, big.NewInt(5), nil)
	require.NoError(t, err)

	_, err = s.signRAVForRequest(sess, ravRequest(otherID, 1))
	require.ErrorContains(t, err, "collection id")
	require.Same(t, record, sess.CurrentRAV)
}

func TestSignRAVForRequest_RefusesCurrentRAVForOtherParties(t *testing.T) {
	s := newSigningTestSidecar(t)
	sess := newSigningTestSession(t)

	record, err := s.signRAVForRequest(sess, ravRequest(nil, 5))
	require.NoError(t, err)
	other := eth.MustNewAddress("0x00000000000000000000000000000000000000ff")

	cases := map[string]struct {
		payer, dataService, serviceProvider eth.Address
		want                                string
	}{
		"payer":            {other, sess.DataService, sess.Receiver, "payer"},
		"data service":     {sess.Payer, other, sess.Receiver, "data service"},
		"service provider": {sess.Payer, sess.DataService, other, "service provider"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			base, err := s.signRAV(sess.CollectionID(), c.payer, c.dataService, c.serviceProvider, 1, big.NewInt(5), nil)
			require.NoError(t, err)

			_, err = s.signRAVForRequest(sess, ravRequest(base, 1))
			require.ErrorContains(t, err, c.want)
			require.Same(t, record, sess.CurrentRAV)
		})
	}
}

func TestSignRAVForRequest_RefusesCurrentRAVAboveLastSigned(t *testing.T) {
	s := newSigningTestSidecar(t)
	sess := newSigningTestSession(t)

	record, err := s.signRAVForRequest(sess, ravRequest(nil, 5))
	require.NoError(t, err)
	higher, err := s.signRAV(sess.CollectionID(), sess.Payer, sess.DataService, sess.Receiver, 1, big.NewInt(6), nil)
	require.NoError(t, err)

	_, err = s.signRAVForRequest(sess, ravRequest(higher, 1))
	require.ErrorContains(t, err, "exceeds")
	require.Same(t, record, sess.CurrentRAV)
}
