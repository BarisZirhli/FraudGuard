package domain

import "time"

// TransactionInput represents the transaction attributes used to compute ML features.
type TransactionInput struct {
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
	PINVerified          bool    `json:"pin_verified"`
	InstallmentCount     int32   `json:"installment_count"`
	DeviceHash           string  `json:"device_hash"`
	IPCountry            string  `json:"ip_country"`
	ThreeDSResult        string  `json:"three_ds_result"`
	BillingShippingMatch bool    `json:"billing_shipping_match"`
}

// FeatureRequest matches decision-service's HTTP feature extraction payload.
type FeatureRequest struct {
	Transaction TransactionInput `json:"transaction"`
}

// FeatureResponse is returned by both REST and mapped to gRPC FeatureVector.
type FeatureResponse struct {
	TransactionID string             `json:"transaction_id"`
	Features      map[string]float64 `json:"features"`
}

// CardProfileSummary exposes a card's current in-memory velocity and history state.
type CardProfileSummary struct {
	CardToken      string    `json:"card_token"`
	TotalTxns      int       `json:"total_txns"`
	AvgAmountTRY   float64   `json:"avg_amount_try"`
	TxnCount10m    int       `json:"txn_count_10m"`
	TxnCount1h     int       `json:"txn_count_1h"`
	TxnCount24h    int       `json:"txn_count_24h"`
	AmountSum24h   float64   `json:"amount_sum_24h"`
	KnownCountries []string  `json:"known_countries"`
	LastSeenAt     time.Time `json:"last_seen_at"`
}
