package service

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fraudguard/verification-service/internal/domain"
)

var (
	ErrChallengeNotFound = errors.New("verification challenge not found")
	ErrAlreadyResolved   = errors.New("verification challenge already resolved")
	ErrChallengeExpired  = errors.New("verification challenge expired")
)

// EventPublisher emits verification.completed events to RabbitMQ.
type EventPublisher interface {
	Publish(ctx context.Context, routingKey string, payload any) error
}

// VerificationService manages L2/L3/L4 step-up verification challenges, SSE streams, and RabbitMQ events.
type VerificationService struct {
	mu          sync.RWMutex
	challenges  map[string]domain.VerificationChallenge
	byTx        map[string]string
	order       []string
	subscribers map[chan domain.StreamEvent]struct{}
	ttl         time.Duration
	pub         EventPublisher
	logger      *slog.Logger
	seq         atomic.Int64
}

// NewVerificationService constructs a VerificationService.
func NewVerificationService(ttl time.Duration, pub EventPublisher, logger *slog.Logger) *VerificationService {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &VerificationService{
		challenges:  make(map[string]domain.VerificationChallenge),
		byTx:        make(map[string]string),
		order:       make([]string, 0, 200),
		subscribers: make(map[chan domain.StreamEvent]struct{}),
		ttl:         ttl,
		pub:         pub,
		logger:      logger,
	}
}

// HandleDecisionEvent processes decision.completed events from RabbitMQ and spawns step-up challenges
// automatically for L2_PUSH, L3_SMS_OTP, L4_AUDIT_CALL, CHALLENGE, or REVIEW decisions.
func (s *VerificationService) HandleDecisionEvent(ctx context.Context, ev domain.DecisionCompletedEvent) {
	method := methodForDecision(ev.Tier, ev.Decision)
	if method == "" {
		return
	}

	s.CreateChallenge(ctx, domain.CreateChallengeRequest{
		TransactionID: ev.TransactionID,
		CardToken:     ev.CardToken,
		AmountTRY:     ev.AmountTRY,
		Tier:          ev.Tier,
		Method:        method,
	})
}

// CreateChallenge creates (or returns existing) step-up verification challenge for a transaction.
func (s *VerificationService) CreateChallenge(_ context.Context, req domain.CreateChallengeRequest) domain.VerificationChallenge {
	s.mu.Lock()
	if existingID, ok := s.byTx[req.TransactionID]; ok && req.TransactionID != "" {
		ch := s.challenges[existingID]
		s.mu.Unlock()
		return ch
	}

	method := req.Method
	if method == "" {
		method = methodForDecision(req.Tier, "")
		if method == "" {
			method = "SMS_OTP"
		}
	}

	now := time.Now().UTC()
	id := fmt.Sprintf("ver-%d-%d", now.UnixMilli(), s.seq.Add(1))
	ch := domain.VerificationChallenge{
		VerificationID: id,
		TransactionID:  req.TransactionID,
		CardToken:      req.CardToken,
		AmountTRY:      req.AmountTRY,
		Tier:           req.Tier,
		Method:         method,
		Status:         domain.StatusPending,
		ExpiresAt:      now.Add(s.ttl),
		CreatedAt:      now,
	}
	if method == "SMS_OTP" {
		ch.OTPCode = generateOTP()
	}

	s.challenges[id] = ch
	if req.TransactionID != "" {
		s.byTx[req.TransactionID] = id
	}
	s.order = append([]string{id}, s.order...)
	s.mu.Unlock()

	s.logger.Info("step-up verification challenge created",
		"verification_id", id,
		"transaction_id", req.TransactionID,
		"method", method,
		"tier", req.Tier,
	)
	s.broadcast(domain.StreamEvent{Type: "challenge_created", Challenge: ch, Timestamp: now})
	return ch
}

