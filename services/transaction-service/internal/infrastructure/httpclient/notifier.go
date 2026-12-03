package httpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/fraudguard/transaction-service/internal/domain"
)

// Notifier dispatches best-effort REST updates to audit-service and monitoring-service.
type Notifier struct {
	client        *http.Client
	auditURL      string
	monitoringURL string
}

// NewNotifier constructs a Notifier.
func NewNotifier(auditURL, monitoringURL string) *Notifier {
	return &Notifier{
		client:        &http.Client{Timeout: 2 * time.Second},
		auditURL:      strings.TrimRight(auditURL, "/"),
		monitoringURL: strings.TrimRight(monitoringURL, "/"),
	}
}

// NotifyAudit forwards flagged/declined transactions to audit-service for SSE broadcast.
func (n *Notifier) NotifyAudit(ctx context.Context, tx domain.TransactionRecord) {
	if n.auditURL == "" {
		return
	}
	payload := map[string]any{
		"transaction_id":   tx.TransactionID,
		"card_token":       tx.CardToken,
		"amount_try":       tx.AmountTRY,
		"channel":          tx.Channel,
		"merchant_country": tx.MerchantCountry,
		"ip_country":       tx.IPCountry,
		"gate":             tx.Gate,
		"tier":             tx.Tier,
		"decision":         tx.Decision,
		"ml_score":         tx.MLScore,
		"triggered_rules":  tx.TriggeredRules,
		"analyst_label":    tx.AnalystLabel,
	}
	n.postAsync(ctx, n.auditURL+"/api/v1/audit/events", payload)
}

// NotifyMonitoring records decision telemetry in monitoring-service.
func (n *Notifier) NotifyMonitoring(ctx context.Context, tx domain.TransactionRecord) {
	if n.monitoringURL == "" {
		return
	}
	payload := map[string]any{
		"transaction_id": tx.TransactionID,
		"gate":           tx.Gate,
		"tier":           tx.Tier,
		"decision":       tx.Decision,
		"ml_score":       tx.MLScore,
		"latency_ms":     tx.LatencyMs,
	}
	n.postAsync(ctx, n.monitoringURL+"/api/v1/metrics/events", payload)
}

func (n *Notifier) postAsync(ctx context.Context, url string, payload any) {
	body, err := json.Marshal(payload)
	if err != nil {
		return
	}
	reqCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := n.client.Do(req)
	if err == nil {
		_ = resp.Body.Close()
	}
}
