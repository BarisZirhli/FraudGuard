package domain

import "time"

// ChallengeStatus represents the lifecycle state of a step-up verification challenge.
type ChallengeStatus string

const (
	StatusPending ChallengeStatus = "PENDING"
	StatusPassed  ChallengeStatus = "PASSED"
	StatusFailed  ChallengeStatus = "FAILED"
	StatusExpired ChallengeStatus = "EXPIRED"
)

// VerificationChallenge represents an L2/L3/L4 step-up verification challenge.
type VerificationChallenge struct {
	VerificationID string          `json:"verification_id"`
	TransactionID  string          `json:"transaction_id"`
	CardToken      string          `json:"card_token"`
	AmountTRY      float64         `json:"amount_try"`
	Tier           string          `json:"tier"`
	Method         string          `json:"method"`
	Status         ChallengeStatus `json:"status"`
	OTPCode        string          `json:"otp_code,omitempty"`
	Attempts       int             `json:"attempts"`
	ExpiresAt      time.Time       `json:"expires_at"`
	CreatedAt      time.Time       `json:"created_at"`
	ResolvedAt     *time.Time      `json:"resolved_at,omitempty"`
}

// CreateChallengeRequest creates a manual or API-triggered step-up challenge.
type CreateChallengeRequest struct {
	TransactionID string  `json:"transaction_id"`
	CardToken     string  `json:"card_token"`
	AmountTRY     float64 `json:"amount_try"`
	Tier          string  `json:"tier"`
	Method        string  `json:"method,omitempty"`
}

// VerifyRequest submits a customer OTP or push/call approval decision.
type VerifyRequest struct {
	Code     string `json:"code,omitempty"`
	Approved *bool  `json:"approved,omitempty"`
}

// DecisionCompletedEvent is consumed from RabbitMQ when a transaction decision requires step-up.
type DecisionCompletedEvent struct {
	TransactionID string  `json:"transaction_id"`
	CardToken     string  `json:"card_token"`
	AmountTRY     float64 `json:"amount_try"`
	Tier          string  `json:"tier"`
	Decision      string  `json:"decision"`
}

// VerificationCompletedEvent is published to RabbitMQ when a challenge resolves.
type VerificationCompletedEvent struct {
	VerificationID string `json:"verification_id"`
	TransactionID  string `json:"transaction_id"`
	CardToken      string `json:"card_token"`
	Method         string `json:"method"`
	Status         string `json:"status"`
	Outcome        string `json:"outcome"`
}

// StreamEvent wraps SSE updates for step-up verifications.
type StreamEvent struct {
	Type      string                `json:"type"`
	Challenge VerificationChallenge `json:"challenge"`
	Timestamp time.Time             `json:"timestamp"`
}