// Verify resolves a pending challenge via OTP code or explicit approval/rejection,
// broadcasts SSE update, and publishes verification.completed to RabbitMQ.
func (s *VerificationService) Verify(ctx context.Context, id string, req domain.VerifyRequest) (domain.VerificationChallenge, error) {
	s.mu.Lock()
	ch, ok := s.challenges[id]
	if !ok {
		s.mu.Unlock()
		return domain.VerificationChallenge{}, ErrChallengeNotFound
	}
	if ch.Status != domain.StatusPending {
		s.mu.Unlock()
		return ch, ErrAlreadyResolved
	}
	now := time.Now().UTC()
	if now.After(ch.ExpiresAt) {
		ch.Status = domain.StatusExpired
		ch.ResolvedAt = &now
		s.challenges[id] = ch
		s.mu.Unlock()
		s.publishCompletion(ctx, ch, "FAILED")
		s.broadcast(domain.StreamEvent{Type: "challenge_expired", Challenge: ch, Timestamp: now})
		return ch, ErrChallengeExpired
	}

	ch.Attempts++
	passed := false
	if req.Approved != nil {
		passed = *req.Approved
	} else if ch.Method == "SMS_OTP" && req.Code != "" {
		passed = req.Code == ch.OTPCode
	}

	if passed {
		ch.Status = domain.StatusPassed
		ch.ResolvedAt = &now
	} else {
		ch.Status = domain.StatusFailed
		ch.ResolvedAt = &now
	}
	s.challenges[id] = ch
	s.mu.Unlock()

	outcome := "FAILED"
	if passed {
		outcome = "PASSED"
	}
	s.publishCompletion(ctx, ch, outcome)
	s.broadcast(domain.StreamEvent{Type: "challenge_resolved", Challenge: ch, Timestamp: now})
	return ch, nil
}

func (s *VerificationService) publishCompletion(ctx context.Context, ch domain.VerificationChallenge, outcome string) {
	if s.pub == nil {
		return
	}
	_ = s.pub.Publish(ctx, "verification.completed", domain.VerificationCompletedEvent{
		VerificationID: ch.VerificationID,
		TransactionID:  ch.TransactionID,
		CardToken:      ch.CardToken,
		Method:         ch.Method,
		Status:         string(ch.Status),
		Outcome:        outcome,
	})
}

// Get retrieves a single challenge by ID.
func (s *VerificationService) Get(id string) (domain.VerificationChallenge, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ch, ok := s.challenges[id]
	return ch, ok
}

// List returns recent challenges, optionally filtered by status.
func (s *VerificationService) List(status string, limit int) []domain.VerificationChallenge {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if limit <= 0 {
		limit = 50
	}
	out := make([]domain.VerificationChallenge, 0, limit)
	for _, id := range s.order {
		ch := s.challenges[id]
		if status != "" && !strings.EqualFold(string(ch.Status), status) {
			continue
		}
		out = append(out, ch)
		if len(out) >= limit {
			break
		}
	}
	return out
}

// Subscribe registers an SSE subscriber for live challenge updates.
func (s *VerificationService) Subscribe() (<-chan domain.StreamEvent, func()) {
	ch := make(chan domain.StreamEvent, 32)
	s.mu.Lock()
	s.subscribers[ch] = struct{}{}
	s.mu.Unlock()

	return ch, func() {
		s.mu.Lock()
		delete(s.subscribers, ch)
		close(ch)
		s.mu.Unlock()
	}
}

func (s *VerificationService) broadcast(ev domain.StreamEvent) {
	s.mu.RLock()
	subs := make([]chan domain.StreamEvent, 0, len(s.subscribers))
	for ch := range s.subscribers {
		subs = append(subs, ch)
	}
	s.mu.RUnlock()

	for _, ch := range subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

func methodForDecision(tier, decision string) string {
	switch {
	case strings.Contains(tier, "L2"):
		return "PUSH"
	case strings.Contains(tier, "L3"):
		return "SMS_OTP"
	case strings.Contains(tier, "L4"):
		return "AUDIT_CALL"
	case strings.EqualFold(decision, "CHALLENGE"):
		return "SMS_OTP"
	case strings.EqualFold(decision, "REVIEW"):
		return "AUDIT_CALL"
	default:
		return ""
	}
}

func generateOTP() string {
	n, err := rand.Int(rand.Reader, big.NewInt(900000))
	if err != nil {
		return "482910"
	}
	return fmt.Sprintf("%06d", n.Int64()+100000)
}
