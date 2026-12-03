package grpc

import (
	"context"

	"github.com/fraudguard/feature-service/internal/domain"
	"github.com/fraudguard/feature-service/internal/service"
	fraudguardv1 "github.com/fraudguard/proto/v1"
)

// Server implements fraudguardv1.FeatureServiceServer over gRPC.
type Server struct {
	fraudguardv1.UnimplementedFeatureServiceServer
	svc *service.FeatureService
}

// NewServer constructs a gRPC FeatureService server.
func NewServer(svc *service.FeatureService) *Server {
	return &Server{svc: svc}
}

// GetFeatures extracts real-time ML features for a gRPC Transaction request.
func (s *Server) GetFeatures(ctx context.Context, req *fraudguardv1.Transaction) (*fraudguardv1.FeatureVector, error) {
	tx := domain.TransactionInput{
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
		PINVerified:          req.GetPinVerified(),
		InstallmentCount:     req.GetInstallmentCount(),
		DeviceHash:           req.GetDeviceHash(),
		IPCountry:            req.GetIpCountry(),
		ThreeDSResult:        req.GetThreeDsResult(),
		BillingShippingMatch: req.GetBillingShippingMatch(),
	}

	res := s.svc.ExtractFeatures(ctx, tx)
	return &fraudguardv1.FeatureVector{
		TransactionId: res.TransactionID,
		Features:      res.Features,
	}, nil
}
