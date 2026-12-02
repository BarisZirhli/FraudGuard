package domain_test

import (
	"encoding/json"
	"testing"

	"github.com/fraudguard/decision-service/internal/domain"
)

func TestAuthorizeRequestDTO_ToPreCheckRequest(t *testing.T) {
	req := domain.AuthorizeRequestDTO{
		TransactionID:        "tx-1",
		CardToken:            "tok-1",
		Amount:               500,
		AmountTRY:            500,
		MerchantID:           "m-1",
		DeviceHash:           "dev-1",
		MerchantCountry:      "TR",
		IPCountry:            "TR",
		InstallmentCount:     6,
		BillingShippingMatch: true,
	}

	pre := req.ToPreCheckRequest()
	if pre.Transaction.TransactionID != "tx-1" || pre.Transaction.CardToken != "tok-1" || pre.Transaction.Amount != 500 {
		t.Fatalf("unexpected pre-check mapping: %+v", pre)
	}

	raw, err := json.Marshal(pre)
	if err != nil {
		t.Fatalf("marshal pre-check failed: %v", err)
	}
	var m map[string]map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if _, ok := m["transaction"]["installment_count"]; ok {
		t.Fatalf("pre-check DTO must not include unnecessary fields like installment_count")
	}
}

func TestNewAuthorizeResponseDTO_Sanitized(t *testing.T) {
	resp := domain.NewAuthorizeResponseDTO("tx-1", domain.DecisionStepUp, "L3_SMS_OTP")
	if !resp.VerificationRequired {
		t.Fatalf("expected verification_required=true for STEP_UP")
	}
	if resp.Decision != domain.DecisionStepUp || resp.Tier != "L3_SMS_OTP" {
		t.Fatalf("unexpected response DTO: %+v", resp)
	}
}
