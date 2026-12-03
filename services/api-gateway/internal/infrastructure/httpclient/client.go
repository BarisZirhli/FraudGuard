package httpclient

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/fraudguard/api-gateway/internal/config"
	"github.com/fraudguard/api-gateway/internal/domain"
)

// Client implements domain.DownstreamClient using standard net/http.
type Client struct {
	httpClient *http.Client
	endpoints  map[domain.ServiceName]string
}

// New constructs an HTTP downstream client from gateway configuration.
func New(cfg config.Config) *Client {
	return &Client{
		httpClient: &http.Client{Timeout: cfg.RequestTimeout},
		endpoints: map[domain.ServiceName]string{
			domain.ServiceDecision:    strings.TrimRight(cfg.DecisionServiceURL, "/"),
			domain.ServiceTransaction: strings.TrimRight(cfg.TransactionServiceURL, "/"),
			domain.ServiceRuleEngine:  strings.TrimRight(cfg.RuleEngineURL, "/"),
			domain.ServiceScoring:     strings.TrimRight(cfg.ScoringServiceURL, "/"),
			domain.ServiceAudit:        strings.TrimRight(cfg.AuditServiceURL, "/"),
			domain.ServiceLabel:        strings.TrimRight(cfg.LabelServiceURL, "/"),
			domain.ServiceMonitoring:   strings.TrimRight(cfg.MonitoringServiceURL, "/"),
			domain.ServiceVerification: strings.TrimRight(cfg.VerificationServiceURL, "/"),
			domain.ServiceFeature:      strings.TrimRight(cfg.FeatureServiceURL, "/"),
		},
	}
}

func (c *Client) RegisteredServices() []domain.ServiceName {
	out := make([]domain.ServiceName, 0, len(c.endpoints))
	for name := range c.endpoints {
		out = append(out, name)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func (c *Client) Forward(ctx context.Context, service domain.ServiceName, method, path string, body []byte, headers http.Header) (domain.DownstreamResponse, error) {
	baseURL, ok := c.endpoints[service]
	if !ok || baseURL == "" {
		return domain.DownstreamResponse{}, fmt.Errorf("unknown downstream service: %s", service)
	}

	targetURL := baseURL + path
	req, err := http.NewRequestWithContext(ctx, method, targetURL, bytes.NewReader(body))
	if err != nil {
		return domain.DownstreamResponse{}, fmt.Errorf("build request: %w", err)
	}

	for _, key := range []string{"Content-Type", "Accept", "X-Request-ID", "Authorization"} {
		if val := headers.Get(key); val != "" {
			req.Header.Set(key, val)
		}
	}
	if req.Header.Get("Content-Type") == "" && len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return domain.DownstreamResponse{}, fmt.Errorf("call %s: %w", service, err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return domain.DownstreamResponse{}, fmt.Errorf("read %s response: %w", service, err)
	}

	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/json"
	}

	return domain.DownstreamResponse{
		StatusCode:  resp.StatusCode,
		ContentType: ct,
		Body:        respBody,
	}, nil
}

func (c *Client) CheckHealth(ctx context.Context, service domain.ServiceName) domain.ServiceHealth {
	baseURL := c.endpoints[service]
	start := time.Now()
	health := domain.ServiceHealth{
		Service: service,
		URL:     baseURL,
		Status:  "down",
	}

	resp, err := c.Forward(ctx, service, http.MethodGet, "/health", nil, http.Header{})
	health.LatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		health.Error = err.Error()
		return health
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		health.Status = "ok"
		return health
	}
	health.Error = fmt.Sprintf("http %d", resp.StatusCode)
	return health
}

// Stream proxies long-lived SSE responses with immediate flushing and no client-level timeout.
func (c *Client) Stream(_ context.Context, service domain.ServiceName, _ string, w http.ResponseWriter, r *http.Request) error {
	baseURL, ok := c.endpoints[service]
	if !ok || baseURL == "" {
		return fmt.Errorf("unknown downstream service: %s", service)
	}
	target, err := url.Parse(baseURL)
	if err != nil {
		return fmt.Errorf("invalid service url: %w", err)
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.FlushInterval = -1
	proxy.ServeHTTP(w, r)
	return nil
}
