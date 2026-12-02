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
	client domain.DownstreamClient
}

// NewGatewayService constructs a GatewayService.
func NewGatewayService(client domain.DownstreamClient) *GatewayService {
	return &GatewayService{client: client}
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

	// Re-marshal the validated DTO so only allow-listed fields are forwarded downstream.
	sanitizedBody, err := json.Marshal(req)
	if err != nil {
		return domain.DownstreamResponse{}, err
	}

	return g.client.Forward(ctx, domain.ServiceDecision, http.MethodPost, "/api/v1/decisions/authorize", sanitizedBody, headers)
}

func (g *GatewayService) Proxy(ctx context.Context, service domain.ServiceName, method, path string, body []byte, headers http.Header) (domain.DownstreamResponse, error) {
	return g.client.Forward(ctx, service, method, path, body, headers)
}
