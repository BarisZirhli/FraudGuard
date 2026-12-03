package service

import (
	"context"
	"testing"
	"time"

	"github.com/fraudguard/feature-service/internal/domain"
)

func TestExtractFeaturesAndVelocity(t *testing.T) {
	svc := NewFeatureService()
	ctx := context.Background()

	now := time.Now().UTC()
	tx1 := domain.TransactionInput{
		TransactionID:        "tx-1",
		CardToken:            "card-abc",
		AmountTRY:            500,
		MerchantID:           "m-1",
		MerchantCountry:      "TR",
		IPCountry:            "TR",
		MCC:                  "5411",
		Channel:              "POS",
		EntryMode:            "CONTACTLESS",
		BillingShippingMatch: true,
		CreatedAt:            now.Add(-2 * time.Minute).Format(time.RFC3339),
	}
	svc.IngestTransactionEvent(ctx, tx1)

	tx2 := domain.TransactionInput{
		TransactionID:        "tx-2",
		CardToken:            "card-abc",
		AmountTRY:            1500,
		MerchantID:           "m-2",
		MerchantCountry:      "US",
		IPCountry:            "DE",
		MCC:                  "7995",
		Channel:              "ECOM",
		EntryMode:            "MANUAL",
		BillingShippingMatch: false,
		CreatedAt:            now.Format(time.RFC3339),
	}

	res := svc.ExtractFeatures(ctx, tx2)
	if res.TransactionID != "tx-2" {
		t.Fatalf("expected tx-2, got %s", res.TransactionID)
	}
	if res.Features["txn_count_10m"] != 1 {
		t.Fatalf("expected txn_count_10m=1, got %v", res.Features["txn_count_10m"])
	}
	if res.Features["new_country_flag"] != 1 {
		t.Fatalf("expected new_country_flag=1, got %v", res.Features["new_country_flag"])
	}
	if res.Features["ip_country_mismatch"] != 1 {
		t.Fatalf("expected ip_country_mismatch=1, got %v", res.Features["ip_country_mismatch"])
	}
	if res.Features["amount_to_self_avg"] != 3.0 {
		t.Fatalf("expected amount_to_self_avg=3.0, got %v", res.Features["amount_to_self_avg"])
	}

	prof, ok := svc.GetCardProfile("card-abc")
	if !ok || prof.TotalTxns != 1 || prof.AmountSum24h != 500 {
		t.Fatalf("unexpected profile: %+v (ok=%v)", prof, ok)
	}
}
