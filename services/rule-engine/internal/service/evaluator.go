package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/fraudguard/rule-engine/internal/domain"
)

// RuleEvaluator executes Layer 0 (hard rules/blocklist) and Layer 1 (domain/velocity) rules.
type RuleEvaluator struct {
	rules     domain.RuleRepository
	blocklist domain.BlocklistRepository
}

// NewRuleEvaluator constructs a RuleEvaluator with its required repositories.
func NewRuleEvaluator(rules domain.RuleRepository, blocklist domain.BlocklistRepository) *RuleEvaluator {
	return &RuleEvaluator{
		rules:     rules,
		blocklist: blocklist,
	}
}

// Evaluate runs enabled Layer 0 and Layer 1 rules against the incoming transaction and feature vector.
func (e *RuleEvaluator) Evaluate(ctx context.Context, req domain.EvaluationRequest) (domain.EvaluationResult, error) {
	rules, err := e.rules.List(ctx)
	if err != nil {
		return domain.EvaluationResult{}, fmt.Errorf("list rules: %w", err)
	}

	result := domain.EvaluationResult{
		TransactionID:     req.Transaction.TransactionID,
		RecommendedAction: domain.ActionApprove,
		TriggeredRules:    make([]domain.TriggeredRule, 0),
		EvaluatedAt:       time.Now().UTC(),
	}

	for _, r := range rules {
		if !r.Enabled {
			continue
		}

		matched, reason, err := e.evaluateRule(ctx, r, req)
		if err != nil {
			return domain.EvaluationResult{}, fmt.Errorf("evaluate rule %s: %w", r.ID, err)
		}
		if !matched {
			continue
		}

		result.TriggeredRules = append(result.TriggeredRules, domain.TriggeredRule{
			RuleID: r.ID,
			Name:   r.Name,
			Layer:  r.Layer,
			Action: r.Action,
			Reason: reason,
		})

		if r.Layer == domain.Layer0HardRules && r.Action == domain.ActionDecline {
			result.HardDecline = true
		}
		result.RecommendedAction = maxAction(result.RecommendedAction, r.Action)
	}

	return result, nil
}

