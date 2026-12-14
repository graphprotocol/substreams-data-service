package sidecar

import (
	"fmt"
	"math/big"
	"time"

	"github.com/graphprotocol/substreams-data-service/horizon"
	providerv1 "github.com/graphprotocol/substreams-data-service/pb/graph/substreams/data_service/provider/v1"
	sidecarlib "github.com/graphprotocol/substreams-data-service/sidecar"
)

// signRAVForRequest is not atomic: validation reads the last signed RAV and
// SetRAV stores the new one, so this relies on exactly one payment-control
// goroutine signing for a session.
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

	baseValue := big.NewInt(0)
	if req.CurrentRav != nil {
		provided, err := sidecarlib.ProtoSignedRAVToHorizon(req.CurrentRav)
		if err != nil {
			return nil, fmt.Errorf("invalid rav_request.current_rav: %w", err)
		}
		if err := s.validateProvidedBase(session, provided); err != nil {
			return nil, err
		}
		baseValue = provided.Message.ValueAggregate
	}
	nextValue := new(big.Int).Add(baseValue, req.Usage.Cost.ToBigInt())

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

// validateProvidedBase accepts any RAV this sidecar signed for the session, up
// to its last signed value: the provider may only know an older one when a
// newer signed RAV never reached it.
func (s *Sidecar) validateProvidedBase(session *sidecarlib.Session, provided *horizon.SignedRAV) error {
	record := session.GetRAV()
	if record == nil {
		return fmt.Errorf("rav_request.current_rav is set but this sidecar has not signed any RAV for the session")
	}

	signer, err := provided.RecoverSigner(s.domain)
	if err != nil {
		return fmt.Errorf("recovering rav_request.current_rav signer: %w", err)
	}
	if !sidecarlib.AddressesEqual(signer, s.signerKey.PublicKey().Address()) {
		return fmt.Errorf("rav_request.current_rav is not signed by this sidecar (signer %s)", signer.Pretty())
	}

	msg := provided.Message
	if msg.CollectionID != session.CollectionID() {
		return fmt.Errorf("rav_request.current_rav collection id does not match the session")
	}
	if !sidecarlib.AddressesEqual(msg.Payer, session.Payer) {
		return fmt.Errorf("rav_request.current_rav payer does not match the session")
	}
	if !sidecarlib.AddressesEqual(msg.ServiceProvider, session.Receiver) {
		return fmt.Errorf("rav_request.current_rav service provider does not match the session")
	}
	if !sidecarlib.AddressesEqual(msg.DataService, session.DataService) {
		return fmt.Errorf("rav_request.current_rav data service does not match the session")
	}
	if msg.ValueAggregate.Cmp(record.Message.ValueAggregate) > 0 {
		return fmt.Errorf("rav_request.current_rav value %s exceeds the last value this sidecar signed (%s)", msg.ValueAggregate, record.Message.ValueAggregate)
	}

	return nil
}
