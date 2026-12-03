package domain

import "time"

// DriftStatus represents the PSI drift severity level.
type DriftStatus string

const (
	DriftStatusOK       DriftStatus = "OK"
	DriftStatusWarning  DriftStatus = "WARNING"
	DriftStatusCritical DriftStatus = "CRITICAL"
)

// DecisionMetricEvent represents a single transaction decision telemetry event.
type DecisionMetricEvent struct {
	TransactionID string    `json:"transaction_id"`
	Gate          string    `json:"gate"`
	Tier          string    `json:"tier"`
	Decision      string    `json:"decision"`
	MLScore       *float64  `json:"ml_score,omitempty"`
	LatencyMs     float64   `json:"latency_ms"`
	ModelVersion  string    `json:"model_version,omitempty"`
	Timestamp     time.Time `json:"timestamp,omitempty"`
}

// BaselineRequest updates the reference score distribution used for PSI drift calculation.
type BaselineRequest struct {
	ModelVersion string    `json:"model_version,omitempty"`
	Scores       []float64 `json:"scores"`
}

// LatencyStats holds percentile and aggregate latency metrics in milliseconds.
type LatencyStats struct {
	Count  int     `json:"count"`
	P50Ms  float64 `json:"p50_ms"`
	P95Ms  float64 `json:"p95_ms"`
	P99Ms  float64 `json:"p99_ms"`
	MeanMs float64 `json:"mean_ms"`
	MaxMs  float64 `json:"max_ms"`
}

// PSIBucket represents one bin in the Population Stability Index calculation.
type PSIBucket struct {
	RangeStart   float64 `json:"range_start"`
	RangeEnd     float64 `json:"range_end"`
	ExpectedPct  float64 `json:"expected_pct"`
	ActualPct    float64 `json:"actual_pct"`
	Contribution float64 `json:"contribution"`
}

// DriftResult summarizes PSI drift for the monitored score distribution.
type DriftResult struct {
	MetricName    string      `json:"metric_name"`
	ModelVersion  string      `json:"model_version"`
	PSI           float64     `json:"psi"`
	Status        DriftStatus `json:"status"`
	BaselineCount int         `json:"baseline_count"`
	CurrentCount  int         `json:"current_count"`
	Buckets       []PSIBucket `json:"buckets"`
}

// ModelMetricsSnapshot is the aggregated monitoring overview returned by /api/v1/metrics/summary.
type ModelMetricsSnapshot struct {
	ModelVersion     string         `json:"model_version"`
	TotalScored      int64          `json:"total_scored"`
	ShortCircuited   int64          `json:"short_circuited"`
	ShortCircuitRate float64        `json:"short_circuit_rate"`
	WindowEvents     int            `json:"window_events"`
	DecisionCounts   map[string]int `json:"decision_counts"`
	TierCounts       map[string]int `json:"tier_counts"`
	GateCounts       map[string]int `json:"gate_counts"`
	Latency          LatencyStats   `json:"latency"`
	ScoreDrift       DriftResult    `json:"score_drift"`
	UpdatedAt        time.Time      `json:"updated_at"`
}
