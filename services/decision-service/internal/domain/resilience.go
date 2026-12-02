package domain

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

// ErrCircuitOpen is returned when the circuit breaker is open and calls are short-circuited.
var ErrCircuitOpen = errors.New("circuit breaker is open")

type contextKey string

const requestIDKey contextKey = "request_id"

// WithRequestID stores a correlation request ID in the context.
func WithRequestID(ctx context.Context, reqID string) context.Context {
	return context.WithValue(ctx, requestIDKey, reqID)
}

// RequestIDFromContext retrieves the correlation request ID from the context.
func RequestIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(requestIDKey).(string); ok {
		return v
	}
	return ""
}

// MaskToken redacts sensitive tokens/identifiers for safe structured logging (PCI-DSS / KVKK).
func MaskToken(val string) string {
	val = strings.TrimSpace(val)
	if val == "" {
		return ""
	}
	if len(val) <= 4 {
		return "****"
	}
	if len(val) <= 8 {
		return val[:2] + "****" + val[len(val)-2:]
	}
	return val[:4] + "****" + val[len(val)-4:]
}

// RuleClient calls the rule-engine service.
type RuleClient interface {
	EvaluatePreCheck(ctx context.Context, req RuleEnginePreCheckRequestDTO) (RuleEngineEvalResponseDTO, error)
	EvaluateFull(ctx context.Context, req RuleEngineEvalRequestDTO) (RuleEngineEvalResponseDTO, error)
}

// FeatureClient calls the feature-service.
type FeatureClient interface {
	ExtractFeatures(ctx context.Context, req FeatureRequestDTO) (FeatureResponseDTO, error)
}

// ScoringClient calls the Python ONNX scoring-service.
type ScoringClient interface {
	Score(ctx context.Context, req ScoringRequestDTO) (ScoringResponseDTO, error)
}

// IdempotencyStore caches authorization decisions by transaction_id to prevent duplicate processing.
type IdempotencyStore interface {
	Get(ctx context.Context, txID string) (AuthorizeResponseDTO, bool)
	Set(ctx context.Context, txID string, resp AuthorizeResponseDTO)
}

type idempotencyEntry struct {
	resp      AuthorizeResponseDTO
	expiresAt time.Time
}

// MemoryIdempotencyStore is a thread-safe TTL-based in-memory idempotency store.
type MemoryIdempotencyStore struct {
	mu      sync.RWMutex
	ttl     time.Duration
	entries map[string]idempotencyEntry
}

// NewMemoryIdempotencyStore creates an idempotency cache with the given TTL.
func NewMemoryIdempotencyStore(ttl time.Duration) *MemoryIdempotencyStore {
	return &MemoryIdempotencyStore{
		ttl:     ttl,
		entries: make(map[string]idempotencyEntry),
	}
}

func (s *MemoryIdempotencyStore) Get(_ context.Context, txID string) (AuthorizeResponseDTO, bool) {
	if txID == "" {
		return AuthorizeResponseDTO{}, false
	}
	s.mu.RLock()
	entry, ok := s.entries[txID]
	s.mu.RUnlock()
	if !ok {
		return AuthorizeResponseDTO{}, false
	}
	if time.Now().UTC().After(entry.expiresAt) {
		s.mu.Lock()
		delete(s.entries, txID)
		s.mu.Unlock()
		return AuthorizeResponseDTO{}, false
	}
	return entry.resp, true
}

func (s *MemoryIdempotencyStore) Set(_ context.Context, txID string, resp AuthorizeResponseDTO) {
	if txID == "" {
		return
	}
	s.mu.Lock()
	s.entries[txID] = idempotencyEntry{
		resp:      resp,
		expiresAt: time.Now().UTC().Add(s.ttl),
	}
	s.mu.Unlock()
}

type cbState int

const (
	cbClosed cbState = iota
	cbOpen
	cbHalfOpen
)

// CircuitBreaker protects downstream calls against cascading failures.
type CircuitBreaker struct {
	mu               sync.Mutex
	state            cbState
	failures         int
	failureThreshold int
	cooldown         time.Duration
	openedAt         time.Time
}

// NewCircuitBreaker constructs a CircuitBreaker with failure threshold and open-state cooldown.
func NewCircuitBreaker(failureThreshold int, cooldown time.Duration) *CircuitBreaker {
	if failureThreshold <= 0 {
		failureThreshold = 5
	}
	if cooldown <= 0 {
		cooldown = 15 * time.Second
	}
	return &CircuitBreaker{
		state:            cbClosed,
		failureThreshold: failureThreshold,
		cooldown:         cooldown,
	}
}

// Allow checks whether a request is permitted through the circuit breaker.
func (cb *CircuitBreaker) Allow() bool {
	cb.mu.Lock()
	defer cb.mu.Unlock()

	switch cb.state {
	case cbClosed:
		return true
	case cbOpen:
		if time.Since(cb.openedAt) >= cb.cooldown {
			cb.state = cbHalfOpen
			return true
		}
		return false
	case cbHalfOpen:
		return true
	default:
		return true
	}
}

// RecordSuccess resets the breaker to closed state.
func (cb *CircuitBreaker) RecordSuccess() {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	cb.failures = 0
	cb.state = cbClosed
}

// RecordFailure increments failure count and opens the breaker if threshold is reached.
func (cb *CircuitBreaker) RecordFailure() {
	cb.mu.Lock()
	defer cb.mu.Unlock()
	cb.failures++
	if cb.state == cbHalfOpen || cb.failures >= cb.failureThreshold {
		cb.state = cbOpen
		cb.openedAt = time.Now()
	}
}
