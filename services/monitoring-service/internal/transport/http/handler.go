package http

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/fraudguard/monitoring-service/internal/domain"
	"github.com/fraudguard/monitoring-service/internal/service"
)

// Handler exposes HTTP endpoints for health, Prometheus scraping, and monitoring APIs.
type Handler struct {
	svc    *service.MonitoringService
	logger *slog.Logger
}

// NewHandler creates a new HTTP Handler.
func NewHandler(svc *service.MonitoringService, logger *slog.Logger) *Handler {
	return &Handler{svc: svc, logger: logger}
}

// Health responds with service liveness status.
func (h *Handler) Health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"service": "monitoring-service",
	})
}

// PrometheusMetrics exports metrics in Prometheus text exposition format.
func (h *Handler) PrometheusMetrics(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(h.svc.RenderPrometheus()))
}

// Summary returns aggregated model, latency, short-circuit, and drift metrics.
func (h *Handler) Summary(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.svc.GetSummary())
}

// Drift returns the detailed PSI drift calculation for the current score window.
func (h *Handler) Drift(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.svc.GetDrift())
}

// RecordEvent ingests a single decision telemetry event.
func (h *Handler) RecordEvent(w http.ResponseWriter, r *http.Request) {
	var ev domain.DecisionMetricEvent
	if err := json.NewDecoder(r.Body).Decode(&ev); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
		return
	}

	if err := h.svc.RecordEvent(ev); err != nil {
		if errors.Is(err, service.ErrInvalidLatency) || errors.Is(err, service.ErrInvalidScore) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		h.logger.Error("failed to record metric event", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]string{"status": "recorded"})
}

// SetBaseline updates the reference score distribution for PSI drift tracking.
func (h *Handler) SetBaseline(w http.ResponseWriter, r *http.Request) {
	var req domain.BaselineRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
		return
	}

	if err := h.svc.SetBaseline(req.Scores, req.ModelVersion); err != nil {
		if errors.Is(err, service.ErrEmptyBaseline) || errors.Is(err, service.ErrInvalidScore) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		h.logger.Error("failed to update baseline", "error", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "updated",
		"baseline_count": len(req.Scores),
	})
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
