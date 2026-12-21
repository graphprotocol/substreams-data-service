package gateway

import (
	"context"
	"fmt"
	"math/big"

	commonv1 "github.com/graphprotocol/substreams-data-service/pb/graph/substreams/data_service/common/v1"
	providerv1 "github.com/graphprotocol/substreams-data-service/pb/graph/substreams/data_service/provider/v1"
	"github.com/graphprotocol/substreams-data-service/provider/repository"
	"github.com/graphprotocol/substreams-data-service/sidecar"
)

const (
	fundsStatusOK           = "ok"
	fundsStatusInsufficient = "insufficient"
	fundsStatusUnknown      = "unknown"

	fundsStatusKey                  = "funds_status"
	fundsEscrowBalanceWeiKey        = "funds_escrow_balance_wei"
	fundsCurrentOutstandingWeiKey   = "funds_current_outstanding_wei"
	fundsProjectedOutstandingWeiKey = "funds_projected_outstanding_wei"
	fundsMinimumNeededWeiKey        = "funds_minimum_needed_wei"
	fundsCheckErrorKey              = "funds_check_error"
)

type fundsAssessment struct {
	status               string
	currentOutstanding   *big.Int
	projectedOutstanding *big.Int
	escrowBalance        *big.Int
	minimumNeeded        *big.Int
	checkErr             error
}

func (a *fundsAssessment) insufficient() bool {
	return a.status == fundsStatusInsufficient
}

func (a *fundsAssessment) unknown() bool {
	return a.status == fundsStatusUnknown
}

func (s *Gateway) assessSessionFunds(ctx context.Context, session *repository.Session) *fundsAssessment {
	assessment := &fundsAssessment{
		status:        fundsStatusUnknown,
		minimumNeeded: big.NewInt(0),
	}

	escrowBalance, err := s.GetEscrowBalance(ctx, session.Payer)
	if err != nil {
		assessment.checkErr = err
		return assessment
	}
	if escrowBalance == nil {
		return assessment
	}

	// The payer-wide sum already includes this session's own RAV; only its usage delta is added here.
	currentOutstanding, err := s.repo.PayerOutstanding(ctx, session.Payer, session.Receiver, session.DataService, session.ID)
	if err != nil {
		assessment.checkErr = fmt.Errorf("querying payer outstanding: %w", err)
		return assessment
	}

	_, _, _, deltaCost := session.UsageDeltaSinceBaseline()
	projectedOutstanding := new(big.Int).Add(currentOutstanding, deltaCost)
	assessment.currentOutstanding = currentOutstanding
	assessment.projectedOutstanding = projectedOutstanding

	assessment.escrowBalance = new(big.Int).Set(escrowBalance)
	if projectedOutstanding.Cmp(escrowBalance) > 0 {
		assessment.status = fundsStatusInsufficient
		assessment.minimumNeeded = new(big.Int).Sub(projectedOutstanding, escrowBalance)
		return assessment
	}

	assessment.status = fundsStatusOK
	return assessment
}

func applyFundsAssessmentMetadata(session *repository.Session, assessment *fundsAssessment) {
	if session.Metadata == nil {
		session.Metadata = make(map[string]string)
	}

	session.Metadata[fundsStatusKey] = assessment.status
	if assessment.currentOutstanding != nil {
		session.Metadata[fundsCurrentOutstandingWeiKey] = assessment.currentOutstanding.String()
		session.Metadata[fundsProjectedOutstandingWeiKey] = assessment.projectedOutstanding.String()
	} else {
		delete(session.Metadata, fundsCurrentOutstandingWeiKey)
		delete(session.Metadata, fundsProjectedOutstandingWeiKey)
	}

	if assessment.escrowBalance != nil {
		session.Metadata[fundsEscrowBalanceWeiKey] = assessment.escrowBalance.String()
		session.Metadata[fundsMinimumNeededWeiKey] = assessment.minimumNeeded.String()
	} else {
		delete(session.Metadata, fundsEscrowBalanceWeiKey)
		delete(session.Metadata, fundsMinimumNeededWeiKey)
	}

	if assessment.checkErr != nil {
		session.Metadata[fundsCheckErrorKey] = assessment.checkErr.Error()
	} else {
		delete(session.Metadata, fundsCheckErrorKey)
	}
}

func needMoreFundsResponse(session *repository.Session, assessment *fundsAssessment) *providerv1.PaymentSessionResponse {
	outstandingRAVs := make([]*commonv1.SignedRAV, 0, 1)
	if session.CurrentRAV != nil {
		outstandingRAVs = append(outstandingRAVs, sidecar.HorizonSignedRAVToProto(session.CurrentRAV))
	}

	return &providerv1.PaymentSessionResponse{
		Message: &providerv1.PaymentSessionResponse_NeedMoreFunds{
			NeedMoreFunds: &providerv1.NeedMoreFunds{
				OutstandingRavs:  outstandingRAVs,
				TotalOutstanding: commonv1.GRTFromBigInt(assessment.projectedOutstanding),
				EscrowBalance:    commonv1.GRTFromBigInt(assessment.escrowBalance),
				MinimumNeeded:    commonv1.GRTFromBigInt(assessment.minimumNeeded),
			},
		},
	}
}