func (e *RuleEvaluator) evaluateRule(ctx context.Context, rule domain.Rule, req domain.EvaluationRequest) (bool, string, error) {
	tx := req.Transaction
	feats := req.Features

	switch rule.ID {
	case "R001_INVALID_AMOUNT":
		if tx.Amount <= 0 || (tx.AmountTRY <= 0 && tx.Amount <= 0) {
			return true, fmt.Sprintf("invalid amount: amount=%.2f amount_try=%.2f", tx.Amount, tx.AmountTRY), nil
		}
	case "R002_BLOCKLIST_MATCH":
		checks := []struct {
			bType domain.BlocklistType
			val   string
		}{
			{domain.BlocklistCardToken, tx.CardToken},
			{domain.BlocklistMerchantID, tx.MerchantID},
			{domain.BlocklistDeviceHash, tx.DeviceHash},
			{domain.BlocklistCountry, tx.MerchantCountry},
			{domain.BlocklistCountry, tx.IPCountry},
		}
		for _, c := range checks {
			entry, blocked, err := e.blocklist.IsBlocked(ctx, c.bType, c.val)
			if err != nil {
				return false, "", err
			}
			if blocked {
				reason := entry.Reason
				if reason == "" {
					reason = "matched blocklist"
				}
				return true, fmt.Sprintf("%s=%s (%s)", c.bType, c.val, reason), nil
			}
		}
	case "R101_IMPOSSIBLE_TRAVEL":
		speed := feats["speed_from_last_cp_kmh"]
		if feats["impossible_travel_flag"] >= 1 || speed > 900 {
			return true, fmt.Sprintf("impossible travel detected (speed_from_last_cp_kmh=%.1f)", speed), nil
		}
	case "R102_CARD_TESTING_VELOCITY":
		amt := effectiveAmountTRY(tx)
		cnt10m := feats["txn_count_10m"]
		if cnt10m >= 5 && amt > 0 && amt < 100 {
			return true, fmt.Sprintf("txn_count_10m=%.0f with small amount_try=%.2f", cnt10m, amt), nil
		}
	case "R103_HIGH_VELOCITY_1H":
		if cnt1h := feats["txn_count_1h"]; cnt1h >= 15 {
			return true, fmt.Sprintf("txn_count_1h=%.0f >= 15", cnt1h), nil
		}
	case "R104_SKIMMING_MAGSTRIPE_FOREIGN":
		isMagstripe := strings.EqualFold(tx.EntryMode, "MAGSTRIPE") || feats["magstripe_mode"] >= 1
		isIntl := feats["is_intl"] >= 1 || (tx.MerchantCountry != "" && !strings.EqualFold(tx.MerchantCountry, "TR"))
		if isMagstripe && isIntl {
			return true, fmt.Sprintf("magstripe used in foreign country (%s)", tx.MerchantCountry), nil
		}
	case "R105_CAPACITY_BREACH":
		if feats["amount_to_limit"] > 0.95 || feats["amount_to_income"] > 3.0 {
			return true, fmt.Sprintf("capacity breach (amount_to_limit=%.2f, amount_to_income=%.2f)", feats["amount_to_limit"], feats["amount_to_income"]), nil
		}
	case "R106_CNP_NO_3DS_HIGH_AMOUNT":
		isCNP := strings.EqualFold(tx.Channel, "CNP") || feats["is_cnp"] >= 1
		no3DS := feats["three_ds_failed_or_missing"] >= 1 || strings.EqualFold(tx.ThreeDSResult, "FAILED") || strings.EqualFold(tx.ThreeDSResult, "NONE")
		amt := effectiveAmountTRY(tx)
		if isCNP && no3DS && amt >= 5000 {
			return true, fmt.Sprintf("high-value CNP (%.2f TRY) without valid 3DS", amt), nil
		}
	case "R107_CNP_GEO_MISMATCH":
		isCNP := strings.EqualFold(tx.Channel, "CNP") || feats["is_cnp"] >= 1
		ipMismatch := feats["ip_country_mismatch"] >= 1 || (tx.IPCountry != "" && tx.MerchantCountry != "" && !strings.EqualFold(tx.IPCountry, tx.MerchantCountry))
		billMismatch := feats["billing_shipping_mismatch"] >= 1
		if isCNP && ipMismatch && billMismatch {
			return true, fmt.Sprintf("CNP geo mismatch (ip=%s, merchant=%s) and billing-shipping mismatch", tx.IPCountry, tx.MerchantCountry), nil
		}
	case "R108_HIGH_RISK_MCC":
		highRiskMCC := feats["mcc_risk_score"] >= 0.7 || tx.MCC == "4829" || tx.MCC == "6051" || tx.MCC == "7995" || tx.MCC == "5944"
		amt := effectiveAmountTRY(tx)
		if highRiskMCC && amt >= 2500 {
			return true, fmt.Sprintf("high-risk MCC (%s, score=%.2f) with amount=%.2f TRY", tx.MCC, feats["mcc_risk_score"], amt), nil
		}
	case "R109_MANUAL_ENTRY_NO_PIN_CP":
		isCP := strings.EqualFold(tx.Channel, "CP")
		manualOrNoPin := feats["entry_mode_MANUAL"] >= 1 || strings.EqualFold(tx.EntryMode, "MANUAL") || (!tx.PinVerified && feats["pin_verified"] == 0)
		amt := effectiveAmountTRY(tx)
		if isCP && manualOrNoPin && amt >= 1500 {
			return true, fmt.Sprintf("high-value CP (%.2f TRY) with manual entry or unverified PIN", amt), nil
		}
	case "R110_RISKY_INSTALLMENT_CNP":
		isCNP := strings.EqualFold(tx.Channel, "CNP") || feats["is_cnp"] >= 1
		highInst := tx.InstallmentCount >= 6 || feats["installment_count"] >= 6
		billMismatch := feats["billing_shipping_mismatch"] >= 1
		amt := effectiveAmountTRY(tx)
		if isCNP && highInst && billMismatch && amt >= 2000 {
			return true, fmt.Sprintf("high-installment CNP (%d) with billing-shipping mismatch and amount=%.2f TRY", tx.InstallmentCount, amt), nil
		}
	case "R111_ODD_HOURS_FIRST_MERCHANT":
		isNight := feats["is_night"] >= 1
		firstOrNew := feats["merchant_first_time"] >= 1 || feats["new_country_flag"] >= 1
		amt := effectiveAmountTRY(tx)
		if isNight && firstOrNew && amt >= 3000 {
			return true, fmt.Sprintf("nighttime first-time merchant/new country txn (%.2f TRY)", amt), nil
		}
	case "R112_BEHAVIORAL_SPEND_SPIKE":
		amt := effectiveAmountTRY(tx)
		if ratio := feats["amount_to_self_avg"]; ratio >= 5.0 && amt >= 1000 {
			return true, fmt.Sprintf("spend spike: amount_to_self_avg=%.2fx (%.2f TRY)", ratio, amt), nil
		}
	case "R113_HIGH_24H_AMOUNT_VELOCITY":
		if sum24h := feats["amount_sum_24h"]; sum24h >= 50000 {
			return true, fmt.Sprintf("high 24h cumulative spend: amount_sum_24h=%.2f TRY", sum24h), nil
		}
	case "R114_RAPID_NEW_COUNTRY_CASH":
		isCash := feats["is_cash_withdrawal"] >= 1 || strings.EqualFold(tx.TxnType, "CASH_WITHDRAWAL")
		if isCash && feats["new_country_flag"] >= 1 {
			return true, fmt.Sprintf("cash withdrawal in newly observed country (%s)", tx.MerchantCountry), nil
		}
	}

	return false, "", nil
}

func effectiveAmountTRY(tx domain.Transaction) float64 {
	if tx.AmountTRY > 0 {
		return tx.AmountTRY
	}
	return tx.Amount
}

func actionSeverity(a domain.Action) int {
	switch a {
	case domain.ActionDecline:
		return 4
	case domain.ActionStepUp:
		return 3
	case domain.ActionMonitor:
		return 2
	default:
		return 1
	}
}

func maxAction(a, b domain.Action) domain.Action {
	if actionSeverity(b) > actionSeverity(a) {
		return b
	}
	return a
}
