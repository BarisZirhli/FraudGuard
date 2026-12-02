package httpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/fraudguard/decision-service/internal/domain"
)

// Clients implements RuleClient, FeatureClient, and ScoringClient over HTTP/JSON.
type Clients struct {
	httpClient        *http.Client
	ruleEngineURL     string
	featureServiceURL string
	scoringServiceURL string
}

// New constructs HTTP clients for downstream FraudGuard services.
func New(ruleURL, featureURL, scoringURL string) *Clients {
	return &Clients{
		httpClient:        &http.Client{Timeout: 500 * time.Millisecond},
		ruleEngineURL:     strings.TrimRight(ruleURL, "/"),
		featureServiceURL: strings.TrimRight(featureURL, "/"),
		scoringServiceURL: strings.TrimRight(scoringURL, "/"),
	}
}

func (c *Clients) EvaluatePreCheck(ctx context.Context, req domain.RuleEnginePreCheckRequestDTO) (domain.RuleEngineEvalResponseDTO, error) {
	var out domain.RuleEngineEvalResponseDTO
	err := c.postJSON(ctx, c.ruleEngineURL+"/api/v1/rules/evaluate", req, &out)
	return out, err
}

func (c *Clients) EvaluateFull(ctx context.Context, req domain.RuleEngineEvalRequestDTO) (domain.RuleEngineEvalResponseDTO, error) {
	var out domain.RuleEngineEvalResponseDTO
	err := c.postJSON(ctx, c.ruleEngineURL+"/api/v1/rules/evaluate", req, &out)
	return out, err
}

func (c *Clients) ExtractFeatures(ctx context.Context, req domain.FeatureRequestDTO) (domain.FeatureResponseDTO, error) {
	var out domain.FeatureResponseDTO
	err := c.postJSON(ctx, c.featureServiceURL+"/api/v1/features/extract", req, &out)
	return out, err
}

func (c *Clients) Score(ctx context.Context, req domain.ScoringRequestDTO) (domain.ScoringResponseDTO, error) {
	var out domain.ScoringResponseDTO
	err := c.postJSON(ctx, c.scoringServiceURL+"/score", req, &out)
	return out, err
}

func (c *Clients) postJSON(ctx context.Context, url string, payload any, out any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal payload: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if reqID := domain.RequestIDFromContext(ctx); reqID != "" {
		req.Header.Set("X-Request-ID", reqID)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("unexpected status %d: %s", resp.StatusCode, string(respBytes))
	}
	if err := json.Unmarshal(respBytes, out); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}
