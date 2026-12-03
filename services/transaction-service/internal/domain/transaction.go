package domain

import "time"

// TransactionRecord represents a persisted transaction and its risk/verification lifecycle state.
type TransactionRecord struct {
	TransactionID        string   `json:"transaction_id"`
	CardToken            string   `json:"card_token"`
	TxnType              string   `json:"txn_type,omitempty"`
	Amount               float64  `json:"amount,omitempty"`
	Currency             string   `json:"currency,omitempty"`
	AmountTRY            float64  `json:"amount_try"`
	MCC                  string   `json:"mcc,omitempty"`
	MerchantID           string   `json:"merchant_id,omitempty"`
	MerchantCountry      string   `json:"merchant_country,omitempty"`
	MerchantCity         string   `json:"merchant_city,omitempty"`
	EntryMode            string   `json:"entry_mode,omitempty"`
	Channel              string   `json:"channel,omitempty"`
	TerminalID           string   `json:"terminal_id,omitempty"`
	PINVerified          bool     `json:"pin_verified,omitempty"`
	InstallmentCount     int32    `json:"installment_count,omitempty"`
	DeviceHash           string   `json:"device_hash,omitempty"`
	IPCountry            string   `json:"ip_country,omitempty"`
	ThreeDSResult        string   `json:"three_ds_result,omitempty"`
	BillingShippingMatch bool     `json:"billing_shipping_match,omitempty"`
	Gate                 string   `json:"gate,omitempty"`
	Tier                 string   `json:"tier,omitempty"`
	Decision             string   `json:"decision,omitempty"`
	MLScore              *float64 `json:"ml_score,omitempty"`
	TriggeredRules       []string `json:"triggered_rules,omitempty"`
	LatencyMs            float64  `json:"latency_ms,omitempty"`
	VerificationStatus   string   `json:"verification_status,omitempty"`
	AnalystLabel         string   `json:"analyst_label,omitempty"`
	CreatedAt            string   `json:"created_at"`
	UpdatedAt            string   `json:"updated_at"`
}

// StreamEvent wraps live SSE updates for transactions.
type StreamEvent struct {
	Type        string            `json:"type"`
	Transaction TransactionRecord `json:"transaction"`
	Timestamp   time.Time         `json:"timestamp"`
}

// VerificationCompletedEvent is consumed from RabbitMQ when step-up verification finishes.
type VerificationCompletedEvent struct {
	VerificationID string `json:"verification_id"`
	TransactionID  string `json:"transaction_id"`
	CardToken      string `json:"card_token"`
	Status         string `json:"status"`
	Outcome        string `json:"outcome"`
}

// LabelSubmittedEvent is consumed from RabbitMQ when an analyst or auto-label is recorded.
type LabelSubmittedEvent struct {
	TransactionID string `json:"transaction_id"`
	Label         string `json:"label"`
	Source        string `json:"source"`
}
