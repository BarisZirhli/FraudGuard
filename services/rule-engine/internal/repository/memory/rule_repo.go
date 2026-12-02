package memory

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/fraudguard/rule-engine/internal/domain"
)

// ErrRuleNotFound is returned when a requested rule ID does not exist.
var ErrRuleNotFound = errors.New("rule not found")

// RuleRepository is a thread-safe in-memory implementation of domain.RuleRepository.
type RuleRepository struct {
	mu    sync.RWMutex
	rules map[string]domain.Rule
}

// NewRuleRepository creates a RuleRepository seeded with default Layer 0 and Layer 1 FraudGuard rules.
func NewRuleRepository() *RuleRepository {
	now := time.Now().UTC()
	defaults := []domain.Rule{
		{
			ID:          "R001_INVALID_AMOUNT",
			Name:        "Invalid Transaction Amount",
			Description: "Hard decline when amount or amount_try is <= 0",
			Layer:       domain.Layer0HardRules,
			Action:      domain.ActionDecline,
			Enabled:     true,
			Priority:    1,
			Condition:   "amount <= 0 || amount_try <= 0",
			UpdatedAt:   now,
		},
		{
			ID:          "R002_BLOCKLIST_MATCH",
			Name:        "Layer 0 Blocklist Match",
			Description: "Hard decline when card_token, merchant_id, device_hash, or country is blocklisted",
			Layer:       domain.Layer0HardRules,
			Action:      domain.ActionDecline,
			Enabled:     true,
			Priority:    2,
			Condition:   "blocklist_hit == true",
			UpdatedAt:   now,
		},
		{
			ID:          "R101_IMPOSSIBLE_TRAVEL",
			Name:        "Impossible Travel (CP > 900 km/h)",
			Description: "Consecutive card-present transactions exceeding 900 km/h travel speed",
			Layer:       domain.Layer1Domain,
			Action:      domain.ActionDecline,
			Enabled:     true,
			Priority:    10,
			Condition:   "impossible_travel_flag >= 1 || speed_from_last_cp_kmh > 900",
			UpdatedAt:   now,
		},
		{
			ID:          "R102_CARD_TESTING_VELOCITY",
			Name:        "Card Testing Velocity Burst",
			Description: "5+ small transactions (< 100 TRY) within 10 minutes",
			Layer:       domain.Layer1Domain,
			Action:      domain.ActionStepUp,
			Enabled:     true,
			Priority:    20,
			Condition:   "txn_count_10m >= 5 && amount_try < 100",
			UpdatedAt:   now,
		},
		{
			ID:          "R103_HIGH_VELOCITY_1H",
			Name:        "High 1-Hour Transaction Velocity",
			Description: "15 or more transactions on the same card within 1 hour",
			Layer:       domain.Layer1Domain,
			Action:      domain.ActionStepUp,
			Enabled:     true,
			Priority:    30,
			Condition:   "txn_count_1h >= 15",
			UpdatedAt:   now,
		},
		{
			ID:          "R104_SKIMMING_MAGSTRIPE_FOREIGN",
			Name:        "Foreign Magstripe Skimming Risk",
			Description: "Magstripe entry mode used on an international transaction",
			Layer:       domain.Layer1Domain,
			Action:      domain.ActionStepUp,
			Enabled:     true,
			Priority:    40,
			Condition:   "entry_mode == MAGSTRIPE && is_intl == true",
			UpdatedAt:   now,
		},
		{
			ID:          "R105_CAPACITY_BREACH",
			Name:        "Financial Capacity Breach",
			Description: "Transaction exceeds 95% of credit limit or 3x monthly income",
			Layer:       domain.Layer1Domain,
			Action:      domain.ActionStepUp,
			Enabled:     true,
			Priority:    50,
			Condition:   "amount_to_limit > 0.95 || amount_to_income > 3.0",
			UpdatedAt:   now,
		},
		{
			ID:          "R106_CNP_NO_3DS_HIGH_AMOUNT",
			Name:        "High-Value CNP Without 3DS",
			Description: "CNP transaction >= 5000 TRY with missing or failed 3DS verification",
			Layer:       domain.Layer1Domain,
			Action:      domain.ActionStepUp,
			Enabled:     true,
			Priority:    60,
			Condition:   "channel == CNP && three_ds_failed_or_missing >= 1 && amount_try >= 5000",
			UpdatedAt:   now,
		},
		{
			ID:          "R107_CNP_GEO_MISMATCH",
			Name:        "CNP Geo & Billing-Shipping Mismatch",
			Description: "CNP transaction with IP/country mismatch and billing-shipping mismatch",
			Layer:       domain.Layer1Domain,
			Action:      domain.ActionStepUp,
			Enabled:     true,
			Priority:    70,
			Condition:   "is_cnp >= 1 && ip_country_mismatch >= 1 && billing_shipping_mismatch >= 1",
			UpdatedAt:   now,
		},
		{
			ID:          "R108_HIGH_RISK_MCC",
			Name:        "High-Risk MCC High Amount",
			Description: "High-value transaction (>= 2500 TRY) on a high-risk MCC (quasi-cash, gambling, wire, jewelry)",
			Layer:       domain.Layer1Domain,
			Action:      domain.ActionStepUp,
			Enabled:     true,
			Priority:    80,
			Condition:   "(mcc_risk_score >= 0.7 || mcc in {4829,6051,7995,5944}) && amount_try >= 2500",
			UpdatedAt:   now,
		},
		{
			ID:          "R109_MANUAL_ENTRY_NO_PIN_CP",
			Name:        "Manual Entry or Unverified PIN High-Value CP",
			Description: "Card-present transaction >= 1500 TRY with manual entry or unverified PIN",
			Layer:       domain.Layer1Domain,
			Action:      domain.ActionStepUp,
			Enabled:     true,
			Priority:    90,
			Condition:   "channel == CP && (entry_mode_MANUAL >= 1 || !pin_verified) && amount_try >= 1500",
			UpdatedAt:   now,
		},
		{
			ID:          "R110_RISKY_INSTALLMENT_CNP",
			Name:        "High-Installment CNP with Address Mismatch",
			Description: "CNP transaction >= 2000 TRY with 6+ installments and billing-shipping mismatch",
			Layer:       domain.Layer1Domain,
			Action:      domain.ActionStepUp,
			Enabled:     true,
			Priority:    100,
			Condition:   "channel == CNP && installment_count >= 6 && billing_shipping_mismatch >= 1 && amount_try >= 2000",
			UpdatedAt:   now,
		},
		{
			ID:          "R111_ODD_HOURS_FIRST_MERCHANT",
			Name:        "Nighttime First-Time Merchant High Amount",
			Description: "Nighttime transaction >= 3000 TRY at a first-time merchant or new country",
			Layer:       domain.Layer1Domain,
			Action:      domain.ActionMonitor,
			Enabled:     true,
			Priority:    110,
			Condition:   "is_night >= 1 && (merchant_first_time >= 1 || new_country_flag >= 1) && amount_try >= 3000",
			UpdatedAt:   now,
		},
		{
			ID:          "R112_BEHAVIORAL_SPEND_SPIKE",
			Name:        "Behavioral Spend Spike",
			Description: "Transaction amount >= 1000 TRY and at least 5x the cardholder's historical average",
			Layer:       domain.Layer1Domain,
			Action:      domain.ActionStepUp,
			Enabled:     true,
			Priority:    120,
			Condition:   "amount_to_self_avg >= 5.0 && amount_try >= 1000",
			UpdatedAt:   now,
		},
		{
			ID:          "R113_HIGH_24H_AMOUNT_VELOCITY",
			Name:        "High 24-Hour Cumulative Spend",
			Description: "Cumulative 24-hour transaction volume reaches or exceeds 50,000 TRY",
			Layer:       domain.Layer1Domain,
			Action:      domain.ActionMonitor,
			Enabled:     true,
			Priority:    130,
			Condition:   "amount_sum_24h >= 50000",
			UpdatedAt:   now,
		},
		{
			ID:          "R114_RAPID_NEW_COUNTRY_CASH",
			Name:        "Cash Withdrawal in New Country",
			Description: "Cash withdrawal or ATM transaction in a newly observed country",
			Layer:       domain.Layer1Domain,
			Action:      domain.ActionStepUp,
			Enabled:     true,
			Priority:    140,
			Condition:   "is_cash_withdrawal >= 1 && new_country_flag >= 1",
			UpdatedAt:   now,
		},
	}

	m := make(map[string]domain.Rule, len(defaults))
	for _, r := range defaults {
		m[r.ID] = r
	}
	return &RuleRepository{rules: m}
}

func (r *RuleRepository) List(_ context.Context) ([]domain.Rule, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	out := make([]domain.Rule, 0, len(r.rules))
	for _, rule := range r.rules {
		out = append(out, rule)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Priority == out[j].Priority {
			return out[i].ID < out[j].ID
		}
		return out[i].Priority < out[j].Priority
	})
	return out, nil
}

func (r *RuleRepository) GetByID(_ context.Context, id string) (domain.Rule, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	rule, ok := r.rules[id]
	if !ok {
		return domain.Rule{}, ErrRuleNotFound
	}
	return rule, nil
}

func (r *RuleRepository) Upsert(_ context.Context, rule domain.Rule) (domain.Rule, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	rule.UpdatedAt = time.Now().UTC()
	r.rules[rule.ID] = rule
	return rule, nil
}

func (r *RuleRepository) SetEnabled(_ context.Context, id string, enabled bool) (domain.Rule, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	rule, ok := r.rules[id]
	if !ok {
		return domain.Rule{}, ErrRuleNotFound
	}
	rule.Enabled = enabled
	rule.UpdatedAt = time.Now().UTC()
	r.rules[id] = rule
	return rule, nil
}
