package grpc

import (
	"context"

	"github.com/fraudguard/decision-service/internal/domain"
	"github.com/fraudguard/decision-service/internal/service"
	fraudguardv1 "github.com/fraudguard/proto/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// Server implements fraudguard.v1.DecisionServiceServer.
type Server struct {
	fraudguardv1.UnimplementedDecisionServiceServer
	svc *service.DecisionService
}

// NewServer constructs a gRPC DecisionService server.
func NewServer(svc *service.DecisionService) *Server {
	return &Server{svc: svc}
}

func (s *Server) AuthorizeTransaction(ctx context.Context, req *fraudguardv1.Transaction) (*fraudguardv1.DecisionResponse, error) {
	if req == nil || req.GetTransactionId() == "" {
		return nil, status.Error(codes.InvalidArgument, "transaction_id is required")
	}

	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if vals := md.Get("x-request-id"); len(vals) > 0 && vals[0] != "" {
			ctx = domain.WithRequestID(ctx, vals[0])
		}
	}

	dto := domain.AuthorizeRequestDTO{
		TransactionID:        req.GetTransactionId(),
		CardToken:            req.GetCardToken(),
		TxnType:              req.GetTxnType(),
		Amount:               req.GetAmount(),
		Currency:             req.GetCurrency(),
		AmountTRY:            req.GetAmountTry(),
		CreatedAt:            req.GetCreatedAt(),
		MCC:                  req.GetMcc(),
		MerchantID:           req.GetMerchantId(),
		MerchantCountry:      req.GetMerchantCountry(),
		MerchantCity:         req.GetMerchantCity(),
		EntryMode:            req.GetEntryMode(),
		Channel:              req.GetChannel(),
		TerminalID:           req.GetTerminalId(),
		PinVerified:          req.GetPinVerified(),
		InstallmentCount:     int(req.GetInstallmentCount()),
		DeviceHash:           req.GetDeviceHash(),
		IPCountry:            req.GetIpCountry(),
		ThreeDSResult:        req.GetThreeDsResult(),
		BillingShippingMatch: req.GetBillingShippingMatch(),
	}

	resp, err := s.svc.Authorize(ctx, dto)
	if err != nil {
		return nil, status.Errorf(codes.Internal, "authorize transaction: %v", err)
	}

	return &fraudguardv1.DecisionResponse{
		TransactionId: resp.TransactionID,
		Tier:          resp.Tier,
		Action:        string(resp.Decision),
	}, nil
}
