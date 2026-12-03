package service

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/fraudguard/label-service/internal/domain"
)

type stubPub struct {
	events []domain.LabelSubmittedEvent
}

func (s *stubPub) Publish(_ context.Context, _ string, payload any) error {
	if ev, ok := payload.(domain.LabelSubmittedEvent); ok {
		s.events = append(s.events, ev)
	}
	return nil
}

func TestLabelSubmissionAndAutoLabeling(t *testing.T) {
	pub := &stubPub{}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	svc := NewLabelService(pub, logger)
	ctx := context.Background()

	rec, err := svc.Submit(ctx, domain.SubmitLabelRequest{
		TransactionID: "tx-1",
		Label:         "fraud",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.Label != "FRAUD" || rec.Source != "ANALYST" {
		t.Fatalf("unexpected label record: %+v", rec)
	}

	svc.HandleDecisionEvent(ctx, domain.DecisionCompletedEvent{
		TransactionID: "tx-2",
		Tier:          "L5_DECLINE_BLOCK",
		Decision:      "DECLINE",
	})
	svc.HandleVerificationEvent(ctx, domain.VerificationCompletedEvent{
		TransactionID: "tx-3",
		Outcome:       "PASSED",
	})

	stats := svc.Stats()
	if stats.Total != 3 || stats.ByLabel["FRAUD"] != 2 || stats.ByLabel["LEGIT"] != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	if len(pub.events) != 3 {
		t.Fatalf("expected 3 published label.submitted events, got %d", len(pub.events))
	}
}
