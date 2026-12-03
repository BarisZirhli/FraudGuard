package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/fraudguard/api-gateway/internal/domain"
)

// ErrValidation indicates an invalid client request at the gateway boundary.
var ErrValidation = errors.New("validation error")

// GatewayService orchestrates validation, downstream routing, and health aggregation.
type GatewayService struct {
	client         domain.DownstreamClient
	decisionClient domain.DecisionClient
}

// NewGatewayService constructs a GatewayService.
func NewGatewayService(client domain.DownstreamClient) *GatewayService {
	return &GatewayService{client: client}
}

// NewGatewayServiceWithDecision constructs a GatewayService with a dedicated gRPC decision client.
func NewGatewayServiceWithDecision(client domain.DownstreamClient, decisionClient domain.DecisionClient) *GatewayService {
	return &GatewayService{client: client, decisionClient: decisionClient}
}

// Client returns the underlying DownstreamClient.
func (g *GatewayService) Client() domain.DownstreamClient {
	return g.client
}

func (g *GatewayService) Health(ctx context.Context, deep bool) domain.AggregateHealth {
	res := domain.AggregateHealth{
		Status:    "ok",
		Service:   "api-gateway",
		CheckedAt: time.Now().UTC(),
	}
	if !deep {
		return res
	}

	services := g.client.RegisteredServices()
	statuses := make([]domain.ServiceHealth, len(services))
	var wg sync.WaitGroup
	for i, svc := range services {
		wg.Add(1)
		go func(idx int, s domain.ServiceName) {
			defer wg.Done()
			statuses[idx] = g.client.CheckHealth(ctx, s)
		}(i, svc)
	}
	wg.Wait()

	res.Downstream = statuses
	for _, st := range statuses {
		if st.Status != "ok" {
			res.Status = "degraded"
			break
		}
	}
	return res
}

func (g *GatewayService) AuthorizeTransaction(ctx context.Context, rawBody []byte, headers http.Header) (domain.DownstreamResponse, error) {
	var req domain.TransactionAuthorizeRequest
	dec := json.NewDecoder(bytes.NewReader(rawBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return domain.DownstreamResponse{}, errors.Join(ErrValidation, errors.New("invalid or unexpected JSON payload"))
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return domain.DownstreamResponse{}, errors.Join(ErrValidation, errors.New("unexpected trailing JSON data"))
	}
	if strings.TrimSpace(req.TransactionID) == "" {
		return domain.DownstreamResponse{}, errors.Join(ErrValidation, errors.New("transaction_id is required"))
	}
	if strings.TrimSpace(req.CardToken) == "" {
		return domain.DownstreamResponse{}, errors.Join(ErrValidation, errors.New("card_token is required"))
	}
	if req.Amount <= 0 {
		return domain.DownstreamResponse{}, errors.Join(ErrValidation, errors.New("amount must be greater than 0"))
	}

	var resp domain.DownstreamResponse
	var err error
	if g.decisionClient != nil {
		resp, err = g.decisionClient.Authorize(ctx, req, headers.Get("X-Request-ID"))
	} else {
		// Re-marshal the validated DTO so only allow-listed fields are forwarded downstream.
		sanitizedBody, marshalErr := json.Marshal(req)
		if marshalErr != nil {
			return domain.DownstreamResponse{}, marshalErr
		}
		resp, err = g.client.Forward(ctx, domain.ServiceDecision, http.MethodPost, "/api/v1/decisions/authorize", sanitizedBody, headers)
	}
	if err != nil {
		return resp, err
	}

	// Best-effort async recording into transaction-service to trigger RabbitMQ, SSE, verification, audit, and monitoring flows.
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		go g.recordAuthorizedTransaction(req, resp.Body, headers)
	}
	return resp, nil
}

func (g *GatewayService) recordAuthorizedTransaction(req domain.TransactionAuthorizeRequest, decisionBody []byte, headers http.Header) {
	var dec struct {
		Tier           string   `json:"tier"`
		Action         string   `json:"action"`
		Decision       string   `json:"decision"`
		HybridScore    *float64 `json:"hybrid_score"`
		MLScore        *float64 `json:"ml_score"`
		TriggeredRules []string `json:"triggered_rules"`
		Gate           string   `json:"gate"`
	}
	_ = json.Unmarshal(decisionBody, &dec)

	decision := dec.Decision
	if decision == "" {
		decision = dec.Action
	}
	score := dec.MLScore
	if score == nil {
		score = dec.HybridScore
	}

	recordPayload := map[string]any{
		"transaction_id":         req.TransactionID,
		"card_token":             req.CardToken,
		"txn_type":               req.TxnType,
		"amount":                 req.Amount,
		"currency":               req.Currency,
		"amount_try":             req.AmountTRY,
		"created_at":             req.CreatedAt,
		"mcc":                    req.MCC,
		"merchant_id":            req.MerchantID,
		"merchant_country":       req.MerchantCountry,
		"merchant_city":          req.MerchantCity,
		"entry_mode":             req.EntryMode,
		"channel":                req.Channel,
		"terminal_id":            req.TerminalID,
		"pin_verified":           req.PinVerified,
		"installment_count":      req.InstallmentCount,
		"device_hash":            req.DeviceHash,
		"ip_country":             req.IPCountry,
		"three_ds_result":        req.ThreeDSResult,
		"billing_shipping_match": req.BillingShippingMatch,
		"gate":                   dec.Gate,
		"tier":                   dec.Tier,
		"decision":               decision,
		"ml_score":               score,
		"triggered_rules":        dec.TriggeredRules,
	}
	body, err := json.Marshal(recordPayload)
	if err != nil {
		return
	}

	bgCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, _ = g.client.Forward(bgCtx, domain.ServiceTransaction, http.MethodPost, "/api/v1/transactions", body, headers)
}

func (g *GatewayService) Proxy(ctx context.Context, service domain.ServiceName, method, path string, body []byte, headers http.Header) (domain.DownstreamResponse, error) {
	return g.client.Forward(ctx, service, method, path, body, headers)
}
