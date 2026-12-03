package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fraudguard/label-service/internal/domain"
)

var (
	ErrInvalidLabel     = errors.New("label must be FRAUD or LEGIT")
	ErrTransactionIDReq = errors.New("transaction_id is required")
)

// EventPublisher emits label.submitted events to RabbitMQ.
type EventPublisher interface {
	Publish(ctx context.Context, routingKey string, payload any) error
}

// LabelService manages delayed/observed fraud labels, SSE streaming, and RabbitMQ feedback loops.
type LabelService struct {
	mu          sync.RWMutex
	byTx        map[string]domain.LabelRecord
	order       []string
	subscribers map[chan domain.StreamEvent]struct{}
	pub         EventPublisher
	logger      *slog.Logger
	seq         atomic.Int64
}

// NewLabelService constructs a LabelService.
func NewLabelService(pub EventPublisher, logger *slog.Logger) *LabelService {
	if logger == nil {
		logger = slog.Default()
	}
	return &LabelService{
		byTx:        make(map[string]domain.LabelRecord),
		order:       make([]string, 0, 500),
		subscribers: make(map[chan domain.StreamEvent]struct{}),
		pub:         pub,
		logger:      logger,
	}
}

// Submit validates and records a label, broadcasts via SSE, and publishes label.submitted to RabbitMQ.
func (s *LabelService) Submit(ctx context.Context, req domain.SubmitLabelRequest) (domain.LabelRecord, error) {
	if strings.TrimSpace(req.TransactionID) == "" {
		return domain.LabelRecord{}, ErrTransactionIDReq
	}
	normalized := strings.ToUpper(strings.TrimSpace(req.Label))
	if normalized != "FRAUD" && normalized != "LEGIT" {
		return domain.LabelRecord{}, ErrInvalidLabel
	}

	source := strings.ToUpper(strings.TrimSpace(req.Source))
	if source == "" {
		source = "ANALYST"
	}

	now := time.Now().UTC()
	rec := domain.LabelRecord{
		LabelID:          fmt.Sprintf("lbl-%d-%d", now.UnixMilli(), s.seq.Add(1)),
		TransactionID:    req.TransactionID,
		CardToken:        req.CardToken,
		Label:            normalized,
		Source:           source,
		Notes:            req.Notes,
		LabelAvailableAt: now,
		CreatedAt:        now,
	}

	s.mu.Lock()
	if _, exists := s.byTx[req.TransactionID]; !exists {
		s.order = append([]string{req.TransactionID}, s.order...)
	}
	s.byTx[req.TransactionID] = rec
	s.mu.Unlock()

	s.logger.Info("label recorded",
		"label_id", rec.LabelID,
		"transaction_id", rec.TransactionID,
		"label", rec.Label,
		"source", rec.Source,
	)

	s.broadcast(domain.StreamEvent{Type: "label_submitted", Record: rec, Timestamp: now})

	if s.pub != nil {
		_ = s.pub.Publish(ctx, "label.submitted", domain.LabelSubmittedEvent{
			LabelID:       rec.LabelID,
			TransactionID: rec.TransactionID,
			CardToken:     rec.CardToken,
			Label:         rec.Label,
			Source:        rec.Source,
		})
	}

	return rec, nil
}

// HandleDecisionEvent auto-labels L5_DECLINE_BLOCK decisions as FRAUD.
func (s *LabelService) HandleDecisionEvent(ctx context.Context, ev domain.DecisionCompletedEvent) {
	if ev.TransactionID == "" || !strings.EqualFold(ev.Tier, "L5_DECLINE_BLOCK") {
		return
	}
	_, _ = s.Submit(ctx, domain.SubmitLabelRequest{
		TransactionID: ev.TransactionID,
		CardToken:     ev.CardToken,
		Label:         "FRAUD",
		Source:        "AUTO_L5_BLOCK",
		Notes:         "Automatically labeled from L5_DECLINE_BLOCK decision",
	})
}

// HandleVerificationEvent records an observed label based on step-up verification outcome.
func (s *LabelService) HandleVerificationEvent(ctx context.Context, ev domain.VerificationCompletedEvent) {
	if ev.TransactionID == "" {
		return
	}
	label := ""
	switch strings.ToUpper(ev.Outcome) {
	case "PASSED":
		label = "LEGIT"
	case "FAILED":
		label = "FRAUD"
	default:
		return
	}
	_, _ = s.Submit(ctx, domain.SubmitLabelRequest{
		TransactionID: ev.TransactionID,
		CardToken:     ev.CardToken,
		Label:         label,
		Source:        "VERIFICATION",
		Notes:         "Derived from step-up verification outcome",
	})
}

// GetByTransaction returns the latest label for a transaction.
func (s *LabelService) GetByTransaction(txID string) (domain.LabelRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.byTx[txID]
	return rec, ok
}

// List returns recent labels, optionally filtered by label (FRAUD/LEGIT).
func (s *LabelService) List(labelFilter string, limit int) []domain.LabelRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if limit <= 0 {
		limit = 50
	}
	out := make([]domain.LabelRecord, 0, limit)
	for _, txID := range s.order {
		rec := s.byTx[txID]
		if labelFilter != "" && !strings.EqualFold(rec.Label, labelFilter) {
			continue
		}
		out = append(out, rec)
		if len(out) >= limit {
			break
		}
	}
	return out
}

// Stats returns aggregate label counts by label and source.
func (s *LabelService) Stats() domain.LabelStats {
	s.mu.RLock()
	defer s.mu.RUnlock()

	byLabel := make(map[string]int)
	bySource := make(map[string]int)
	for _, rec := range s.byTx {
		byLabel[rec.Label]++
		bySource[rec.Source]++
	}
	return domain.LabelStats{
		Total:    len(s.byTx),
		ByLabel:  byLabel,
		BySource: bySource,
	}
}

// Subscribe registers an SSE subscriber for live label updates.
func (s *LabelService) Subscribe() (<-chan domain.StreamEvent, func()) {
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

func (s *LabelService) broadcast(ev domain.StreamEvent) {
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
