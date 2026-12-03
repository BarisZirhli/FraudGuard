package service

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/fraudguard/verification-service/internal/domain"
)

type stubPublisher struct {
	events []domain.VerificationCompletedEvent
}

func (s *stubPublisher) Publish(_ context.Context, _ string, payload any) error {
	if ev, ok := payload.(domain.VerificationCompletedEvent); ok {
		s.events = append(s.events, ev)
	}
	return nil
}

func TestChallengeAutoCreationAndOTPVerification(t *testing.T) {
	pub := &stubPublisher{}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	svc := NewVerificationService(time.Minute, pub, logger)

	svc.HandleDecisionEvent(context.Background(), domain.DecisionCompletedEvent{
		TransactionID: "tx-500",
		CardToken:     "card-123",
		AmountTRY:     3500,
		Tier:          "L3_SMS_OTP",
		Decision:      "CHALLENGE",
	})

	items := svc.List("PENDING", 10)
	if len(items) != 1 {
		t.Fatalf("expected 1 pending challenge, got %d", len(items))
	}
	ch := items[0]
	if ch.Method != "SMS_OTP" || len(ch.OTPCode) != 6 {
		t.Fatalf("unexpected challenge: %+v", ch)
	}

	resolved, err := svc.Verify(context.Background(), ch.VerificationID, domain.VerifyRequest{Code: ch.OTPCode})
	if err != nil {
		t.Fatalf("unexpected verify error: %v", err)
	}
	if resolved.Status != domain.StatusPassed {
		t.Fatalf("expected PASSED, got %s", resolved.Status)
	}
	if len(pub.events) != 1 || pub.events[0].Outcome != "PASSED" {
		t.Fatalf("expected verification.completed PASSED event, got %+v", pub.events)
	}
}
