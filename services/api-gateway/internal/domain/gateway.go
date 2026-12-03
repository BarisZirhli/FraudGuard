package domain

import "time"

// ServiceName identifies a downstream FraudGuard microservice.
type ServiceName string

const (
	ServiceDecision    ServiceName = "decision-service"
	ServiceTransaction ServiceName = "transaction-service"
	ServiceRuleEngine  ServiceName = "rule-engine"
	ServiceScoring     ServiceName = "scoring-service"
	ServiceAudit        ServiceName = "audit-service"
	ServiceLabel        ServiceName = "label-service"
	ServiceMonitoring   ServiceName = "monitoring-service"
	ServiceVerification ServiceName = "verification-service"
	ServiceFeature      ServiceName = "feature-service"
)

// TransactionAuthorizeRequest is the public API payload for transaction authorization.
type TransactionAuthorizeRequest struct {
	TransactionID        string  `json:"transaction_id"`
	CardToken            string  `json:"card_token"`
	TxnType              string  `json:"txn_type"`
	Amount               float64 `json:"amount"`
	Currency             string  `json:"currency"`
	AmountTRY            float64 `json:"amount_try"`
	CreatedAt            string  `json:"created_at"`
	MCC                  string  `json:"mcc"`
	MerchantID           string  `json:"merchant_id"`
	MerchantCountry      string  `json:"merchant_country"`
	MerchantCity         string  `json:"merchant_city"`
	EntryMode            string  `json:"entry_mode"`
	Channel              string  `json:"channel"`
	TerminalID           string  `json:"terminal_id"`
	PinVerified          bool    `json:"pin_verified"`
	InstallmentCount     int     `json:"installment_count"`
	DeviceHash           string  `json:"device_hash"`
	IPCountry            string  `json:"ip_country"`
	ThreeDSResult        string  `json:"three_ds_result"`
	BillingShippingMatch bool    `json:"billing_shipping_match"`
}

// ServiceHealth represents the health status of a single downstream service.
type ServiceHealth struct {
	Service   ServiceName `json:"service"`
	URL       string      `json:"url"`
	Status    string      `json:"status"`
	LatencyMs int64       `json:"latency_ms"`
	Error     string      `json:"error,omitempty"`
}

// AggregateHealth represents the gateway health and optional downstream statuses.
type AggregateHealth struct {
	Status     string          `json:"status"`
	Service    string          `json:"service"`
	CheckedAt  time.Time       `json:"checked_at"`
	Downstream []ServiceHealth `json:"downstream,omitempty"`
}

// DownstreamResponse wraps raw HTTP responses forwarded from downstream services.
type DownstreamResponse struct {
	StatusCode  int
	ContentType string
	Body        []byte
}
