package domain

import "time"

// Layer represents the evaluation layer in the FraudGuard hybrid decision pipeline.
type Layer string

const (
	Layer0HardRules Layer = "LAYER_0_HARD_RULE"
	Layer1Domain    Layer = "LAYER_1_DOMAIN_VELOCITY"
)

// Action represents the enforcement action recommended by a rule.
type Action string

const (
	ActionApprove Action = "APPROVE"
	ActionMonitor Action = "MONITOR"
	ActionStepUp  Action = "STEP_UP"
	ActionDecline Action = "DECLINE"
)

// Transaction mirrors the ISO 8583 + 3DS authorization payload.
type Transaction struct {
	TransactionID         string  `json:"transaction_id"`
	CardToken             string  `json:"card_token"`
	TxnType               string  `json:"txn_type"`
	Amount                float64 `json:"amount"`
	Currency              string  `json:"currency"`
	AmountTRY             float64 `json:"amount_try"`
	CreatedAt             string  `json:"created_at"`
	MCC                   string  `json:"mcc"`
	MerchantID            string  `json:"merchant_id"`
	MerchantCountry       string  `json:"merchant_country"`
	MerchantCity          string  `json:"merchant_city"`
	EntryMode             string  `json:"entry_mode"`
	Channel               string  `json:"channel"`
	TerminalID            string  `json:"terminal_id"`
	PinVerified           bool    `json:"pin_verified"`
	InstallmentCount      int     `json:"installment_count"`
	DeviceHash            string  `json:"device_hash"`
	IPCountry             string  `json:"ip_country"`
	ThreeDSResult         string  `json:"three_ds_result"`
	BillingShippingMatch  bool    `json:"billing_shipping_match"`
}

// EvaluationRequest is the input to the rule engine.
type EvaluationRequest struct {
	Transaction Transaction        `json:"transaction"`
	Features    map[string]float64 `json:"features"`
}

// TriggeredRule records a single rule that matched during evaluation.
type TriggeredRule struct {
	RuleID string `json:"rule_id"`
	Name   string `json:"name"`
	Layer  Layer  `json:"layer"`
	Action Action `json:"action"`
	Reason string `json:"reason"`
}

// EvaluationResult is the output returned by the rule engine.
type EvaluationResult struct {
	TransactionID     string          `json:"transaction_id"`
	HardDecline       bool            `json:"hard_decline"`
	RecommendedAction Action          `json:"recommended_action"`
	TriggeredRules    []TriggeredRule `json:"triggered_rules"`
	EvaluatedAt       time.Time       `json:"evaluated_at"`
}

// Rule defines a configurable fraud rule evaluated against a transaction and its features.
type Rule struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Layer       Layer     `json:"layer"`
	Action      Action    `json:"action"`
	Enabled     bool      `json:"enabled"`
	Priority    int       `json:"priority"`
	Condition   string    `json:"condition"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// BlocklistType identifies the entity type stored in the blocklist.
type BlocklistType string

const (
	BlocklistCardToken  BlocklistType = "card_token"
	BlocklistMerchantID BlocklistType = "merchant_id"
	BlocklistDeviceHash BlocklistType = "device_hash"
	BlocklistCountry    BlocklistType = "country"
)

// BlocklistEntry represents a blocked entity in Layer 0.
type BlocklistEntry struct {
	Type      BlocklistType `json:"type"`
	Value     string        `json:"value"`
	Reason    string        `json:"reason"`
	CreatedAt time.Time     `json:"created_at"`
}
