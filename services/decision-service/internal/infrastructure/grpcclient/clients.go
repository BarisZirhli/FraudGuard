package grpcclient

import (
	"context"
	"fmt"

	"github.com/fraudguard/decision-service/internal/domain"
	fraudguardv1 "github.com/fraudguard/proto/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

// Clients implements RuleClient, FeatureClient, and ScoringClient over gRPC/Protobuf.
type Clients struct {
	ruleConn    *grpc.ClientConn
	featureConn *grpc.ClientConn
	scoringConn *grpc.ClientConn

	ruleClient    fraudguardv1.RuleEngineServiceClient
	featureClient fraudguardv1.FeatureServiceClient
	scoringClient fraudguardv1.ScoringServiceClient
}

// New dials downstream FraudGuard services over gRPC using non-blocking client connections.
func New(ruleAddr, featureAddr, scoringAddr string) (*Clients, error) {
	opts := []grpc.DialOption{grpc.WithTransportCredentials(insecure.NewCredentials())}

	ruleConn, err := grpc.NewClient(ruleAddr, opts...)
	if err != nil {
		return nil, fmt.Errorf("dial rule-engine (%s): %w", ruleAddr, err)
	}
	featureConn, err := grpc.NewClient(featureAddr, opts...)
	if err != nil {
		_ = ruleConn.Close()
		return nil, fmt.Errorf("dial feature-service (%s): %w", featureAddr, err)
	}
	scoringConn, err := grpc.NewClient(scoringAddr, opts...)
	if err != nil {
		_ = ruleConn.Close()
		_ = featureConn.Close()
		return nil, fmt.Errorf("dial scoring-service (%s): %w", scoringAddr, err)
	}

	return &Clients{
		ruleConn:      ruleConn,
		featureConn:   featureConn,
		scoringConn:   scoringConn,
		ruleClient:    fraudguardv1.NewRuleEngineServiceClient(ruleConn),
		featureClient: fraudguardv1.NewFeatureServiceClient(featureConn),
		scoringClient: fraudguardv1.NewScoringServiceClient(scoringConn),
	}, nil
}

// Close closes all underlying gRPC client connections.
func (c *Clients) Close() {
	if c.ruleConn != nil {
		_ = c.ruleConn.Close()
	}
	if c.featureConn != nil {
		_ = c.featureConn.Close()
	}
	if c.scoringConn != nil {
		_ = c.scoringConn.Close()
	}
}

func (c *Clients) EvaluatePreCheck(ctx context.Context, req domain.RuleEnginePreCheckRequestDTO) (domain.RuleEngineEvalResponseDTO, error) {
	ctx = withRequestIDMetadata(ctx)
	resp, err := c.ruleClient.EvaluateRules(ctx, &fraudguardv1.RuleEvaluationRequest{
		Transaction: &fraudguardv1.Transaction{
			TransactionId:   req.Transaction.TransactionID,
			CardToken:       req.Transaction.CardToken,
			Amount:          req.Transaction.Amount,
			AmountTry:       req.Transaction.AmountTRY,
			MerchantId:      req.Transaction.MerchantID,
			DeviceHash:      req.Transaction.DeviceHash,
			MerchantCountry: req.Transaction.MerchantCountry,
			IpCountry:       req.Transaction.IPCountry,
		},
	})
	if err != nil {
		return domain.RuleEngineEvalResponseDTO{}, err
	}
	return mapRuleResponse(resp), nil
}

func (c *Clients) EvaluateFull(ctx context.Context, req domain.RuleEngineEvalRequestDTO) (domain.RuleEngineEvalResponseDTO, error) {
	ctx = withRequestIDMetadata(ctx)
	resp, err := c.ruleClient.EvaluateRules(ctx, &fraudguardv1.RuleEvaluationRequest{
		Transaction: toProtoTransaction(req.Transaction),
		Features:    req.Features,
	})
	if err != nil {
		return domain.RuleEngineEvalResponseDTO{}, err
	}
	return mapRuleResponse(resp), nil
}

func (c *Clients) ExtractFeatures(ctx context.Context, req domain.FeatureRequestDTO) (domain.FeatureResponseDTO, error) {
	ctx = withRequestIDMetadata(ctx)
	resp, err := c.featureClient.GetFeatures(ctx, toProtoTransaction(req.Transaction))
	if err != nil {
		return domain.FeatureResponseDTO{}, err
	}
	return domain.FeatureResponseDTO{
		TransactionID: resp.GetTransactionId(),
		Features:      resp.GetFeatures(),
	}, nil
}

func (c *Clients) Score(ctx context.Context, req domain.ScoringRequestDTO) (domain.ScoringResponseDTO, error) {
	ctx = withRequestIDMetadata(ctx)
	resp, err := c.scoringClient.ScoreTransaction(ctx, &fraudguardv1.ScoreRequest{
		TransactionId: req.TransactionID,
		Features:      req.Features,
	})
	if err != nil {
		return domain.ScoringResponseDTO{}, err
	}
	return domain.ScoringResponseDTO{
		TransactionID:        resp.GetTransactionId(),
		SupervisedRaw:        resp.GetSupervisedRaw(),
		SupervisedCalibrated: resp.GetSupervisedCalibrated(),
		Tier:                 resp.GetTier(),
	}, nil
}

func mapRuleResponse(resp *fraudguardv1.RuleEvaluationResponse) domain.RuleEngineEvalResponseDTO {
	action := resp.GetRecommendedAction()
	if action == "" && resp.GetHardDecline() {
		action = "DECLINE"
	}
	return domain.RuleEngineEvalResponseDTO{
		TransactionID:     resp.GetTransactionId(),
		HardDecline:       resp.GetHardDecline(),
		RecommendedAction: action,
	}
}

func toProtoTransaction(tx domain.AuthorizeRequestDTO) *fraudguardv1.Transaction {
	return &fraudguardv1.Transaction{
		TransactionId:        tx.TransactionID,
		CardToken:            tx.CardToken,
		TxnType:              tx.TxnType,
		Amount:               tx.Amount,
		Currency:             tx.Currency,
		AmountTry:            tx.AmountTRY,
		CreatedAt:            tx.CreatedAt,
		Mcc:                  tx.MCC,
		MerchantId:           tx.MerchantID,
		MerchantCountry:      tx.MerchantCountry,
		MerchantCity:         tx.MerchantCity,
		EntryMode:            tx.EntryMode,
		Channel:              tx.Channel,
		TerminalId:           tx.TerminalID,
		PinVerified:          tx.PinVerified,
		InstallmentCount:     int32(tx.InstallmentCount),
		DeviceHash:           tx.DeviceHash,
		IpCountry:            tx.IPCountry,
		ThreeDsResult:        tx.ThreeDSResult,
		BillingShippingMatch: tx.BillingShippingMatch,
	}
}

func withRequestIDMetadata(ctx context.Context) context.Context {
	if reqID := domain.RequestIDFromContext(ctx); reqID != "" {
		return metadata.AppendToOutgoingContext(ctx, "x-request-id", reqID)
	}
	return ctx
}
