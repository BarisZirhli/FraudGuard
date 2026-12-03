package service

import (
	"strings"
	"testing"

	"github.com/fraudguard/monitoring-service/internal/config"
	"github.com/fraudguard/monitoring-service/internal/domain"
)

func TestRecordEventAndSummary(t *testing.T) {
	svc := NewMonitoringService(config.Config{
		WindowSize:           10,
		PSIBuckets:           10,
		PSIWarningThreshold:  0.10,
		PSICriticalThreshold: 0.25,
		DefaultModelVersion:  "v1",
	})

	s1 := 0.12
	s2 := 0.88

	if err := svc.RecordEvent(domain.DecisionMetricEvent{
		TransactionID: "tx-1",
		Gate:          "RULE_ENGINE",
		Tier:          "L0",
		Decision:      "DECLINE",
		LatencyMs:     2.0,
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if err := svc.RecordEvent(domain.DecisionMetricEvent{
		TransactionID: "tx-2",
		Gate:          "ML_SCORING",
		Tier:          "L1",
		Decision:      "APPROVE",
		MLScore:       &s1,
		LatencyMs:     10.0,
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if err := svc.RecordEvent(domain.DecisionMetricEvent{
		TransactionID: "tx-3",
		Gate:          "ML_SCORING",
		Tier:          "L5",
		Decision:      "DECLINE",
		MLScore:       &s2,
		LatencyMs:     20.0,
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	summary := svc.GetSummary()
	if summary.TotalScored != 3 {
		t.Fatalf("expected TotalScored=3, got %d", summary.TotalScored)
	}
	if summary.ShortCircuited != 1 {
		t.Fatalf("expected ShortCircuited=1, got %d", summary.ShortCircuited)
	}
	if summary.Latency.P50Ms != 10.0 {
		t.Fatalf("expected P50Ms=10.0, got %v", summary.Latency.P50Ms)
	}
	if summary.Latency.MaxMs != 20.0 {
		t.Fatalf("expected MaxMs=20.0, got %v", summary.Latency.MaxMs)
	}

	prom := svc.RenderPrometheus()
	if !strings.Contains(prom, "fraudguard_transactions_total") || !strings.Contains(prom, "fraudguard_model_psi") {
		t.Fatalf("prometheus output missing expected metrics:\n%s", prom)
	}
}

func TestPSIDriftDetection(t *testing.T) {
	svc := NewMonitoringService(config.Config{
		WindowSize:           100,
		PSIBuckets:           10,
		PSIWarningThreshold:  0.10,
		PSICriticalThreshold: 0.25,
	})

	baseline := []float64{0.05, 0.05, 0.05, 0.05, 0.15, 0.15, 0.15, 0.25, 0.35, 0.45}
	if err := svc.SetBaseline(baseline, "v2"); err != nil {
		t.Fatalf("unexpected error setting baseline: %v", err)
	}

	// Inject heavily shifted high-risk scores to trigger CRITICAL drift.
	for i := 0; i < 20; i++ {
		sc := 0.95
		if err := svc.RecordEvent(domain.DecisionMetricEvent{
			TransactionID: "tx-drift",
			Gate:          "ML_SCORING",
			Tier:          "L5",
			Decision:      "DECLINE",
			MLScore:       &sc,
			LatencyMs:     12.0,
		}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	}

	drift := svc.GetDrift()
	if drift.Status != domain.DriftStatusCritical {
		t.Fatalf("expected CRITICAL drift status, got %s (PSI=%v)", drift.Status, drift.PSI)
	}
	if drift.ModelVersion != "v2" {
		t.Fatalf("expected model_version v2, got %s", drift.ModelVersion)
	}
}

func TestValidationErrors(t *testing.T) {
	svc := NewMonitoringService(config.Load())

	if err := svc.RecordEvent(domain.DecisionMetricEvent{LatencyMs: -1}); err != ErrInvalidLatency {
		t.Fatalf("expected ErrInvalidLatency, got %v", err)
	}
	badScore := 1.5
	if err := svc.RecordEvent(domain.DecisionMetricEvent{LatencyMs: 1, MLScore: &badScore}); err != ErrInvalidScore {
		t.Fatalf("expected ErrInvalidScore, got %v", err)
	}
	if err := svc.SetBaseline(nil, "v1"); err != ErrEmptyBaseline {
		t.Fatalf("expected ErrEmptyBaseline, got %v", err)
	}
}
