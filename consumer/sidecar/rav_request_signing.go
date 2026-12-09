package sidecar

import (
	"fmt"
	"math/big"
	"time"

	"github.com/graphprotocol/substreams-data-service/horizon"
	providerv1 "github.com/graphprotocol/substreams-data-service/pb/graph/substreams/data_service/provider/v1"
	sidecarlib "github.com/graphprotocol/substreams-data-service/sidecar"
)

func (s *Sidecar) signRAVForRequest(session *sidecarlib.Session, req *providerv1.RAVRequest) (*horizon.SignedRAV, error) {
	if req == nil {
		return nil, fmt.Errorf("rav_request is required")
	}
	if req.Usage == nil {
		return nil, fmt.Errorf("rav_request.usage is required")
	}
	if req.Usage.Cost == nil {
		return nil, fmt.Errorf("rav_request.usage.cost is required")
	}

	// GetRAV, sign and SetRAV are not atomic: this relies on exactly one
	// payment-control goroutine signing for a session.
	record := session.GetRAV()
	if req.CurrentRav != nil {
		provided, err := sidecarlib.ProtoSignedRAVToHorizon(req.CurrentRav)
		if err != nil {
			return nil, fmt.Errorf("invalid rav_request.current_rav: %w", err)
		}
		if !sameSignedRAV(provided, record) {
			return nil, fmt.Errorf("rav_request.current_rav does not match the RAV this sidecar last signed")
		}
	}

	lastValue := big.NewInt(0)
	if record != nil {
		lastValue = record.Message.ValueAggregate
	}
	nextValue := new(big.Int).Add(lastValue, req.Usage.Cost.ToBigInt())

	signed, err := s.signRAV(
		session.CollectionID(),
		session.Payer,
		session.DataService,
		session.Receiver,
		uint64(time.Now().UnixNano()),
		nextValue,
		nil,
	)
	if err != nil {
		return nil, err
	}

	session.SetRAV(signed)
	return signed, nil
}

func sameSignedRAV(provided, record *horizon.SignedRAV) bool {
	if provided == nil || provided.Message == nil || record == nil || record.Message == nil {
		return false
	}

	return provided.Message.CollectionID == record.Message.CollectionID &&
		provided.Message.ValueAggregate.Cmp(record.Message.ValueAggregate) == 0 &&
		horizon.SignaturesEqual(provided.Signature, record.Signature)
}
