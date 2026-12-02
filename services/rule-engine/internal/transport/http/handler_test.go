package http_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/fraudguard/rule-engine/internal/repository/memory"
	"github.com/fraudguard/rule-engine/internal/service"
	httptransport "github.com/fraudguard/rule-engine/internal/transport/http"
)

func newTestServer() http.Handler {
	ruleRepo := memory.NewRuleRepository()
	blockRepo := memory.NewBlocklistRepository()
	eval := service.NewRuleEvaluator(ruleRepo, blockRepo)
	mgmt := service.NewRuleManagementService(ruleRepo, blockRepo)
	h := httptransport.NewHandler(eval, mgmt)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return httptransport.NewRouter(h, logger)
}

func TestHealthAndEvaluateEndpoints(t *testing.T) {
	router := newTestServer()

	// Health
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /health, got %d", rec.Code)
	}

	// Evaluate
	payload := `{"transaction":{"transaction_id":"tx-http-1","card_token":"c1","amount":50,"amount_try":50},"features":{"txn_count_10m":7}}`
	req = httptest.NewRequest(http.MethodPost, "/api/v1/rules/evaluate", bytes.NewBufferString(payload))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /evaluate, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json response: %v", err)
	}
	if resp["recommended_action"] != "STEP_UP" {
		t.Fatalf("expected STEP_UP, got %v", resp["recommended_action"])
	}
}
