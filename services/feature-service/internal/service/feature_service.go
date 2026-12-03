package service

import (
	"context"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fraudguard/feature-service/internal/domain"
)

type txnRecord struct {
	ts        time.Time
	amountTRY float64
}

type cardState struct {
	history        []txnRecord
	totalTxns      int
	totalAmountTRY float64
	lastSeenAt     time.Time
	knownCountries map[string]struct{}
	knownMerchants map[string]struct{}
	knownMCCs      map[string]struct{}
}

// FeatureService computes real-time transaction features and maintains per-card velocity state.
type FeatureService struct {
	mu    sync.RWMutex
	cards map[string]*cardState
}

// NewFeatureService constructs a FeatureService with an in-memory velocity store.
func NewFeatureService() *FeatureService {
	return &FeatureService{
		cards: make(map[string]*cardState),
	}
}

// ExtractFeatures computes the supervised & unsupervised feature map for a transaction.
func (s *FeatureService) ExtractFeatures(_ context.Context, tx domain.TransactionInput) domain.FeatureResponse {
	now := parseTxnTime(tx.CreatedAt)
	amountTRY := tx.AmountTRY
	if amountTRY <= 0 {
		amountTRY = tx.Amount
	}

	s.mu.RLock()
	st := s.cards[tx.CardToken]
	var count10m, count1h, count24h int
	var sum24h float64
	var secsSinceLast float64 = 86400
	var amountToSelfAvg float64 = 1.0
	var newCountry float64
	var merchantFirstTime float64 = 1.0
	var selfMCCFirstTime float64 = 1.0

	if st != nil {
		for _, rec := range st.history {
			age := now.Sub(rec.ts)
			if age <= 10*time.Minute && age >= 0 {
				count10m++
			}
			if age <= time.Hour && age >= 0 {
				count1h++
			}
			if age <= 24*time.Hour && age >= 0 {
				count24h++
				sum24h += rec.amountTRY
			}
		}
		if !st.lastSeenAt.IsZero() && !now.Before(st.lastSeenAt) {
			secsSinceLast = now.Sub(st.lastSeenAt).Seconds()
		}
		if st.totalTxns > 0 {
			avg := st.totalAmountTRY / float64(st.totalTxns)
			if avg > 0 {
				amountToSelfAvg = amountTRY / avg
			}
		}
		if tx.MerchantCountry != "" {
			if _, ok := st.knownCountries[strings.ToUpper(tx.MerchantCountry)]; !ok && len(st.knownCountries) > 0 {
				newCountry = 1.0
			}
		}
		if tx.MerchantID != "" {
			if _, ok := st.knownMerchants[tx.MerchantID]; ok {
				merchantFirstTime = 0.0
			}
		}
		if tx.MCC != "" {
			if _, ok := st.knownMCCs[tx.MCC]; ok {
				selfMCCFirstTime = 0.0
			}
		}
	}
	s.mu.RUnlock()

	hour := float64(now.Hour())
	angle := 2 * math.Pi * hour / 24.0
	isNight := boolFloat(now.Hour() >= 0 && now.Hour() < 6)
	isWeekend := boolFloat(now.Weekday() == time.Saturday || now.Weekday() == time.Sunday)
	isSalaryPeriod := boolFloat(now.Day() <= 5 || (now.Day() >= 14 && now.Day() <= 16))

	merchantCountry := strings.ToUpper(strings.TrimSpace(tx.MerchantCountry))
	ipCountry := strings.ToUpper(strings.TrimSpace(tx.IPCountry))
	entryMode := strings.ToUpper(strings.TrimSpace(tx.EntryMode))
	channel := strings.ToUpper(strings.TrimSpace(tx.Channel))
	txnType := strings.ToUpper(strings.TrimSpace(tx.TxnType))
	threeDS := strings.ToUpper(strings.TrimSpace(tx.ThreeDSResult))

	isCNP := boolFloat(channel == "ECOM" || channel == "WEB" || channel == "MOBILE" || entryMode == "MANUAL" || entryMode == "CNP")
	isIntl := boolFloat(merchantCountry != "" && merchantCountry != "TR")
	ipNotTR := boolFloat(ipCountry != "" && ipCountry != "TR")
	ipMismatch := boolFloat(ipCountry != "" && merchantCountry != "" && ipCountry != merchantCountry)
	threeDSBad := boolFloat(isCNP == 1.0 && (threeDS == "" || threeDS == "FAILED" || threeDS == "NONE" || threeDS == "NOT_ENROLLED"))

	features := map[string]float64{
		"ip_not_tr":                  ipNotTR,
		"billing_shipping_mismatch":  boolFloat(!tx.BillingShippingMatch),
		"ip_country_mismatch":        ipMismatch,
		"is_intl":                    isIntl,
		"three_ds_failed_or_missing": threeDSBad,
		"new_country_flag":           newCountry,
		"magstripe_mode":             boolFloat(entryMode == "MAGSTRIPE"),
		"is_night":                   isNight,
		"is_weekend":                 isWeekend,
		"entry_mode_MANUAL":          boolFloat(entryMode == "MANUAL"),
		"entry_mode_CONTACTLESS":     boolFloat(entryMode == "CONTACTLESS"),
		"mcc_risk_score":             mccRiskScore(tx.MCC),
		"pin_verified":               boolFloat(tx.PINVerified),
		"amount_try_log":             math.Log1p(math.Max(amountTRY, 0)),
		"secs_since_last_txn":        secsSinceLast,
		"self_mcc_first_time":        selfMCCFirstTime,
		"merchant_first_time":        merchantFirstTime,
		"is_round_amount":            boolFloat(amountTRY > 0 && math.Mod(amountTRY, 100) == 0),
		"is_cnp":                     isCNP,
		"hour_sin":                   math.Sin(angle),
		"hour_cos":                   math.Cos(angle),
		"day_of_week":                float64(now.Weekday()),
		"txn_count_10m":              float64(count10m),
		"txn_count_1h":               float64(count1h),
		"txn_count_24h":              float64(count24h),
		"amount_sum_24h":             sum24h,
		"amount_to_self_avg":         round4(amountToSelfAvg),
		"amount_to_income":           round4(amountTRY / 25000.0),
		"amount_to_limit":            round4(amountTRY / 50000.0),
		"installment_count":          float64(tx.InstallmentCount),
		"txn_type_PURCHASE":          boolFloat(txnType == "" || txnType == "PURCHASE"),
		"txn_type_REFUND":            boolFloat(txnType == "REFUND"),
		"is_cash_withdrawal":         boolFloat(txnType == "CASH_ADVANCE" || txnType == "ATM_WITHDRAWAL"),
		"is_salary_period":           isSalaryPeriod,
	}

	return domain.FeatureResponse{
		TransactionID: tx.TransactionID,
		Features:      features,
	}
}

