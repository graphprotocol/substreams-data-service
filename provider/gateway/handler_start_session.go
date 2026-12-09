package gateway

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	"github.com/graphprotocol/substreams-data-service/horizon"
	"github.com/graphprotocol/substreams-data-service/internal/session"
	commonv1 "github.com/graphprotocol/substreams-data-service/pb/graph/substreams/data_service/common/v1"
	providerv1 "github.com/graphprotocol/substreams-data-service/pb/graph/substreams/data_service/provider/v1"
	"github.com/graphprotocol/substreams-data-service/provider/repository"
	"github.com/graphprotocol/substreams-data-service/sidecar"
	"go.uber.org/zap"
)

// StartSession initiates a payment session with the provider.
// The consumer sidecar calls this to establish a session before
// the substreams client connects to the provider.
func (s *Gateway) StartSession(
	ctx context.Context,
	req *connect.Request[providerv1.StartSessionRequest],
) (*connect.Response[providerv1.StartSessionResponse], error) {
	s.logger.Info("StartSession called")

	// Extract escrow account
	ea := req.Msg.EscrowAccount
	if ea == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("<escrow_account> is required"))
	}
	if ea.Payer == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("<escrow_account.payer> is required"))
	}
	if ea.Receiver == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("<escrow_account.receiver> is required"))
	}
	if ea.DataService == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("<escrow_account.data_service> is required"))
	}
	payer, err := ea.Payer.ToEth()
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid <escrow_account.payer>: %w", err))
	}
	receiver, err := ea.Receiver.ToEth()
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid <escrow_account.receiver>: %w", err))
	}
	dataService, err := ea.DataService.ToEth()
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid <escrow_account.data_service>: %w", err))
	}

	// Verify receiver matches this service provider
	if !sidecar.AddressesEqual(receiver, s.serviceProvider) {
		s.logger.Warn("escrow account receiver mismatch",
			zap.Stringer("expected", s.serviceProvider),
			zap.Stringer("got", receiver),
		)
		return connect.NewResponse(&providerv1.StartSessionResponse{
			Accepted:        false,
			RejectionReason: "escrow account receiver does not match this service provider",
		}), nil
	}

	// Validate the initial RAV (RAV0), which binds the session's data-plane credential
	initialRAV, err := sidecar.ProtoSignedRAVToHorizon(req.Msg.InitialRav)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("invalid <initial_rav>: %w", err))
	}
	if initialRAV == nil || initialRAV.Message == nil {
		return connect.NewResponse(&providerv1.StartSessionResponse{
			Accepted:        false,
			RejectionReason: "initial RAV is required",
		}), nil
	}
	if initialRAV.Message.ValueAggregate.Sign() != 0 {
		return connect.NewResponse(&providerv1.StartSessionResponse{
			Accepted:        false,
			RejectionReason: "initial RAV value must be 0",
		}), nil
	}
	if initialRAV.Message.CollectionID != (horizon.CollectionID{}) {
		return connect.NewResponse(&providerv1.StartSessionResponse{
			Accepted:        false,
			RejectionReason: "initial RAV collection ID must be zero",
		}), nil
	}
	// Verify signature
	signerAddr, err := initialRAV.RecoverSigner(s.domain)
	if err != nil {
		s.logger.Warn("failed to verify initial RAV signature", zap.Error(err))
		return connect.NewResponse(&providerv1.StartSessionResponse{
			Accepted:        false,
			RejectionReason: fmt.Sprintf("initial RAV signature verification failed: %v", err),
		}), nil
	}

	// Check if signer is authorized
	isAuthorized, err := s.isSignerAuthorized(ctx, payer, signerAddr)
	if err != nil {
		s.logger.Warn("authorization check failed", zap.Error(err))
		return connect.NewResponse(&providerv1.StartSessionResponse{
			Accepted:        false,
			RejectionReason: fmt.Sprintf("authorization check failed: %v", err),
		}), nil
	}
	if !isAuthorized {
		s.logger.Warn("initial RAV signer not authorized",
			zap.Stringer("signer", signerAddr),
		)
		return connect.NewResponse(&providerv1.StartSessionResponse{
			Accepted:        false,
			RejectionReason: fmt.Sprintf("signer %s is not authorized", signerAddr.Pretty()),
		}), nil
	}

	// Verify RAV addresses match
	if !sidecar.AddressesEqual(initialRAV.Message.Payer, payer) {
		return connect.NewResponse(&providerv1.StartSessionResponse{
			Accepted:        false,
			RejectionReason: "RAV payer does not match escrow account payer",
		}), nil
	}
	if !sidecar.AddressesEqual(initialRAV.Message.ServiceProvider, s.serviceProvider) {
		return connect.NewResponse(&providerv1.StartSessionResponse{
			Accepted:        false,
			RejectionReason: "RAV service provider does not match",
		}), nil
	}
	if !sidecar.AddressesEqual(initialRAV.Message.DataService, dataService) {
		return connect.NewResponse(&providerv1.StartSessionResponse{
			Accepted:        false,
			RejectionReason: "RAV data service does not match escrow account data service",
		}), nil
	}

	authRAVDigest, err := horizon.HashTypedData(s.domain, initialRAV.Message)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("hashing initial RAV: %w", err))
	}

	// Create session using GlobalRepository
	sessionID := session.GenerateID()
	consumerSession := repository.NewSession(sessionID, payer, s.serviceProvider, dataService, toRepoPricingConfig(s.pricingConfig))
	consumerSession.AuthRAVDigest = authRAVDigest
	consumerSession.MarkBaseline()

	if err := s.repo.SessionCreate(ctx, consumerSession); err != nil {
		if errors.Is(err, repository.ErrAuthDigestConflict) {
			return connect.NewResponse(&providerv1.StartSessionResponse{
				Accepted:        false,
				RejectionReason: "initial RAV already used by another session",
			}), nil
		}
		s.logger.Error("failed to create session", zap.Error(err))
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to create session: %w", err))
	}

	s.logger.Info("StartSession succeeded",
		zap.String("session_id", consumerSession.ID),
		zap.Stringer("payer", payer),
	)

	dataPlaneEndpoint := strings.TrimSpace(s.dataPlaneEndpoint)
	if dataPlaneEndpoint == "" {
		return nil, connect.NewError(connect.CodeInternal, errors.New("provider data-plane endpoint is not configured"))
	}

	response := &providerv1.StartSessionResponse{
		SessionId:         consumerSession.ID,
		Accepted:          true,
		PricingConfig:     commonv1.PricingConfigFromNative(s.pricingConfig),
		DataPlaneEndpoint: dataPlaneEndpoint,
	}

	return connect.NewResponse(response), nil
}
