package http_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/fraudguard/api-gateway/internal/domain"
	"github.com/fraudguard/api-gateway/internal/service"
	httptransport "github.com/fraudguard/api-gateway/internal/transport/http"
)

type stubClient struct {
	calledService domain.ServiceName
	calledPath    string
}

func (s *stubClient) Forward(_ context.Context, svc domain.ServiceName, _ string, path string, _ []byte, _ http.Header) (domain.DownstreamResponse, error) {
	s.calledService = svc
	s.calledPath = path
	return domain.DownstreamResponse{
		StatusCode:  http.StatusOK,
		ContentType: "application/json",
		Body:        []byte(`{"ok":true}`),
	}, nil
}

func (s *stubClient) CheckHealth(_ context.Context, svc domain.ServiceName) domain.ServiceHealth {
	return domain.ServiceHealth{Service: svc, Status: "ok"}
}

func (s *stubClient) RegisteredServices() []domain.ServiceName {
	return []domain.ServiceName{domain.ServiceRuleEngine}
}

func TestGatewayRouter_HealthAndRuleProxy(t *testing.T) {
	stub := &stubClient{}
	gw := service.NewGatewayService(stub)
	h := httptransport.NewHandler(gw)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	router := httptransport.NewRouter(h, logger, 50)

	// Health
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /health, got %d", rec.Code)
	}
	if rec.Header().Get("X-Request-ID") == "" {
		t.Fatalf("expected X-Request-ID header to be set")
	}

	// Rule proxy
	req = httptest.NewRequest(http.MethodPost, "/api/v1/rules/evaluate", bytes.NewBufferString(`{"transaction":{"transaction_id":"t1"}}`))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/v1/rules/evaluate, got %d", rec.Code)
	}
	if stub.calledService != domain.ServiceRuleEngine || stub.calledPath != "/api/v1/rules/evaluate" {
		t.Fatalf("expected proxy to rule-engine, got %s %s", stub.calledService, stub.calledPath)
	}

	// New service routes: verifications, features, labels, metrics
	cases := []struct {
		method string
		path   string
		svc    domain.ServiceName
	}{
		{http.MethodGet, "/api/v1/verifications", domain.ServiceVerification},
		{http.MethodPost, "/api/v1/verifications/ver-1/verify", domain.ServiceVerification},
		{http.MethodPost, "/api/v1/features/extract", domain.ServiceFeature},
		{http.MethodGet, "/api/v1/labels", domain.ServiceLabel},
		{http.MethodGet, "/api/v1/metrics/summary", domain.ServiceMonitoring},
	}
	for _, tc := range cases {
		req = httptest.NewRequest(tc.method, tc.path, nil)
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 on %s %s, got %d", tc.method, tc.path, rec.Code)
		}
		if stub.calledService != tc.svc || stub.calledPath != tc.path {
			t.Fatalf("expected %s %s -> %s, got %s %s", tc.method, tc.path, tc.svc, stub.calledService, stub.calledPath)
		}
	}
}
