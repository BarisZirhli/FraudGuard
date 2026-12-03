package service

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/fraudguard/monitoring-service/internal/config"
	"github.com/fraudguard/monitoring-service/internal/domain"
)

const psiEpsilon = 1e-6

var (
	// ErrInvalidLatency is returned when latency_ms is negative.
	ErrInvalidLatency = errors.New("latency_ms must be non-negative")
	// ErrInvalidScore is returned when an ML score falls outside [0, 1].
	ErrInvalidScore = errors.New("score must be between 0 and 1")
	// ErrEmptyBaseline is returned when baseline scores are empty.
	ErrEmptyBaseline = errors.New("baseline scores must not be empty")
)

type counterKey struct {
	gate     string
	tier     string
	decision string
}

// MonitoringService tracks decision telemetry, latency percentiles, PSI score drift,
// and Prometheus metrics in a thread-safe bounded sliding window.
type MonitoringService struct {
	mu                   sync.RWMutex
	cfg                  config.Config
	events               []domain.DecisionMetricEvent
	baselineScores       []float64
	modelVersion         string
	totalScored          int64
	shortCircuited       int64
	counters             map[counterKey]int64
	updatedAt            time.Time
}

// NewMonitoringService constructs a MonitoringService with a default reference score baseline.
func NewMonitoringService(cfg config.Config) *MonitoringService {
	if cfg.WindowSize <= 0 {
		cfg.WindowSize = 1000
	}
	if cfg.PSIBuckets <= 0 {
		cfg.PSIBuckets = 10
	}
	if cfg.PSIWarningThreshold <= 0 {
		cfg.PSIWarningThreshold = 0.10
	}
	if cfg.PSICriticalThreshold <= 0 {
		cfg.PSICriticalThreshold = 0.25
	}
	if cfg.DefaultModelVersion == "" {
		cfg.DefaultModelVersion = "xgboost-calibrator-onnx-v1"
	}

	return &MonitoringService{
		cfg:            cfg,
		events:         make([]domain.DecisionMetricEvent, 0, cfg.WindowSize),
		baselineScores: defaultBaselineScores(),
		modelVersion:   cfg.DefaultModelVersion,
		counters:       make(map[counterKey]int64),
		updatedAt:      time.Now().UTC(),
	}
}

// RecordEvent validates and records a transaction decision telemetry event.
func (s *MonitoringService) RecordEvent(ev domain.DecisionMetricEvent) error {
	if ev.LatencyMs < 0 || math.IsNaN(ev.LatencyMs) || math.IsInf(ev.LatencyMs, 0) {
		return ErrInvalidLatency
	}
	if ev.MLScore != nil {
		if *ev.MLScore < 0 || *ev.MLScore > 1 || math.IsNaN(*ev.MLScore) {
			return ErrInvalidScore
		}
	}

	if ev.Gate == "" {
		ev.Gate = "UNKNOWN"
	}
	if ev.Tier == "" {
		ev.Tier = "UNKNOWN"
	}
	if ev.Decision == "" {
		ev.Decision = "UNKNOWN"
	}
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if ev.ModelVersion != "" {
		s.modelVersion = ev.ModelVersion
	}

	s.totalScored++
	if strings.EqualFold(ev.Gate, "RULE_ENGINE") {
		s.shortCircuited++
	}
	s.counters[counterKey{gate: ev.Gate, tier: ev.Tier, decision: ev.Decision}]++

	if len(s.events) >= s.cfg.WindowSize {
		copy(s.events, s.events[1:])
		s.events[len(s.events)-1] = ev
	} else {
		s.events = append(s.events, ev)
	}
	s.updatedAt = time.Now().UTC()

	return nil
}

