package http

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fraudguard/monitoring-service/internal/config"
	"github.com/fraudguard/monitoring-service/internal/domain"
	"github.com/fraudguard/monitoring-service/internal/service"
)

func setupTestRouter() http.Handler {
	svc := service.NewMonitoringService(config.Load())
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	return NewRouter(NewHandler(svc, logger))
}

func TestHealthEndpoint(t *testing.T) {
	router := setupTestRouter()
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"monitoring-service"`) {
		t.Fatalf("unexpected health body: %s", rec.Body.String())
	}
}

func TestEventIngestionAndEndpoints(t *testing.T) {
	router := setupTestRouter()

	payload := `{"transaction_id":"tx-100","gate":"ML_SCORING","tier":"L4","decision":"REVIEW","ml_score":0.35,"latency_ms":14.5}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/metrics/events", bytes.NewBufferString(payload))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", rec.Code, rec.Body.String())
	}

	// Summary
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/metrics/summary", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var snap domain.ModelMetricsSnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("failed to decode summary: %v", err)
	}
	if snap.TotalScored != 1 || snap.Latency.P50Ms != 14.5 {
		t.Fatalf("unexpected summary: %+v", snap)
	}

	// Prometheus /metrics
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "fraudguard_decision_latency_ms") {
		t.Fatalf("missing prometheus metric in /metrics output")
	}
}
