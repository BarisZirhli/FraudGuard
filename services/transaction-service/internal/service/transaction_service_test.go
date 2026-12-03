package service

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/fraudguard/transaction-service/internal/domain"
)

type stubPub struct {
	keys []string
}

func (s *stubPub) Publish(_ context.Context, routingKey string, _ any) error {
	s.keys = append(s.keys, routingKey)
	return nil
}

func TestTransactionLifecycleAndEvents(t *testing.T) {
	pub := &stubPub{}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	svc := NewTransactionService(100, pub, nil, logger)

	rec := svc.Record(context.Background(), domain.TransactionRecord{
		TransactionID: "tx-10",
		CardToken:     "card-xyz",
		AmountTRY:     4200,
		Tier:          "L3_SMS_OTP",
		Decision:      "CHALLENGE",
	})

	if rec.VerificationStatus != "PENDING_STEP_UP" {
		t.Fatalf("expected PENDING_STEP_UP, got %s", rec.VerificationStatus)
	}
	if len(pub.keys) != 2 || pub.keys[0] != "transaction.created" || pub.keys[1] != "decision.completed" {
		t.Fatalf("unexpected published keys: %v", pub.keys)
	}

	svc.ApplyVerificationResult(domain.VerificationCompletedEvent{
		VerificationID: "ver-1",
		TransactionID:  "tx-10",
		Status:         "VERIFIED",
		Outcome:        "PASSED",
	})
	updated, ok := svc.Get("tx-10")
	if !ok || updated.Decision != "APPROVE" || updated.VerificationStatus != "VERIFIED" {
		t.Fatalf("expected APPROVE/VERIFIED after verification, got %+v", updated)
	}

	svc.ApplyAnalystLabel(domain.LabelSubmittedEvent{
		TransactionID: "tx-10",
		Label:         "LEGIT",
		Source:        "ANALYST",
	})
	labeled, _ := svc.Get("tx-10")
	if labeled.AnalystLabel != "LEGIT" {
		t.Fatalf("expected LEGIT label, got %s", labeled.AnalystLabel)
	}
}
