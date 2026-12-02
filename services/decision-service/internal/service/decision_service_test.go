package service_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/fraudguard/decision-service/internal/domain"
	"github.com/fraudguard/decision-service/internal/service"
)

type mockRuleClient struct {
	preRes   domain.RuleEngineEvalResponseDTO
	preErr   error
	fullRes  domain.RuleEngineEvalResponseDTO
	fullErr  error
	preCalls int
	fullCalls int
}

func (m *mockRuleClient) EvaluatePreCheck(_ context.Context, _ domain.RuleEnginePreCheckRequestDTO) (domain.RuleEngineEvalResponseDTO, error) {
	m.preCalls++
	return m.preRes, m.preErr
}

func (m *mockRuleClient) EvaluateFull(_ context.Context, _ domain.RuleEngineEvalRequestDTO) (domain.RuleEngineEvalResponseDTO, error) {
	m.fullCalls++
	return m.fullRes, m.fullErr
}

type mockFeatureClient struct {
	res   domain.FeatureResponseDTO
	err   error
	calls int
}

func (m *mockFeatureClient) ExtractFeatures(_ context.Context, _ domain.FeatureRequestDTO) (domain.FeatureResponseDTO, error) {
	m.calls++
	return m.res, m.err
}

type mockScoringClient struct {
	res   domain.ScoringResponseDTO
	err   error
	calls int
}

func (m *mockScoringClient) Score(_ context.Context, _ domain.ScoringRequestDTO) (domain.ScoringResponseDTO, error) {
	m.calls++
	return m.res, m.err
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestDecisionService_Layer0ShortCircuitSkipsFeatureAndML(t *testing.T) {
	rules := &mockRuleClient{
		preRes: domain.RuleEngineEvalResponseDTO{HardDecline: true, RecommendedAction: "DECLINE"},
	}
	feats := &mockFeatureClient{}
	scoring := &mockScoringClient{}

	svc := service.NewDecisionService(rules, feats, scoring, domain.NewMemoryIdempotencyStore(time.Minute), nil, service.DefaultTimeouts(), discardLogger())
	resp, err := svc.Authorize(context.Background(), domain.AuthorizeRequestDTO{TransactionID: "tx-l0", CardToken: "tok_12345678", Amount: 100})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Decision != domain.DecisionDecline || resp.Tier != "L5_DECLINE_BLOCK" {
		t.Fatalf("expected DECLINE/L5_DECLINE_BLOCK, got %+v", resp)
	}
	if feats.calls != 0 || scoring.calls != 0 || rules.fullCalls != 0 {
		t.Fatalf("expected short-circuit to skip feature, layer1, and scoring; got feats=%d full=%d scoring=%d", feats.calls, rules.fullCalls, scoring.calls)
	}
}

func TestDecisionService_Layer1ShortCircuitSkipsML(t *testing.T) {
	rules := &mockRuleClient{
		preRes:  domain.RuleEngineEvalResponseDTO{RecommendedAction: "APPROVE"},
		fullRes: domain.RuleEngineEvalResponseDTO{RecommendedAction: "DECLINE"},
	}
	feats := &mockFeatureClient{res: domain.FeatureResponseDTO{Features: map[string]float64{"speed_from_last_cp_kmh": 1200}}}
	scoring := &mockScoringClient{}

	svc := service.NewDecisionService(rules, feats, scoring, domain.NewMemoryIdempotencyStore(time.Minute), nil, service.DefaultTimeouts(), discardLogger())
	resp, err := svc.Authorize(context.Background(), domain.AuthorizeRequestDTO{TransactionID: "tx-l1", CardToken: "tok_12345678", Amount: 100})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Decision != domain.DecisionDecline {
		t.Fatalf("expected DECLINE, got %+v", resp)
	}
	if scoring.calls != 0 {
		t.Fatalf("expected layer1 short-circuit to skip scoring, got scoring.calls=%d", scoring.calls)
	}
}

func TestDecisionService_IdempotencyPreventsDuplicateWork(t *testing.T) {
	rules := &mockRuleClient{
		preRes:  domain.RuleEngineEvalResponseDTO{RecommendedAction: "APPROVE"},
		fullRes: domain.RuleEngineEvalResponseDTO{RecommendedAction: "APPROVE"},
	}
	feats := &mockFeatureClient{res: domain.FeatureResponseDTO{Features: map[string]float64{}}}
	scoring := &mockScoringClient{res: domain.ScoringResponseDTO{Tier: "L0_APPROVE"}}

	svc := service.NewDecisionService(rules, feats, scoring, domain.NewMemoryIdempotencyStore(time.Minute), nil, service.DefaultTimeouts(), discardLogger())
	req := domain.AuthorizeRequestDTO{TransactionID: "tx-idem-1", CardToken: "tok_12345678", Amount: 250}

	r1, err := svc.Authorize(context.Background(), req)
	if err != nil {
		t.Fatalf("first call failed: %v", err)
	}
	r2, err := svc.Authorize(context.Background(), req)
	if err != nil {
		t.Fatalf("second call failed: %v", err)
	}
	if r1.Decision != r2.Decision || scoring.calls != 1 || rules.preCalls != 1 {
		t.Fatalf("expected idempotency cache hit on 2nd call; scoring.calls=%d preCalls=%d", scoring.calls, rules.preCalls)
	}
}

func TestDecisionService_CircuitBreakerAndFallback(t *testing.T) {
	rules := &mockRuleClient{
		preRes:  domain.RuleEngineEvalResponseDTO{RecommendedAction: "APPROVE"},
		fullRes: domain.RuleEngineEvalResponseDTO{RecommendedAction: "STEP_UP"},
	}
	feats := &mockFeatureClient{err: errors.New("redis timeout")}
	scoring := &mockScoringClient{err: errors.New("onnx unavailable")}
	cb := domain.NewCircuitBreaker(2, time.Minute)

	svc := service.NewDecisionService(rules, feats, scoring, nil, cb, service.DefaultTimeouts(), discardLogger())

	// 2 failures trip the circuit breaker; both degrade gracefully to rule-engine STEP_UP
	for i := 0; i < 2; i++ {
		resp, err := svc.Authorize(context.Background(), domain.AuthorizeRequestDTO{TransactionID: "tx-cb", CardToken: "tok_12345678", Amount: 500})
		if err != nil {
			t.Fatalf("expected graceful fallback, got error: %v", err)
		}
		if resp.Decision != domain.DecisionStepUp || !resp.VerificationRequired {
			t.Fatalf("expected fallback STEP_UP, got %+v", resp)
		}
	}

	// 3rd call must be short-circuited by open breaker without calling scoring.Score
	resp, err := svc.Authorize(context.Background(), domain.AuthorizeRequestDTO{TransactionID: "tx-cb-3", CardToken: "tok_12345678", Amount: 500})
	if err != nil {
		t.Fatalf("expected graceful fallback when breaker open, got: %v", err)
	}
	if resp.Decision != domain.DecisionStepUp || scoring.calls != 2 {
		t.Fatalf("expected open circuit breaker to skip scoring (calls=%d), got decision=%s", scoring.calls, resp.Decision)
	}
}

func TestMaskToken(t *testing.T) {
	if got := domain.MaskToken("tok_1234567890abcd"); got != "tok_****abcd" {
		t.Fatalf("unexpected mask: %s", got)
	}
	if got := domain.MaskToken("1234"); got != "****" {
		t.Fatalf("unexpected short mask: %s", got)
	}
}
