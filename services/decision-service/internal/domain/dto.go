package domain

import "time"

// Decision represents the final authorization outcome returned to external callers.
type Decision string

const (
	DecisionApprove Decision = "APPROVE"
	DecisionStepUp  Decision = "STEP_UP"
	DecisionDecline Decision = "DECLINE"
)

// AuthorizeRequestDTO is the validated transaction payload received from api-gateway.
type AuthorizeRequestDTO struct {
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

// PreCheckTransactionDTO carries only the minimal fields required for Layer 0 hard rules
// (amount validation & blocklist lookup) without hitting Redis or ML models.
type PreCheckTransactionDTO struct {
	TransactionID   string  `json:"transaction_id"`
	CardToken       string  `json:"card_token"`
	Amount          float64 `json:"amount"`
	AmountTRY       float64 `json:"amount_try"`
	MerchantID      string  `json:"merchant_id"`
	DeviceHash      string  `json:"device_hash"`
	MerchantCountry string  `json:"merchant_country"`
	IPCountry       string  `json:"ip_country"`
}

// RuleEnginePreCheckRequestDTO is the minimal Layer 0 evaluation request to rule-engine.
type RuleEnginePreCheckRequestDTO struct {
	Transaction PreCheckTransactionDTO `json:"transaction"`
}

// ToPreCheckRequest maps an authorization request to the minimal Layer 0 pre-check DTO.
func (r AuthorizeRequestDTO) ToPreCheckRequest() RuleEnginePreCheckRequestDTO {
	return RuleEnginePreCheckRequestDTO{
		Transaction: PreCheckTransactionDTO{
			TransactionID:   r.TransactionID,
			CardToken:       r.CardToken,
			Amount:          r.Amount,
			AmountTRY:       r.AmountTRY,
			MerchantID:      r.MerchantID,
			DeviceHash:      r.DeviceHash,
			MerchantCountry: r.MerchantCountry,
			IPCountry:       r.IPCountry,
		},
	}
}

// FeatureRequestDTO requests derived features from feature-service without exposing raw PII.
type FeatureRequestDTO struct {
	Transaction AuthorizeRequestDTO `json:"transaction"`
}

// FeatureResponseDTO holds only engineered numeric features (ratios/velocity/flags),
// never raw customer income, credit limit, or personal identifiers.
type FeatureResponseDTO struct {
	TransactionID string             `json:"transaction_id"`
	Features      map[string]float64 `json:"features"`
}

// RuleEngineEvalRequestDTO is the full Layer 0 + Layer 1 evaluation request to rule-engine.
type RuleEngineEvalRequestDTO struct {
	Transaction AuthorizeRequestDTO `json:"transaction"`
	Features    map[string]float64  `json:"features"`
}

// RuleEngineEvalResponseDTO is the internal rule-engine response consumed by decision-service.
type RuleEngineEvalResponseDTO struct {
	TransactionID     string `json:"transaction_id"`
	HardDecline       bool   `json:"hard_decline"`
	RecommendedAction string `json:"recommended_action"`
}

// ScoringRequestDTO matches scoring-service's ScoreRequest payload.
type ScoringRequestDTO struct {
	TransactionID string             `json:"transaction_id"`
	Features      map[string]float64 `json:"features"`
}

// ScoringResponseDTO matches scoring-service's ScoreResponse payload.
type ScoringResponseDTO struct {
	TransactionID        string  `json:"transaction_id"`
	SupervisedRaw        float64 `json:"supervised_raw"`
	SupervisedCalibrated float64 `json:"supervised_calibrated"`
	Tier                 string  `json:"tier"`
}

// AuthorizeResponseDTO is the sanitized public response returned to api-gateway/callers.
// Internal rule IDs, thresholds, and raw model probabilities are intentionally omitted.
type AuthorizeResponseDTO struct {
	TransactionID        string    `json:"transaction_id"`
	Decision             Decision  `json:"decision"`
	Tier                 string    `json:"tier"`
	VerificationRequired bool      `json:"verification_required"`
	EvaluatedAt          time.Time `json:"evaluated_at"`
}

// NewAuthorizeResponseDTO constructs a sanitized external response.
func NewAuthorizeResponseDTO(txID string, decision Decision, tier string) AuthorizeResponseDTO {
	return AuthorizeResponseDTO{
		TransactionID:        txID,
		Decision:             decision,
		Tier:                 tier,
		VerificationRequired: decision == DecisionStepUp,
		EvaluatedAt:          time.Now().UTC(),
	}
}