// SetBaseline replaces the reference score distribution used to compute PSI drift.
func (s *MonitoringService) SetBaseline(scores []float64, modelVersion string) error {
	if len(scores) == 0 {
		return ErrEmptyBaseline
	}
	copied := make([]float64, len(scores))
	for i, sc := range scores {
		if sc < 0 || sc > 1 || math.IsNaN(sc) {
			return ErrInvalidScore
		}
		copied[i] = sc
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.baselineScores = copied
	if modelVersion != "" {
		s.modelVersion = modelVersion
	}
	s.updatedAt = time.Now().UTC()
	return nil
}

// GetSummary returns aggregated decision counts, latency percentiles, and score PSI drift.
func (s *MonitoringService) GetSummary() domain.ModelMetricsSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()

	decisionCounts := make(map[string]int)
	tierCounts := make(map[string]int)
	gateCounts := make(map[string]int)
	latencies := make([]float64, 0, len(s.events))
	currentScores := make([]float64, 0, len(s.events))

	for _, ev := range s.events {
		decisionCounts[ev.Decision]++
		tierCounts[ev.Tier]++
		gateCounts[ev.Gate]++
		latencies = append(latencies, ev.LatencyMs)
		if ev.MLScore != nil {
			currentScores = append(currentScores, *ev.MLScore)
		}
	}

	var shortCircuitRate float64
	if s.totalScored > 0 {
		shortCircuitRate = round4(float64(s.shortCircuited) / float64(s.totalScored))
	}

	return domain.ModelMetricsSnapshot{
		ModelVersion:     s.modelVersion,
		TotalScored:      s.totalScored,
		ShortCircuited:   s.shortCircuited,
		ShortCircuitRate: shortCircuitRate,
		WindowEvents:     len(s.events),
		DecisionCounts:   decisionCounts,
		TierCounts:       tierCounts,
		GateCounts:       gateCounts,
		Latency:          computeLatencyStats(latencies),
		ScoreDrift:       s.computeDriftLocked(currentScores),
		UpdatedAt:        s.updatedAt,
	}
}

// GetDrift returns the current PSI drift report for the monitored ML score distribution.
func (s *MonitoringService) GetDrift() domain.DriftResult {
	s.mu.RLock()
	defer s.mu.RUnlock()

	currentScores := make([]float64, 0, len(s.events))
	for _, ev := range s.events {
		if ev.MLScore != nil {
			currentScores = append(currentScores, *ev.MLScore)
		}
	}
	return s.computeDriftLocked(currentScores)
}

// RenderPrometheus formats current metrics in Prometheus text exposition format (v0.0.4).
func (s *MonitoringService) RenderPrometheus() string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	latencies := make([]float64, 0, len(s.events))
	currentScores := make([]float64, 0, len(s.events))
	for _, ev := range s.events {
		latencies = append(latencies, ev.LatencyMs)
		if ev.MLScore != nil {
			currentScores = append(currentScores, *ev.MLScore)
		}
	}
	lat := computeLatencyStats(latencies)
	drift := s.computeDriftLocked(currentScores)

	var b strings.Builder
	b.WriteString("# HELP fraudguard_transactions_total Total processed transactions by gate, tier, and decision.\n")
	b.WriteString("# TYPE fraudguard_transactions_total counter\n")

	keys := make([]counterKey, 0, len(s.counters))
	for k := range s.counters {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].gate != keys[j].gate {
			return keys[i].gate < keys[j].gate
		}
		if keys[i].tier != keys[j].tier {
			return keys[i].tier < keys[j].tier
		}
		return keys[i].decision < keys[j].decision
	})
	for _, k := range keys {
		fmt.Fprintf(&b, "fraudguard_transactions_total{gate=%q,tier=%q,decision=%q} %d\n",
			k.gate, k.tier, k.decision, s.counters[k])
	}

	b.WriteString("# HELP fraudguard_short_circuits_total Total transactions short-circuited before ML scoring.\n")
	b.WriteString("# TYPE fraudguard_short_circuits_total counter\n")
	fmt.Fprintf(&b, "fraudguard_short_circuits_total %d\n", s.shortCircuited)

	b.WriteString("# HELP fraudguard_monitoring_events_in_window Number of decision events in the active sliding window.\n")
	b.WriteString("# TYPE fraudguard_monitoring_events_in_window gauge\n")
	fmt.Fprintf(&b, "fraudguard_monitoring_events_in_window %d\n", len(s.events))

	b.WriteString("# HELP fraudguard_decision_latency_ms Decision latency quantiles in milliseconds.\n")
	b.WriteString("# TYPE fraudguard_decision_latency_ms gauge\n")
	fmt.Fprintf(&b, "fraudguard_decision_latency_ms{quantile=\"0.5\"} %.4f\n", lat.P50Ms)
	fmt.Fprintf(&b, "fraudguard_decision_latency_ms{quantile=\"0.95\"} %.4f\n", lat.P95Ms)
	fmt.Fprintf(&b, "fraudguard_decision_latency_ms{quantile=\"0.99\"} %.4f\n", lat.P99Ms)

	b.WriteString("# HELP fraudguard_model_psi Population Stability Index for ML fraud score distribution.\n")
	b.WriteString("# TYPE fraudguard_model_psi gauge\n")
	fmt.Fprintf(&b, "fraudguard_model_psi{model_version=%q} %.6f\n", s.modelVersion, drift.PSI)

	return b.String()
}

