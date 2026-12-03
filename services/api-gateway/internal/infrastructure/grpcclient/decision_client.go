package grpcclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/fraudguard/api-gateway/internal/domain"
	fraudguardv1 "github.com/fraudguard/proto/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

// DecisionClient implements domain.DecisionClient over gRPC/Protobuf.
type DecisionClient struct {
	conn    *grpc.ClientConn
	client  fraudguardv1.DecisionServiceClient
	timeout time.Duration
}

// NewDecisionClient dials decision-service over gRPC.
func NewDecisionClient(addr string, timeout time.Duration) (*DecisionClient, error) {
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("dial decision-service (%s): %w", addr, err)
	}
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	return &DecisionClient{
		conn:    conn,
		client:  fraudguardv1.NewDecisionServiceClient(conn),
		timeout: timeout,
	}, nil
}

// Close closes the underlying gRPC connection.
func (c *DecisionClient) Close() error {
	if c.conn != nil {
		return c.conn.Close()
	}
	return nil
}

type authorizeExternalResponse struct {
	TransactionID        string    `json:"transaction_id"`
	Decision             string    `json:"decision"`
	Tier                 string    `json:"tier"`
	VerificationRequired bool      `json:"verification_required"`
	EvaluatedAt          time.Time `json:"evaluated_at"`
}

func (c *DecisionClient) Authorize(ctx context.Context, req domain.TransactionAuthorizeRequest, requestID string) (domain.DownstreamResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	if requestID != "" {
		ctx = metadata.AppendToOutgoingContext(ctx, "x-request-id", requestID)
	}

	resp, err := c.client.AuthorizeTransaction(ctx, &fraudguardv1.Transaction{
		TransactionId:        req.TransactionID,
		CardToken:            req.CardToken,
		TxnType:              req.TxnType,
		Amount:               req.Amount,
		Currency:             req.Currency,
		AmountTry:            req.AmountTRY,
		CreatedAt:            req.CreatedAt,
		Mcc:                  req.MCC,
		MerchantId:           req.MerchantID,
		MerchantCountry:      req.MerchantCountry,
		MerchantCity:         req.MerchantCity,
		EntryMode:            req.EntryMode,
		Channel:              req.Channel,
		TerminalId:           req.TerminalID,
		PinVerified:          req.PinVerified,
		InstallmentCount:     int32(req.InstallmentCount),
		DeviceHash:           req.DeviceHash,
		IpCountry:            req.IPCountry,
		ThreeDsResult:        req.ThreeDSResult,
		BillingShippingMatch: req.BillingShippingMatch,
	})
	if err != nil {
		return domain.DownstreamResponse{}, fmt.Errorf("decision-service gRPC: %w", err)
	}

	payload, err := json.Marshal(authorizeExternalResponse{
		TransactionID:        resp.GetTransactionId(),
		Decision:             resp.GetAction(),
		Tier:                 resp.GetTier(),
		VerificationRequired: resp.GetAction() == "STEP_UP",
		EvaluatedAt:          time.Now().UTC(),
	})
	if err != nil {
		return domain.DownstreamResponse{}, fmt.Errorf("marshal decision response: %w", err)
	}

	return domain.DownstreamResponse{
		StatusCode:  http.StatusOK,
		ContentType: "application/json",
		Body:        payload,
	}, nil
}
