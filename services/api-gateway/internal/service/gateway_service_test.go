package service_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/fraudguard/api-gateway/internal/domain"
	"github.com/fraudguard/api-gateway/internal/service"
)

type mockDownstream struct {
	lastService domain.ServiceName
	lastPath    string
	lastBody    []byte
	healthMap   map[domain.ServiceName]string
}

func (m *mockDownstream) Forward(_ context.Context, svc domain.ServiceName, _ string, path string, body []byte, _ http.Header) (domain.DownstreamResponse, error) {
	m.lastService = svc
	m.lastPath = path
	m.lastBody = body
	return domain.DownstreamResponse{
		StatusCode:  http.StatusOK,
		ContentType: "application/json",
		Body:        []byte(`{"tier":"L0_APPROVE","decision":"APPROVE"}`),
	}, nil
}

func (m *mockDownstream) CheckHealth(_ context.Context, svc domain.ServiceName) domain.ServiceHealth {
	st := m.healthMap[svc]
	if st == "" {
		st = "ok"
	}
	return domain.ServiceHealth{Service: svc, Status: st}
}

func (m *mockDownstream) RegisteredServices() []domain.ServiceName {
	return []domain.ServiceName{domain.ServiceDecision, domain.ServiceRuleEngine}
}

func TestAuthorizeTransaction_ValidationAndForwarding(t *testing.T) {
	mock := &mockDownstream{}
	gw := service.NewGatewayService(mock)

	// Invalid payload
	_, err := gw.AuthorizeTransaction(context.Background(), []byte(`{"transaction_id":"t1","amount":0}`), http.Header{})
	if !errors.Is(err, service.ErrValidation) {
		t.Fatalf("expected validation error, got %v", err)
	}

	// Unknown / injected field must be rejected by strict DTO decoding
	_, err = gw.AuthorizeTransaction(context.Background(), []byte(`{"transaction_id":"t1","card_token":"c1","amount":150,"hard_decline":false}`), http.Header{})
	if !errors.Is(err, service.ErrValidation) {
		t.Fatalf("expected validation error for unknown field, got %v", err)
	}

	// Valid payload
	resp, err := gw.AuthorizeTransaction(context.Background(), []byte(`{"transaction_id":"t1","card_token":"c1","amount":150}`), http.Header{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.StatusCode != http.StatusOK || mock.lastService != domain.ServiceDecision || len(mock.lastBody) == 0 {
		t.Fatalf("expected forward to decision-service with sanitized DTO, got service=%s status=%d", mock.lastService, resp.StatusCode)
	}
}

type mockDecisionGRPC struct {
	called bool
	lastTx string
}

func (m *mockDecisionGRPC) Authorize(_ context.Context, req domain.TransactionAuthorizeRequest, _ string) (domain.DownstreamResponse, error) {
	m.called = true
	m.lastTx = req.TransactionID
	return domain.DownstreamResponse{
		StatusCode:  http.StatusOK,
		ContentType: "application/json",
		Body:        []byte(`{"transaction_id":"` + req.TransactionID + `","decision":"APPROVE","tier":"L0_APPROVE"}`),
	}, nil
}

func TestAuthorizeTransaction_UsesDecisionGRPCClient(t *testing.T) {
	mockHTTP := &mockDownstream{}
	mockGRPC := &mockDecisionGRPC{}
	gw := service.NewGatewayServiceWithDecision(mockHTTP, mockGRPC)

	resp, err := gw.AuthorizeTransaction(context.Background(), []byte(`{"transaction_id":"tx-grpc-1","card_token":"c1","amount":250}`), http.Header{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !mockGRPC.called || mockGRPC.lastTx != "tx-grpc-1" {
		t.Fatalf("expected gRPC DecisionClient to be called, got called=%v tx=%s", mockGRPC.called, mockGRPC.lastTx)
	}
	if mockHTTP.lastService != "" {
		t.Fatalf("expected HTTP Forward not to be called when gRPC client is configured")
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", resp.StatusCode)
	}
}

func TestHealth_DeepAggregation(t *testing.T) {
	mock := &mockDownstream{
		healthMap: map[domain.ServiceName]string{
			domain.ServiceDecision:   "ok",
			domain.ServiceRuleEngine: "down",
		},
	}
	gw := service.NewGatewayService(mock)

	shallow := gw.Health(context.Background(), false)
	if shallow.Status != "ok" || len(shallow.Downstream) != 0 {
		t.Fatalf("expected shallow ok, got %+v", shallow)
	}

	deep := gw.Health(context.Background(), true)
	if deep.Status != "degraded" || len(deep.Downstream) != 2 {
		t.Fatalf("expected degraded deep health, got %+v", deep)
	}
}
