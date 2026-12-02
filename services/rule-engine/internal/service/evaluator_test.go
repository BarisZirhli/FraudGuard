package service_test

import (
	"context"
	"testing"

	"github.com/fraudguard/rule-engine/internal/domain"
	"github.com/fraudguard/rule-engine/internal/repository/memory"
	"github.com/fraudguard/rule-engine/internal/service"
)

func setupEvaluator() (*service.RuleEvaluator, *service.RuleManagementService) {
	ruleRepo := memory.NewRuleRepository()
	blockRepo := memory.NewBlocklistRepository()
	return service.NewRuleEvaluator(ruleRepo, blockRepo), service.NewRuleManagementService(ruleRepo, blockRepo)
}

func TestEvaluate_ApproveCleanTransaction(t *testing.T) {
	eval, _ := setupEvaluator()
	res, err := eval.Evaluate(context.Background(), domain.EvaluationRequest{
		Transaction: domain.Transaction{
			TransactionID:   "tx-1",
			CardToken:       "card-clean",
			Amount:          250,
			AmountTRY:       250,
			MerchantCountry: "TR",
			EntryMode:       "CHIP",
			Channel:         "CP",
		},
		Features: map[string]float64{
			"txn_count_10m": 1,
			"txn_count_1h":  2,
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.HardDecline || res.RecommendedAction != domain.ActionApprove || len(res.TriggeredRules) != 0 {
		t.Fatalf("expected clean approve, got %+v", res)
	}
}

func TestEvaluate_Layer0BlocklistHardDecline(t *testing.T) {
	eval, mgmt := setupEvaluator()
	ctx := context.Background()

	_, err := mgmt.AddBlocklistEntry(ctx, domain.BlocklistEntry{
		Type:   domain.BlocklistCardToken,
		Value:  "card-blocked",
		Reason: "confirmed fraud",
	})
	if err != nil {
		t.Fatalf("add blocklist failed: %v", err)
	}

	res, err := eval.Evaluate(ctx, domain.EvaluationRequest{
		Transaction: domain.Transaction{
			TransactionID: "tx-2",
			CardToken:     "card-blocked",
			Amount:        100,
			AmountTRY:     100,
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.HardDecline || res.RecommendedAction != domain.ActionDecline {
		t.Fatalf("expected hard decline, got %+v", res)
	}
}

func TestEvaluate_Layer1ImpossibleTravelAndVelocity(t *testing.T) {
	eval, _ := setupEvaluator()
	res, err := eval.Evaluate(context.Background(), domain.EvaluationRequest{
		Transaction: domain.Transaction{
			TransactionID:   "tx-3",
			CardToken:       "card-1",
			Amount:          40,
			AmountTRY:       40,
			MerchantCountry: "DE",
			EntryMode:       "MAGSTRIPE",
		},
		Features: map[string]float64{
			"speed_from_last_cp_kmh": 1250,
			"txn_count_10m":          6,
			"is_intl":                1,
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if res.HardDecline {
		t.Fatalf("Layer 1 should not set HardDecline=true, got %+v", res)
	}
	if res.RecommendedAction != domain.ActionDecline {
		t.Fatalf("expected DECLINE due to impossible travel, got %s", res.RecommendedAction)
	}
	if len(res.TriggeredRules) != 3 {
		t.Fatalf("expected 3 triggered rules (impossible travel, card testing, skimming), got %d: %+v", len(res.TriggeredRules), res.TriggeredRules)
	}
}

func TestEvaluate_NewFeatureAlignedRules(t *testing.T) {
	eval, _ := setupEvaluator()
	ctx := context.Background()

	cases := []struct {
		name           string
		req            domain.EvaluationRequest
		expectedRuleID string
		expectedAction domain.Action
	}{
		{
			name: "R107 CNP geo and billing mismatch",
			req: domain.EvaluationRequest{
				Transaction: domain.Transaction{
					TransactionID:   "tx-r107",
					CardToken:       "c-107",
					Amount:          1200,
					AmountTRY:       1200,
					Channel:         "CNP",
					IPCountry:       "US",
					MerchantCountry: "TR",
					ThreeDSResult:   "SUCCESS",
				},
				Features: map[string]float64{
					"is_cnp":                    1,
					"ip_country_mismatch":       1,
					"billing_shipping_mismatch": 1,
				},
			},
			expectedRuleID: "R107_CNP_GEO_MISMATCH",
			expectedAction: domain.ActionStepUp,
		},
		{
			name: "R108 high-risk MCC",
			req: domain.EvaluationRequest{
				Transaction: domain.Transaction{
					TransactionID: "tx-r108",
					CardToken:     "c-108",
					Amount:        3000,
					AmountTRY:     3000,
					MCC:           "6051",
					Channel:       "CNP",
					ThreeDSResult: "SUCCESS",
				},
				Features: map[string]float64{
					"mcc_risk_score": 0.9,
				},
			},
			expectedRuleID: "R108_HIGH_RISK_MCC",
			expectedAction: domain.ActionStepUp,
		},
		{
			name: "R109 manual entry no PIN CP",
			req: domain.EvaluationRequest{
				Transaction: domain.Transaction{
					TransactionID: "tx-r109",
					CardToken:     "c-109",
					Amount:        2000,
					AmountTRY:     2000,
					Channel:       "CP",
					EntryMode:     "MANUAL",
					PinVerified:   false,
				},
				Features: map[string]float64{
					"entry_mode_MANUAL": 1,
				},
			},
			expectedRuleID: "R109_MANUAL_ENTRY_NO_PIN_CP",
			expectedAction: domain.ActionStepUp,
		},
		{
			name: "R110 risky installment CNP",
			req: domain.EvaluationRequest{
				Transaction: domain.Transaction{
					TransactionID:    "tx-r110",
					CardToken:        "c-110",
					Amount:           2500,
					AmountTRY:        2500,
					Channel:          "CNP",
					InstallmentCount: 9,
					ThreeDSResult:    "SUCCESS",
				},
				Features: map[string]float64{
					"is_cnp":                    1,
					"installment_count":         9,
					"billing_shipping_mismatch": 1,
				},
			},
			expectedRuleID: "R110_RISKY_INSTALLMENT_CNP",
			expectedAction: domain.ActionStepUp,
		},
		{
			name: "R111 nighttime first-time merchant",
			req: domain.EvaluationRequest{
				Transaction: domain.Transaction{
					TransactionID: "tx-r111",
					CardToken:     "c-111",
					Amount:        3500,
					AmountTRY:     3500,
					Channel:       "CNP",
					ThreeDSResult: "SUCCESS",
				},
				Features: map[string]float64{
					"is_night":            1,
					"merchant_first_time": 1,
				},
			},
			expectedRuleID: "R111_ODD_HOURS_FIRST_MERCHANT",
			expectedAction: domain.ActionMonitor,
		},
		{
			name: "R112 behavioral spend spike",
			req: domain.EvaluationRequest{
				Transaction: domain.Transaction{
					TransactionID: "tx-r112",
					CardToken:     "c-112",
					Amount:        1800,
					AmountTRY:     1800,
					Channel:       "CNP",
					ThreeDSResult: "SUCCESS",
				},
				Features: map[string]float64{
					"amount_to_self_avg": 6.2,
				},
			},
			expectedRuleID: "R112_BEHAVIORAL_SPEND_SPIKE",
			expectedAction: domain.ActionStepUp,
		},
		{
			name: "R113 high 24h cumulative spend",
			req: domain.EvaluationRequest{
				Transaction: domain.Transaction{
					TransactionID: "tx-r113",
					CardToken:     "c-113",
					Amount:        500,
					AmountTRY:     500,
					Channel:       "CP",
					PinVerified:   true,
				},
				Features: map[string]float64{
					"amount_sum_24h": 55000,
				},
			},
			expectedRuleID: "R113_HIGH_24H_AMOUNT_VELOCITY",
			expectedAction: domain.ActionMonitor,
		},
		{
			name: "R114 cash withdrawal in new country",
			req: domain.EvaluationRequest{
				Transaction: domain.Transaction{
					TransactionID:   "tx-r114",
					CardToken:       "c-114",
					TxnType:         "CASH_WITHDRAWAL",
					Amount:          900,
					AmountTRY:       900,
					MerchantCountry: "GE",
					Channel:         "CP",
					PinVerified:     true,
				},
				Features: map[string]float64{
					"is_cash_withdrawal": 1,
					"new_country_flag":   1,
				},
			},
			expectedRuleID: "R114_RAPID_NEW_COUNTRY_CASH",
			expectedAction: domain.ActionStepUp,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := eval.Evaluate(ctx, tc.req)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if res.RecommendedAction != tc.expectedAction {
				t.Fatalf("expected action %s, got %s (triggered=%+v)", tc.expectedAction, res.RecommendedAction, res.TriggeredRules)
			}
			found := false
			for _, tr := range res.TriggeredRules {
				if tr.RuleID == tc.expectedRuleID {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("expected rule %s to trigger, got %+v", tc.expectedRuleID, res.TriggeredRules)
			}
		})
	}
}
