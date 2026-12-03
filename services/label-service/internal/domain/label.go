package domain

import "time"

// LabelRecord represents an observed fraud/legit label for human-in-the-loop retraining.
type LabelRecord struct {
	LabelID          string    `json:"label_id"`
	TransactionID    string    `json:"transaction_id"`
	CardToken        string    `json:"card_token,omitempty"`
	Label            string    `json:"label"`
	Source           string    `json:"source"`
	Notes            string    `json:"notes,omitempty"`
	LabelAvailableAt time.Time `json:"label_available_at"`
	CreatedAt        time.Time `json:"created_at"`
}

// SubmitLabelRequest matches the UI and API Gateway POST /api/v1/labels/ payload.
type SubmitLabelRequest struct {
	TransactionID string `json:"transaction_id"`
	CardToken     string `json:"card_token,omitempty"`
	Label         string `json:"label"`
	Source        string `json:"source,omitempty"`
	Notes         string `json:"notes,omitempty"`
}

// LabelStats summarizes observed label counts.
type LabelStats struct {
	Total    int            `json:"total"`
	ByLabel  map[string]int `json:"by_label"`
	BySource map[string]int `json:"by_source"`
}

// DecisionCompletedEvent is consumed from RabbitMQ for automatic L5 block labeling.
type DecisionCompletedEvent struct {
	TransactionID string `json:"transaction_id"`
	CardToken     string `json:"card_token"`
	Tier          string `json:"tier"`
	Decision      string `json:"decision"`
}

// VerificationCompletedEvent is consumed from RabbitMQ when step-up verification resolves.
type VerificationCompletedEvent struct {
	VerificationID string `json:"verification_id"`
	TransactionID  string `json:"transaction_id"`
	CardToken      string `json:"card_token"`
	Outcome        string `json:"outcome"`
}

// LabelSubmittedEvent is published to RabbitMQ when a label is recorded.
type LabelSubmittedEvent struct {
	LabelID       string `json:"label_id"`
	TransactionID string `json:"transaction_id"`
	CardToken     string `json:"card_token,omitempty"`
	Label         string `json:"label"`
	Source        string `json:"source"`
}

// StreamEvent wraps SSE updates for live label feeds.
type StreamEvent struct {
	Type      string      `json:"type"`
	Record    LabelRecord `json:"record"`
	Timestamp time.Time   `json:"timestamp"`
}