func (s *MonitoringService) computeDriftLocked(currentScores []float64) domain.DriftResult {
	nBuckets := s.cfg.PSIBuckets
	if len(currentScores) == 0 {
		return domain.DriftResult{
			MetricName:    "ml_score",
			ModelVersion:  s.modelVersion,
			PSI:           0,
			Status:        domain.DriftStatusOK,
			BaselineCount: len(s.baselineScores),
			CurrentCount:  0,
			Buckets:       make([]domain.PSIBucket, 0),
		}
	}

	expectedCounts := bucketize(s.baselineScores, nBuckets)
	actualCounts := bucketize(currentScores, nBuckets)

	buckets := make([]domain.PSIBucket, nBuckets)
	var psi float64
	width := 1.0 / float64(nBuckets)

	for i := 0; i < nBuckets; i++ {
		expPct := math.Max(float64(expectedCounts[i])/float64(len(s.baselineScores)), psiEpsilon)
		actPct := math.Max(float64(actualCounts[i])/float64(len(currentScores)), psiEpsilon)
		contrib := (actPct - expPct) * math.Log(actPct/expPct)
		psi += contrib

		buckets[i] = domain.PSIBucket{
			RangeStart:   round4(float64(i) * width),
			RangeEnd:     round4(float64(i+1) * width),
			ExpectedPct:  round4(expPct),
			ActualPct:    round4(actPct),
			Contribution: round4(contrib),
		}
	}

	psi = round4(psi)
	status := domain.DriftStatusOK
	if psi >= s.cfg.PSICriticalThreshold {
		status = domain.DriftStatusCritical
	} else if psi >= s.cfg.PSIWarningThreshold {
		status = domain.DriftStatusWarning
	}

	return domain.DriftResult{
		MetricName:    "ml_score",
		ModelVersion:  s.modelVersion,
		PSI:           psi,
		Status:        status,
		BaselineCount: len(s.baselineScores),
		CurrentCount:  len(currentScores),
		Buckets:       buckets,
	}
}

func bucketize(scores []float64, nBuckets int) []int {
	counts := make([]int, nBuckets)
	for _, sc := range scores {
		idx := int(sc * float64(nBuckets))
		if idx < 0 {
			idx = 0
		}
		if idx >= nBuckets {
			idx = nBuckets - 1
		}
		counts[idx]++
	}
	return counts
}

func computeLatencyStats(values []float64) domain.LatencyStats {
	n := len(values)
	if n == 0 {
		return domain.LatencyStats{}
	}

	sorted := make([]float64, n)
	copy(sorted, values)
	sort.Float64s(sorted)

	var sum float64
	for _, v := range sorted {
		sum += v
	}

	return domain.LatencyStats{
		Count:  n,
		P50Ms:  round4(percentile(sorted, 0.50)),
		P95Ms:  round4(percentile(sorted, 0.95)),
		P99Ms:  round4(percentile(sorted, 0.99)),
		MeanMs: round4(sum / float64(n)),
		MaxMs:  round4(sorted[n-1]),
	}
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if len(sorted) == 1 {
		return sorted[0]
	}
	rank := p * float64(len(sorted)-1)
	lo := int(math.Floor(rank))
	hi := int(math.Ceil(rank))
	if lo == hi {
		return sorted[lo]
	}
	frac := rank - float64(lo)
	return sorted[lo] + frac*(sorted[hi]-sorted[lo])
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}

// defaultBaselineScores provides a realistic low-fraud reference distribution in [0, 1]
// so PSI can be evaluated immediately before a custom baseline is uploaded.
func defaultBaselineScores() []float64 {
	scores := make([]float64, 0, 100)
	for i := 0; i < 60; i++ {
		scores = append(scores, 0.05)
	}
	for i := 0; i < 20; i++ {
		scores = append(scores, 0.15)
	}
	for i := 0; i < 10; i++ {
		scores = append(scores, 0.25)
	}
	for i := 0; i < 5; i++ {
		scores = append(scores, 0.35)
	}
	for i := 0; i < 3; i++ {
		scores = append(scores, 0.55)
	}
	for i := 0; i < 2; i++ {
		scores = append(scores, 0.85)
	}
	return scores
}
