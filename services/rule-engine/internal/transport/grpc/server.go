package grpc

import (
	"context"

	fraudguardv1 "github.com/fraudguard/proto/v1"
	"github.com/fraudguard/rule-engine/internal/domain"
	"github.com/fraudguard/rule-engine/internal/service"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Server implements fraudguard.v1.RuleEngineServiceServer.
type Server struct {
	fraudguardv1.UnimplementedRuleEngineServiceServer
	evaluator *service.RuleEvaluator
}

// NewServer constructs a gRPC RuleEngineService server.
func NewServer(evaluator *service.RuleEvaluator) *Server {
	return &Server{evaluator: evaluator}
}

func (s *Server) EvaluateRules(ctx context.Context, req *fraudguardv1.RuleEvaluationRequest) (*fraudguardv1.RuleEvaluationResponse, error) {
	if req == nil || req.GetTransaction() == nil || req.GetTransaction().GetTransactionId() == "" {
		return nil, status.Error(codes.InvalidArgument, "transaction.transaction_id is required")
	}

	tx := req.GetTransaction()
	domainReq := domain.EvaluationRequest{
		Transaction: domain.Transaction{
			TransactionID:        tx.GetTransactionId(),
			CardToken:            tx.GetCardToken(),
			TxnType:              tx.GetTxnType(),
			Amount:               tx.GetAmount(),
			Currency:             tx.GetCurrency(),
			AmountTRY:            tx.GetAmountTry(),
			CreatedAt:            tx.GetCreatedAt(),
			MCC:                  tx.GetMcc(),
			MerchantID:           tx.GetMerchantId(),
			MerchantCountry:      tx.GetMerchantCountry(),
			MerchantCity:         tx.GetMerchantCity(),
			EntryMode:            tx.GetEntryMode(),
			Channel:              tx.GetChannel(),
			TerminalID:           tx.GetTerminalId(),
			PinVerified:          tx.GetPinVerified(),
			InstallmentCount:     int(tx.GetInstallmentCount()),
			DeviceHash:           tx.GetDeviceHash(),
			IPCountry:            tx.GetIpCountry(),
			ThreeDSResult:        tx.GetThreeDsResult(),
			BillingShippingMatch: tx.GetBillingShippingMatch(),
		},
		Features: req.GetFeatures(),
	}

	res, err := s.evaluator.Evaluate(ctx, domainReq)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "evaluate rules: %v", err)
	}

	triggered := make([]string, 0, len(res.TriggeredRules))
	for _, r := range res.TriggeredRules {
		triggered = append(triggered, r.RuleID)
	}

	return &fraudguardv1.RuleEvaluationResponse{
		TransactionId:     res.TransactionID,
		HardDecline:       res.HardDecline,
		TriggeredRules:    triggered,
		RecommendedAction: string(res.RecommendedAction),
	}, nil
}
