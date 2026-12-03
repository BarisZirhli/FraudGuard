package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fraudguard/transaction-service/internal/domain"
)

// EventPublisher publishes domain events to RabbitMQ.
type EventPublisher interface {
	Publish(ctx context.Context, routingKey string, payload any) error
}

// DownstreamNotifier forwards REST updates to audit and monitoring services.
type DownstreamNotifier interface {
	NotifyAudit(ctx context.Context, tx domain.TransactionRecord)
	NotifyMonitoring(ctx context.Context, tx domain.TransactionRecord)
}

// TransactionService stores transactions, broadcasts SSE updates, and publishes RabbitMQ events.
type TransactionService struct {
	mu          sync.RWMutex
	txs         map[string]domain.TransactionRecord
	order       []string
	maxItems    int
	subscribers map[chan domain.StreamEvent]struct{}
	pub         EventPublisher
	notifier    DownstreamNotifier
	logger      *slog.Logger
	seq         atomic.Int64
}

// NewTransactionService constructs a TransactionService.
func NewTransactionService(maxItems int, pub EventPublisher, notifier DownstreamNotifier, logger *slog.Logger) *TransactionService {
	if maxItems <= 0 {
		maxItems = 500
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &TransactionService{
		txs:         make(map[string]domain.TransactionRecord),
		order:       make([]string, 0, maxItems),
		maxItems:    maxItems,
		subscribers: make(map[chan domain.StreamEvent]struct{}),
		pub:         pub,
		notifier:    notifier,
		logger:      logger,
	}
}

// Record persists a transaction, publishes transaction.created (and decision.completed if decided),
// notifies downstream REST services, and broadcasts to SSE subscribers.
func (s *TransactionService) Record(ctx context.Context, tx domain.TransactionRecord) domain.TransactionRecord {
	now := time.Now().UTC().Format(time.RFC3339)
	if tx.TransactionID == "" {
		tx.TransactionID = fmt.Sprintf("tx-%d-%d", time.Now().UnixMilli(), s.seq.Add(1))
	}
	if tx.CreatedAt == "" {
		tx.CreatedAt = now
	}
	tx.UpdatedAt = now
	if tx.AmountTRY <= 0 && tx.Amount > 0 {
		tx.AmountTRY = tx.Amount
	}
	if tx.Decision == "" {
		tx.Decision = "PENDING"
	}
	if tx.Tier == "" {
		tx.Tier = "L0_APPROVE"
	}
	if tx.VerificationStatus == "" {
		if strings.Contains(tx.Tier, "L2") || strings.Contains(tx.Tier, "L3") || strings.Contains(tx.Tier, "L4") || tx.Decision == "CHALLENGE" || tx.Decision == "REVIEW" {
			tx.VerificationStatus = "PENDING_STEP_UP"
		} else {
			tx.VerificationStatus = "NOT_REQUIRED"
		}
	}
	if tx.AnalystLabel == "" {
		if tx.Tier == "L5_DECLINE_BLOCK" {
			tx.AnalystLabel = "FRAUD"
		} else {
			tx.AnalystLabel = "PENDING"
		}
	}

	s.mu.Lock()
	if _, exists := s.txs[tx.TransactionID]; !exists {
		if len(s.order) >= s.maxItems {
			oldest := s.order[0]
			s.order = s.order[1:]
			delete(s.txs, oldest)
		}
		s.order = append([]string{tx.TransactionID}, s.order...)
	}
	s.txs[tx.TransactionID] = tx
	s.mu.Unlock()

	s.broadcast(domain.StreamEvent{Type: "transaction_created", Transaction: tx, Timestamp: time.Now().UTC()})

	if s.pub != nil {
		_ = s.pub.Publish(ctx, "transaction.created", tx)
		if tx.Decision != "PENDING" {
			_ = s.pub.Publish(ctx, "decision.completed", tx)
		}
	}

	if s.notifier != nil && tx.Decision != "PENDING" {
		go func(record domain.TransactionRecord) {
			bgCtx := context.Background()
			s.notifier.NotifyMonitoring(bgCtx, record)
			if record.Decision != "APPROVE" || strings.Contains(record.Tier, "L4") || strings.Contains(record.Tier, "L5") {
				s.notifier.NotifyAudit(bgCtx, record)
			}
		}(tx)
	}

	return tx
}

// ApplyVerificationResult updates a transaction when verification.completed arrives from RabbitMQ.
func (s *TransactionService) ApplyVerificationResult(ev domain.VerificationCompletedEvent) {
	s.mu.Lock()
	tx, ok := s.txs[ev.TransactionID]
	if !ok {
		s.mu.Unlock()
		return
	}
	tx.VerificationStatus = ev.Status
	if strings.EqualFold(ev.Outcome, "PASSED") {
		tx.Decision = "APPROVE"
	} else if strings.EqualFold(ev.Outcome, "FAILED") {
		tx.Decision = "DECLINE"
	}
	tx.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	s.txs[ev.TransactionID] = tx
	s.mu.Unlock()

	s.logger.Info("transaction updated from verification.completed",
		"transaction_id", ev.TransactionID,
		"verification_status", ev.Status,
		"decision", tx.Decision,
	)
	s.broadcast(domain.StreamEvent{Type: "transaction_updated", Transaction: tx, Timestamp: time.Now().UTC()})
}

// ApplyAnalystLabel updates a transaction when label.submitted arrives from RabbitMQ.
func (s *TransactionService) ApplyAnalystLabel(ev domain.LabelSubmittedEvent) {
	s.mu.Lock()
	tx, ok := s.txs[ev.TransactionID]
	if !ok {
		s.mu.Unlock()
		return
	}
	tx.AnalystLabel = ev.Label
	tx.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	s.txs[ev.TransactionID] = tx
	s.mu.Unlock()

	s.logger.Info("transaction updated from label.submitted",
		"transaction_id", ev.TransactionID,
		"analyst_label", ev.Label,
	)
	s.broadcast(domain.StreamEvent{Type: "transaction_updated", Transaction: tx, Timestamp: time.Now().UTC()})
}

// Get retrieves a single transaction by ID.
func (s *TransactionService) Get(id string) (domain.TransactionRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	tx, ok := s.txs[id]
	return tx, ok
}

// List returns recent transactions, optionally filtered by card_token or decision.
func (s *TransactionService) List(cardToken, decision string, limit int) []domain.TransactionRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if limit <= 0 {
		limit = 50
	}
	out := make([]domain.TransactionRecord, 0, limit)
	for _, id := range s.order {
		tx := s.txs[id]
		if cardToken != "" && tx.CardToken != cardToken {
			continue
		}
		if decision != "" && !strings.EqualFold(tx.Decision, decision) {
			continue
		}
		out = append(out, tx)
		if len(out) >= limit {
			break
		}
	}
	return out
}

// Subscribe registers an SSE listener.
func (s *TransactionService) Subscribe() (<-chan domain.StreamEvent, func()) {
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

func (s *TransactionService) broadcast(ev domain.StreamEvent) {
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