// IngestTransactionEvent updates the card's rolling velocity window and historical profile.
// Typically invoked asynchronously by the RabbitMQ consumer when transaction.created arrives.
func (s *FeatureService) IngestTransactionEvent(_ context.Context, tx domain.TransactionInput) {
	if tx.CardToken == "" {
		return
	}

	now := parseTxnTime(tx.CreatedAt)
	amountTRY := tx.AmountTRY
	if amountTRY <= 0 {
		amountTRY = tx.Amount
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	st, ok := s.cards[tx.CardToken]
	if !ok {
		st = &cardState{
			knownCountries: make(map[string]struct{}),
			knownMerchants: make(map[string]struct{}),
			knownMCCs:      make(map[string]struct{}),
		}
		s.cards[tx.CardToken] = st
	}

	st.totalTxns++
	st.totalAmountTRY += amountTRY
	if now.After(st.lastSeenAt) {
		st.lastSeenAt = now
	}
	if tx.MerchantCountry != "" {
		st.knownCountries[strings.ToUpper(tx.MerchantCountry)] = struct{}{}
	}
	if tx.MerchantID != "" {
		st.knownMerchants[tx.MerchantID] = struct{}{}
	}
	if tx.MCC != "" {
		st.knownMCCs[tx.MCC] = struct{}{}
	}

	// Keep only the last 24h of events in the sliding velocity buffer.
	cutoff := now.Add(-24 * time.Hour)
	pruned := st.history[:0]
	for _, rec := range st.history {
		if !rec.ts.Before(cutoff) {
			pruned = append(pruned, rec)
		}
	}
	st.history = append(pruned, txnRecord{ts: now, amountTRY: amountTRY})
}

// GetCardProfile returns the current velocity and history summary for a card token.
func (s *FeatureService) GetCardProfile(cardToken string) (domain.CardProfileSummary, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	st, ok := s.cards[cardToken]
	if !ok {
		return domain.CardProfileSummary{}, false
	}

	now := time.Now().UTC()
	var c10m, c1h, c24h int
	var sum24h float64
	for _, rec := range st.history {
		age := now.Sub(rec.ts)
		if age <= 10*time.Minute && age >= 0 {
			c10m++
		}
		if age <= time.Hour && age >= 0 {
			c1h++
		}
		if age <= 24*time.Hour && age >= 0 {
			c24h++
			sum24h += rec.amountTRY
		}
	}

	countries := make([]string, 0, len(st.knownCountries))
	for c := range st.knownCountries {
		countries = append(countries, c)
	}
	sort.Strings(countries)

	var avg float64
	if st.totalTxns > 0 {
		avg = round4(st.totalAmountTRY / float64(st.totalTxns))
	}

	return domain.CardProfileSummary{
		CardToken:      cardToken,
		TotalTxns:      st.totalTxns,
		AvgAmountTRY:   avg,
		TxnCount10m:    c10m,
		TxnCount1h:     c1h,
		TxnCount24h:    c24h,
		AmountSum24h:   round4(sum24h),
		KnownCountries: countries,
		LastSeenAt:     st.lastSeenAt,
	}, true
}

func parseTxnTime(raw string) time.Time {
	if raw != "" {
		if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
			return parsed.UTC()
		}
	}
	return time.Now().UTC()
}

func boolFloat(v bool) float64 {
	if v {
		return 1.0
	}
	return 0.0
}

func mccRiskScore(mcc string) float64 {
	switch mcc {
	case "7995", "6051", "5967", "4829":
		return 0.85
	case "5999", "5732", "5944":
		return 0.45
	default:
		return 0.12
	}
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}
